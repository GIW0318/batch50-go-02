package task

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Concurrency policies accepted by Concurrency.
const (
	PolicyAllow   = "allow"
	PolicyForbid  = "forbid"
	PolicyReplace = "replace"
)

var (
	ErrInvalidExpression = errors.New("invalid schedule expression")
	ErrScheduleNotSet    = errors.New("schedule is not set")
	ErrInvalidPolicy     = errors.New("invalid concurrency policy")
	ErrBlankJob          = errors.New("job id is required")
	ErrJobRunning        = errors.New("job is already running")
	ErrJobUnknown        = errors.New("job is not running")
	ErrTriggerSkipped    = errors.New("trigger skipped by concurrency policy")
	ErrInvalidDeadline   = errors.New("invalid start deadline")
	ErrMissedLimit       = errors.New("missed trigger limit reached")
	ErrBadSnapshot       = errors.New("invalid arbiter snapshot")
)

var errNoOccurrence = errors.New("no scheduled occurrence within search window")

// Limits caps arbiter bookkeeping.
type Limits struct {
	MaxMissed   int
	MaxDeadline time.Duration
}

// State is the externally visible arbiter state.
type State struct {
	Expression string
	Policy     string
	Running    int
	Skipped    int
	Replaced   int
	Completed  int
	LastDue    time.Time
	Deadline   time.Duration
}

// cronField holds the accepted values of one schedule field.
type cronField struct {
	values map[int]bool
}

// schedule is a fully parsed five-field cron expression:
// minute, hour, day-of-month, month, day-of-week (0-6, Sunday = 0).
type schedule struct {
	expr       string
	minute     cronField
	hour       cronField
	dayOfMonth cronField
	month      cronField
	dayOfWeek  cronField
	domStar    bool
	dowStar    bool
}

func parseField(raw string, min, max int) (cronField, error) {
	field := cronField{values: map[int]bool{}}
	for _, part := range strings.Split(raw, ",") {
		if part == "" {
			return cronField{}, ErrInvalidExpression
		}
		rangePart := part
		stepPart := ""
		if idx := strings.Index(part, "/"); idx >= 0 {
			rangePart = part[:idx]
			stepPart = part[idx+1:]
			if stepPart == "" || strings.Contains(stepPart, "/") {
				return cronField{}, ErrInvalidExpression
			}
		}

		lo, hi := min, max
		switch {
		case rangePart == "*":
		case strings.Contains(rangePart, "-"):
			ends := strings.Split(rangePart, "-")
			if len(ends) != 2 || ends[0] == "" || ends[1] == "" {
				return cronField{}, ErrInvalidExpression
			}
			start, errStart := strconv.Atoi(ends[0])
			end, errEnd := strconv.Atoi(ends[1])
			if errStart != nil || errEnd != nil || start < min || end > max || start > end {
				return cronField{}, ErrInvalidExpression
			}
			lo, hi = start, end
		default:
			value, err := strconv.Atoi(rangePart)
			if err != nil || value < min || value > max {
				return cronField{}, ErrInvalidExpression
			}
			lo, hi = value, value
		}

		step := 1
		if stepPart != "" {
			parsed, err := strconv.Atoi(stepPart)
			if err != nil || parsed <= 0 {
				return cronField{}, ErrInvalidExpression
			}
			step = parsed
		}
		for value := lo; value <= hi; value += step {
			field.values[value] = true
		}
	}
	return field, nil
}

func parseSchedule(expr string) (*schedule, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return nil, ErrInvalidExpression
	}

	minute, err := parseField(fields[0], 0, 59)
	if err != nil {
		return nil, err
	}
	hour, err := parseField(fields[1], 0, 23)
	if err != nil {
		return nil, err
	}
	dayOfMonth, err := parseField(fields[2], 1, 31)
	if err != nil {
		return nil, err
	}
	month, err := parseField(fields[3], 1, 12)
	if err != nil {
		return nil, err
	}
	dayOfWeek, err := parseField(fields[4], 0, 7)
	if err != nil {
		return nil, err
	}
	// Both 0 and 7 denote Sunday; normalize onto the time.Weekday range.
	if dayOfWeek.values[7] {
		dayOfWeek.values[0] = true
		delete(dayOfWeek.values, 7)
	}

	return &schedule{
		expr:       expr,
		minute:     minute,
		hour:       hour,
		dayOfMonth: dayOfMonth,
		month:      month,
		dayOfWeek:  dayOfWeek,
		domStar:    fields[2] == "*",
		dowStar:    fields[4] == "*",
	}, nil
}

func (s *schedule) dayMatches(t time.Time) bool {
	domMatch := s.dayOfMonth.values[t.Day()]
	dowMatch := s.dayOfWeek.values[int(t.Weekday())]
	// When either side is unrestricted the restricted field alone decides.
	// When both fields are restricted the requirement is a union: either match.
	if s.domStar || s.dowStar {
		return domMatch && dowMatch
	}
	return domMatch || dowMatch
}

// nextSlot returns the first matching minute strictly after after.
func (s *schedule) nextSlot(after time.Time) (time.Time, error) {
	candidate := after.Truncate(time.Minute).Add(time.Minute)
	limit := candidate.AddDate(6, 0, 0)
	loc := after.Location()

	for !candidate.After(limit) {
		if !s.month.values[int(candidate.Month())] {
			candidate = time.Date(candidate.Year(), candidate.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
			continue
		}
		if !s.dayMatches(candidate) {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.hour.values[candidate.Hour()] {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day(), candidate.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !s.minute.values[candidate.Minute()] {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day(), candidate.Hour(), candidate.Minute()+1, 0, 0, loc)
			continue
		}
		return candidate, nil
	}
	return time.Time{}, errNoOccurrence
}

// enumSlots enumerates slots strictly after from and not later than to.
// The boolean reports whether the window held more slots than cap allows.
func (s *schedule) enumSlots(from, to time.Time, cap int) ([]time.Time, bool) {
	slots := make([]time.Time, 0)
	if cap <= 0 || to.Before(from) {
		return slots, false
	}
	cursor := from
	for {
		next, err := s.nextSlot(cursor)
		if err != nil || next.After(to) {
			return slots, false
		}
		if len(slots) >= cap {
			return make([]time.Time, 0), true
		}
		slots = append(slots, next)
		cursor = next
	}
}

// CronScheduleArbiter arbitrates cron scheduling, concurrency and catch-up.
type CronScheduleArbiter struct {
	mu        sync.RWMutex
	limits    Limits
	clock     time.Time
	expr      string
	sched     *schedule
	policy    string
	deadline  time.Duration
	baseline  time.Time
	jobs      map[string]time.Time
	skipped   int
	replaced  int
	completed int
}

func NewCronScheduleArbiter(limits Limits) *CronScheduleArbiter {
	now := time.Now()
	return &CronScheduleArbiter{
		limits:   limits,
		clock:    now,
		baseline: now,
		jobs:     map[string]time.Time{},
	}
}

func (a *CronScheduleArbiter) SetClock(now time.Time) {
	a.mu.Lock()
	a.clock = now
	a.mu.Unlock()
}

func (a *CronScheduleArbiter) SetSchedule(expr string) error {
	parsed, err := parseSchedule(expr)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sched = parsed
	a.expr = expr
	a.baseline = a.clock
	return nil
}

func (a *CronScheduleArbiter) Next(after time.Time) (time.Time, error) {
	a.mu.RLock()
	sched := a.sched
	a.mu.RUnlock()
	if sched == nil {
		return time.Time{}, ErrScheduleNotSet
	}
	return sched.nextSlot(after)
}

func (a *CronScheduleArbiter) Due(now time.Time) ([]time.Time, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sched == nil {
		return nil, ErrScheduleNotSet
	}
	if !now.After(a.baseline) {
		return []time.Time{}, nil
	}
	slots, overflow := a.sched.enumSlots(a.baseline, now, a.limits.MaxMissed)
	if overflow {
		a.skipped++
		return []time.Time{}, ErrMissedLimit
	}
	a.baseline = now
	return slots, nil
}

func (a *CronScheduleArbiter) Missed(from, to time.Time, max int) []time.Time {
	a.mu.RLock()
	sched := a.sched
	a.mu.RUnlock()
	if sched == nil {
		return []time.Time{}
	}
	slots, overflow := sched.enumSlots(from, to, max)
	if overflow {
		a.mu.Lock()
		a.skipped++
		a.mu.Unlock()
		return []time.Time{}
	}
	return slots
}

func (a *CronScheduleArbiter) Concurrency(policy string) error {
	switch policy {
	case PolicyAllow, PolicyForbid, PolicyReplace:
	default:
		return ErrInvalidPolicy
	}
	a.mu.Lock()
	a.policy = policy
	a.mu.Unlock()
	return nil
}

func (a *CronScheduleArbiter) Start(jobID string, at time.Time) error {
	id := strings.TrimSpace(jobID)
	if id == "" {
		return ErrBlankJob
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, running := a.jobs[id]; running {
		return ErrJobRunning
	}

	// Deadline is measured from the planned trigger time; late discovery
	// never extends it, so an expired trigger is skipped outright.
	if a.deadline > 0 && a.clock.Sub(at) > a.deadline {
		a.skipped++
		return ErrTriggerSkipped
	}

	if len(a.jobs) > 0 {
		switch a.policy {
		case PolicyForbid:
			a.skipped++
			return ErrTriggerSkipped
		case PolicyReplace:
			for runningID := range a.jobs {
				delete(a.jobs, runningID)
				a.replaced++
			}
		}
	}

	a.jobs[id] = at
	return nil
}

func (a *CronScheduleArbiter) Finish(jobID string, at time.Time) error {
	id := strings.TrimSpace(jobID)
	if id == "" {
		return ErrBlankJob
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, running := a.jobs[id]; !running {
		return ErrJobUnknown
	}
	delete(a.jobs, id)
	a.completed++
	return nil
}

func (a *CronScheduleArbiter) SetDeadline(d time.Duration) error {
	if d < 0 || d > a.limits.MaxDeadline {
		return ErrInvalidDeadline
	}
	a.mu.Lock()
	a.deadline = d
	a.mu.Unlock()
	return nil
}

func (a *CronScheduleArbiter) State() (State, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return State{
		Expression: a.expr,
		Policy:     a.policy,
		Running:    len(a.jobs),
		Skipped:    a.skipped,
		Replaced:   a.replaced,
		Completed:  a.completed,
		LastDue:    a.baseline,
		Deadline:   a.deadline,
	}, nil
}

type snapshotPayload struct {
	Version   int                  `json:"version"`
	Expr      string               `json:"expr"`
	Policy    string               `json:"policy"`
	Deadline  int64                `json:"deadline_ns"`
	Baseline  time.Time            `json:"baseline"`
	Jobs      map[string]time.Time `json:"jobs"`
	Skipped   int                  `json:"skipped"`
	Replaced  int                  `json:"replaced"`
	Completed int                  `json:"completed"`
}

func (a *CronScheduleArbiter) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	jobs := make(map[string]time.Time, len(a.jobs))
	for id, at := range a.jobs {
		jobs[id] = at
	}
	payload := snapshotPayload{
		Version:   1,
		Expr:      a.expr,
		Policy:    a.policy,
		Deadline:  int64(a.deadline),
		Baseline:  a.baseline,
		Jobs:      jobs,
		Skipped:   a.skipped,
		Replaced:  a.replaced,
		Completed: a.completed,
	}
	return json.Marshal(payload)
}

func (a *CronScheduleArbiter) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != 1 {
		return ErrBadSnapshot
	}
	parsed, err := parseSchedule(payload.Expr)
	if err != nil {
		return ErrBadSnapshot
	}
	switch payload.Policy {
	case "", PolicyAllow, PolicyForbid, PolicyReplace:
	default:
		return ErrBadSnapshot
	}
	deadline := time.Duration(payload.Deadline)
	if deadline < 0 || deadline > a.limits.MaxDeadline {
		return ErrBadSnapshot
	}
	if payload.Baseline.IsZero() || payload.Jobs == nil ||
		payload.Skipped < 0 || payload.Replaced < 0 || payload.Completed < 0 {
		return ErrBadSnapshot
	}
	jobs := make(map[string]time.Time, len(payload.Jobs))
	for id, at := range payload.Jobs {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		jobs[id] = at
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.expr = payload.Expr
	a.sched = parsed
	a.policy = payload.Policy
	a.deadline = deadline
	a.baseline = payload.Baseline
	a.jobs = jobs
	a.skipped = payload.Skipped
	a.replaced = payload.Replaced
	a.completed = payload.Completed
	return nil
}
