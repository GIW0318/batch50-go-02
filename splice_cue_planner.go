package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidConfig       = errors.New("invalid cue config")
	ErrInvalidCue          = errors.New("invalid cue")
	ErrNegativeTime        = errors.New("negative timeline position")
	ErrDuplicateCue        = errors.New("cue already exists")
	ErrCueNotFound         = errors.New("cue not found")
	ErrInvalidDuration     = errors.New("invalid cue duration")
	ErrCueTooLong          = errors.New("cue duration exceeds maximum")
	ErrInvalidPriority     = errors.New("invalid cue priority")
	ErrNoSlot              = errors.New("no free cue slot")
	ErrInvalidWindow       = errors.New("invalid query window")
	ErrDailyBudgetExceeded = errors.New("daily splice budget exceeded")
	ErrPlannerCommitted    = errors.New("cue plan is committed")
	ErrBadSnapshot         = errors.New("invalid cue snapshot")
)

// Cue lifecycle states.
const (
	CuePending   = "pending"
	CueCommitted = "committed"
	CueCanceled  = "canceled"
	CueEffective = "effective"
)

const (
	cueSnapshotVersion = 1
	msPerDay           = int64(24 * 60 * 60 * 1000)
	maxInt64           = int64(^uint64(0) >> 1)
)

// CueConfig fixes the segment grid and the scheduling limits.
type CueConfig struct {
	SegmentMs     int64
	MinGapMs      int64
	MaxCueMs      int64
	DailyBudgetMs int64
}

// Cue is one splice insertion point on the live timeline.
type Cue struct {
	ID          string
	RequestedMs int64
	DurationMs  int64
	Priority    int
	StartMs     int64
	EndMs       int64
	DayStartMs  int64
	State       string
}

// SpliceCuePlanner schedules insertion cues on segment boundaries.
type SpliceCuePlanner struct {
	mu        sync.Mutex
	cfg       CueConfig
	cues      map[string]Cue
	order     []string
	committed bool
}

type plannerSnapshot struct {
	Version   int             `json:"version"`
	Config    CueConfig       `json:"config"`
	Cues      []Cue           `json:"cues"`
	Order     []string        `json:"order"`
	Committed bool            `json:"committed"`
	Usage     map[int64]int64 `json:"usage"`
}

func NewSpliceCuePlanner(cfg CueConfig) (*SpliceCuePlanner, error) {
	if !validConfig(cfg) {
		return nil, ErrInvalidConfig
	}
	return &SpliceCuePlanner{
		cfg:   cfg,
		cues:  make(map[string]Cue),
		order: make([]string, 0),
	}, nil
}

func (p *SpliceCuePlanner) Align(atMs int64) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return alignTo(atMs, p.cfg.SegmentMs)
}

func (p *SpliceCuePlanner) AddCue(id string, requestedMs, durationMs int64, priority int) (Cue, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.committed {
		return Cue{}, ErrPlannerCommitted
	}
	if strings.TrimSpace(id) == "" {
		return Cue{}, ErrInvalidCue
	}
	if _, exists := p.cues[id]; exists {
		return Cue{}, ErrDuplicateCue
	}
	if durationMs <= 0 {
		return Cue{}, ErrInvalidDuration
	}
	if cueTooLong(durationMs, priority, p.cfg) {
		return Cue{}, ErrCueTooLong
	}
	if priority < 0 {
		return Cue{}, ErrInvalidPriority
	}
	if requestedMs < 0 {
		return Cue{}, ErrNegativeTime
	}

	start := alignTo(requestedMs, p.cfg.SegmentMs)
	if start < 0 || durationMs > maxInt64-start {
		return Cue{}, ErrNoSlot
	}

	candidate := Cue{
		ID:          id,
		RequestedMs: requestedMs,
		DurationMs:  durationMs,
		Priority:    priority,
		StartMs:     start,
		EndMs:       start + durationMs,
		DayStartMs:  dayStartFor(start),
		State:       CuePending,
	}

	staged := cloneCues(p.cues)
	staged[id] = candidate
	stagedOrder := append(append([]string(nil), p.order...), id)
	if err := p.plan(staged, stagedOrder); err != nil {
		return Cue{}, err
	}
	if err := checkDailyBudget(staged, p.cfg); err != nil {
		return Cue{}, err
	}

	p.cues = staged
	p.order = stagedOrder
	return staged[id], nil
}

func (p *SpliceCuePlanner) SetPriority(id string, priority int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.committed {
		return ErrPlannerCommitted
	}
	cue, exists := p.cues[id]
	if !exists {
		return ErrCueNotFound
	}
	if priority < 0 {
		return ErrInvalidPriority
	}
	if cue.Priority == priority {
		return nil
	}

	staged := cloneCues(p.cues)
	cue.Priority = priority
	staged[id] = cue
	if err := p.plan(staged, p.order); err != nil {
		return err
	}
	if err := checkDailyBudget(staged, p.cfg); err != nil {
		return err
	}

	p.cues = staged
	return nil
}

func (p *SpliceCuePlanner) Validate() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !validConfig(p.cfg) {
		return ErrInvalidConfig
	}
	cues := make([]Cue, 0, len(p.cues))
	for _, cue := range p.cues {
		cues = append(cues, cue)
	}
	if err := validateState(p.cfg, cues, p.order, p.committed); err != nil {
		if errors.Is(err, ErrBadSnapshot) {
			return ErrNoSlot
		}
		return err
	}
	return nil
}

func (p *SpliceCuePlanner) Window(fromMs, toMs int64) ([]Cue, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if fromMs >= toMs {
		return nil, ErrInvalidWindow
	}
	result := make([]Cue, 0)
	for _, cue := range p.cues {
		if cue.EndMs > fromMs && cue.StartMs < toMs {
			result = append(result, cue)
		}
	}
	sortCues(result, p.order)
	return result, nil
}

func (p *SpliceCuePlanner) Commit() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.committed {
		return nil
	}
	for id, cue := range p.cues {
		if cue.State == CuePending {
			cue.State = CueCommitted
			p.cues[id] = cue
		}
	}
	p.committed = true
	return nil
}

func (p *SpliceCuePlanner) Cancel(id string, atMs int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	cue, exists := p.cues[id]
	if !exists {
		return ErrCueNotFound
	}
	if cue.State == CueCanceled || cue.State == CueEffective {
		return nil
	}
	if atMs < 0 {
		return ErrNegativeTime
	}
	if atMs < cue.StartMs {
		cue.State = CueCanceled
	} else {
		cue.State = CueEffective
	}
	p.cues[id] = cue
	return nil
}

func (p *SpliceCuePlanner) Cues() []Cue {
	p.mu.Lock()
	defer p.mu.Unlock()

	result := make([]Cue, 0, len(p.cues))
	for _, cue := range p.cues {
		result = append(result, cue)
	}
	sortCues(result, p.order)
	return result
}

func (p *SpliceCuePlanner) Budget(dayStartMs int64) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if dayStartMs < 0 {
		return 0, ErrNegativeTime
	}
	var total int64
	for _, cue := range p.cues {
		if cue.State == CueCanceled || cue.DayStartMs != dayStartMs {
			continue
		}
		if cue.DurationMs > maxInt64-total {
			return 0, ErrDailyBudgetExceeded
		}
		total += cue.DurationMs
	}
	return total, nil
}

func (p *SpliceCuePlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	usage := cueUsage(p.cues)
	cues := make([]Cue, 0, len(p.order))
	for _, id := range p.order {
		if cue, exists := p.cues[id]; exists {
			cues = append(cues, cue)
		}
	}
	data := plannerSnapshot{
		Version:   cueSnapshotVersion,
		Config:    p.cfg,
		Cues:      cues,
		Order:     append([]string(nil), p.order...),
		Committed: p.committed,
		Usage:     usage,
	}
	return json.Marshal(data)
}

func (p *SpliceCuePlanner) Restore(data []byte) error {
	var snapshot plannerSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrBadSnapshot
	}
	if snapshot.Version != cueSnapshotVersion || !validConfig(snapshot.Config) {
		return ErrBadSnapshot
	}
	if err := validateState(snapshot.Config, snapshot.Cues, snapshot.Order, snapshot.Committed); err != nil {
		return ErrBadSnapshot
	}
	if !sameUsage(snapshot.Usage, cueUsageSlice(snapshot.Cues)) {
		return ErrBadSnapshot
	}

	cues := make(map[string]Cue, len(snapshot.Cues))
	for _, cue := range snapshot.Cues {
		cues[cue.ID] = cue
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = snapshot.Config
	p.cues = cues
	p.order = append([]string(nil), snapshot.Order...)
	p.committed = snapshot.Committed
	return nil
}

func (p *SpliceCuePlanner) plan(cues map[string]Cue, order []string) error {
	orderIndex := make(map[string]int, len(order))
	fixed := make([]Cue, 0, len(cues))
	movable := make([]Cue, 0, len(cues))
	for i, id := range order {
		orderIndex[id] = i
		cue, exists := cues[id]
		if !exists || cue.State == CueCanceled {
			continue
		}
		if cue.State == CueEffective {
			fixed = append(fixed, cue)
			continue
		}
		movable = append(movable, cue)
	}
	sort.SliceStable(fixed, func(i, j int) bool {
		if fixed[i].StartMs != fixed[j].StartMs {
			return fixed[i].StartMs < fixed[j].StartMs
		}
		return orderIndex[fixed[i].ID] < orderIndex[fixed[j].ID]
	})
	sort.SliceStable(movable, func(i, j int) bool {
		if movable[i].Priority != movable[j].Priority {
			return movable[i].Priority > movable[j].Priority
		}
		return orderIndex[movable[i].ID] < orderIndex[movable[j].ID]
	})

	placed := append([]Cue(nil), fixed...)
	for _, cue := range movable {
		requestedStart := alignTo(cue.RequestedMs, p.cfg.SegmentMs)
		if requestedStart < 0 || cue.DurationMs > maxInt64-requestedStart {
			return ErrNoSlot
		}

		dayEnd := dayStartFor(requestedStart) + msPerDay
		start, err := findSlot(requestedStart, cue.DurationMs, placed, p.cfg, dayEnd)
		if errors.Is(err, ErrNoSlot) {
			if mergedStart, ok := mergeAtTail(cue, placed, p.cfg); ok {
				start = mergedStart
				err = nil
			} else {
				start, err = findSlot(requestedStart, cue.DurationMs, placed, p.cfg, 0)
			}
		}
		if err != nil {
			return err
		}
		if start < 0 || cue.DurationMs > maxInt64-start {
			return ErrNoSlot
		}

		cue.StartMs = start
		cue.EndMs = start + cue.DurationMs
		cue.DayStartMs = dayStartFor(start)
		cues[cue.ID] = cue
		placed = append(placed, cue)
	}
	return nil
}

func findSlot(start, duration int64, placed []Cue, cfg CueConfig, limit int64) (int64, error) {
	if start < 0 || duration > maxInt64-start {
		return 0, ErrNoSlot
	}
	for {
		if limit > 0 && start >= limit {
			return 0, ErrNoSlot
		}
		conflictEnd := int64(-1)
		end := start + duration
		for _, other := range placed {
			if windowsConflict(start, end, other.StartMs, other.EndMs, cfg.MinGapMs) && other.EndMs > conflictEnd {
				conflictEnd = other.EndMs
			}
		}
		if conflictEnd < 0 {
			return start, nil
		}
		if conflictEnd > maxInt64-cfg.MinGapMs {
			return 0, ErrNoSlot
		}
		next := alignTo(conflictEnd+cfg.MinGapMs, cfg.SegmentMs)
		if next <= start || next < 0 || duration > maxInt64-next {
			return 0, ErrNoSlot
		}
		start = next
	}
}

func mergeAtTail(cue Cue, placed []Cue, cfg CueConfig) (int64, bool) {
	requestedStart := alignTo(cue.RequestedMs, cfg.SegmentMs)
	best := -1
	for i, other := range placed {
		if cue.Priority >= other.Priority || other.DayStartMs != dayStartFor(requestedStart) {
			continue
		}
		if requestedStart < other.EndMs || requestedStart >= other.EndMs+cfg.MinGapMs {
			continue
		}
		if other.DurationMs > cfg.MaxCueMs-cue.DurationMs {
			continue
		}
		start := other.EndMs
		if start < 0 || cue.DurationMs > maxInt64-start {
			continue
		}
		end := start + cue.DurationMs
		valid := true
		for j, candidate := range placed {
			if j == i {
				continue
			}
			if windowsConflict(start, end, candidate.StartMs, candidate.EndMs, cfg.MinGapMs) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if best < 0 || other.Priority > placed[best].Priority ||
			(other.Priority == placed[best].Priority && other.StartMs < placed[best].StartMs) {
			best = i
		}
	}
	if best < 0 {
		return 0, false
	}
	return placed[best].EndMs, true
}

func checkDailyBudget(cues map[string]Cue, cfg CueConfig) error {
	for _, used := range cueUsage(cues) {
		if used > cfg.DailyBudgetMs {
			return ErrDailyBudgetExceeded
		}
	}
	return nil
}

func cueUsage(cues map[string]Cue) map[int64]int64 {
	usage := make(map[int64]int64)
	for _, cue := range cues {
		addCueUsage(usage, cue)
	}
	return usage
}

func cueUsageSlice(cues []Cue) map[int64]int64 {
	usage := make(map[int64]int64)
	for _, cue := range cues {
		addCueUsage(usage, cue)
	}
	return usage
}

func addCueUsage(usage map[int64]int64, cue Cue) {
	if cue.State == CueCanceled {
		return
	}
	if cue.DurationMs > maxInt64-usage[cue.DayStartMs] {
		usage[cue.DayStartMs] = maxInt64
		return
	}
	usage[cue.DayStartMs] += cue.DurationMs
}

func sameUsage(a, b map[int64]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for day, used := range a {
		if b[day] != used {
			return false
		}
	}
	return true
}

func validateState(cfg CueConfig, cues []Cue, order []string, committed bool) error {
	if len(cues) != len(order) {
		return ErrBadSnapshot
	}

	byID := make(map[string]Cue, len(cues))
	for _, cue := range cues {
		if strings.TrimSpace(cue.ID) == "" || cue.RequestedMs < 0 || cue.Priority < 0 {
			return ErrBadSnapshot
		}
		if cue.DurationMs <= 0 || cueTooLong(cue.DurationMs, cue.Priority, cfg) {
			return ErrBadSnapshot
		}
		if cue.StartMs < 0 || cue.StartMs%cfg.SegmentMs != 0 ||
			cue.DurationMs > maxInt64-cue.StartMs {
			return ErrBadSnapshot
		}
		if cue.EndMs != cue.StartMs+cue.DurationMs || cue.DayStartMs != dayStartFor(cue.StartMs) {
			return ErrBadSnapshot
		}
		switch cue.State {
		case CuePending:
			if committed {
				return ErrBadSnapshot
			}
		case CueCommitted:
			if !committed {
				return ErrBadSnapshot
			}
		case CueCanceled, CueEffective:
		default:
			return ErrBadSnapshot
		}
		if _, exists := byID[cue.ID]; exists {
			return ErrBadSnapshot
		}
		byID[cue.ID] = cue
	}

	seen := make(map[string]struct{}, len(order))
	for _, id := range order {
		if _, exists := byID[id]; !exists {
			return ErrBadSnapshot
		}
		if _, duplicate := seen[id]; duplicate {
			return ErrBadSnapshot
		}
		seen[id] = struct{}{}
	}

	active := make([]Cue, 0, len(cues))
	usage := make(map[int64]int64)
	for _, cue := range cues {
		if cue.State == CueCanceled {
			continue
		}
		active = append(active, cue)
		if cue.DurationMs > maxInt64-usage[cue.DayStartMs] {
			return ErrDailyBudgetExceeded
		}
		usage[cue.DayStartMs] += cue.DurationMs
	}
	for _, used := range usage {
		if used > cfg.DailyBudgetMs {
			return ErrDailyBudgetExceeded
		}
	}

	sort.SliceStable(active, func(i, j int) bool {
		if active[i].StartMs != active[j].StartMs {
			return active[i].StartMs < active[j].StartMs
		}
		return active[i].EndMs < active[j].EndMs
	})
	for i := 1; i < len(active); i++ {
		if active[i].StartMs < active[i-1].EndMs {
			return ErrNoSlot
		}
	}
	return nil
}

func windowsConflict(aStart, aEnd, bStart, bEnd, gap int64) bool {
	if aEnd > maxInt64-gap || bEnd > maxInt64-gap {
		return aStart < bEnd || bStart < aEnd
	}
	return aStart < bEnd+gap && bStart < aEnd+gap
}

func cloneCues(source map[string]Cue) map[string]Cue {
	result := make(map[string]Cue, len(source))
	for id, cue := range source {
		result[id] = cue
	}
	return result
}

func sortCues(cues []Cue, order []string) {
	orderIndex := make(map[string]int, len(order))
	for i, id := range order {
		orderIndex[id] = i
	}
	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].StartMs != cues[j].StartMs {
			return cues[i].StartMs < cues[j].StartMs
		}
		left, leftOK := orderIndex[cues[i].ID]
		right, rightOK := orderIndex[cues[j].ID]
		if leftOK && rightOK {
			return left < right
		}
		if cues[i].EndMs != cues[j].EndMs {
			return cues[i].EndMs < cues[j].EndMs
		}
		return cues[i].ID < cues[j].ID
	})
}

func alignTo(atMs, segmentMs int64) int64 {
	if segmentMs <= 0 {
		return atMs
	}
	q := atMs / segmentMs
	if atMs%segmentMs > 0 {
		if q == maxInt64 {
			return maxInt64
		}
		q++
	}
	if q > 0 && q > maxInt64/segmentMs {
		return maxInt64
	}
	if q < 0 && q < (-maxInt64-1)/segmentMs {
		return -maxInt64 - 1
	}
	return q * segmentMs
}

func dayStartFor(atMs int64) int64 {
	q := atMs / msPerDay
	if atMs%msPerDay < 0 {
		q--
	}
	return q * msPerDay
}

func validConfig(cfg CueConfig) bool {
	return cfg.SegmentMs > 0 && cfg.MinGapMs > 0 && cfg.MaxCueMs > 0 && cfg.DailyBudgetMs > 0
}

func cueTooLong(durationMs int64, priority int, cfg CueConfig) bool {
	if durationMs <= cfg.MaxCueMs {
		return false
	}
	if priority < 9 || durationMs%cfg.SegmentMs != 0 {
		return true
	}
	return durationMs > cfg.MaxCueMs && durationMs-cfg.MaxCueMs > cfg.MaxCueMs
}
