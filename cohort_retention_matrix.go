package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlankUser         = errors.New("user id is required")
	ErrInvalidEvent      = errors.New("event time is required")
	ErrUnknownCohort     = errors.New("cohort not found")
	ErrFrozenCohort      = errors.New("cohort is frozen")
	ErrInvalidPeriodUnit = errors.New("period unit must be month or week")
	ErrBlankPeriod       = errors.New("period label is required")
	ErrBadPeriod         = errors.New("period label does not match the current unit")
	ErrPeriodLocked      = errors.New("period unit cannot change after events were recorded")
	ErrBadRange          = errors.New("range start is after range end")
	ErrPeriodLimit       = errors.New("period range exceeds the limit")
	ErrUserLimit         = errors.New("user limit reached")
	ErrEventLimit        = errors.New("event limit reached")
	ErrBadSnapshot       = errors.New("invalid retention snapshot")
)

const (
	PeriodMonth = "month"
	PeriodWeek  = "week"

	snapshotVersion = 1
)

// Event is one activity record of a user.
type Event struct {
	User string    `json:"user"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
}

// Period selects how activity is bucketed.
type Period struct {
	Unit string `json:"unit"`
}

// Rate is the retention of one cohort in one period. Total is the number of
// users in the cohort and Kept is how many of them were active in the period.
type Rate struct {
	Kept  int64   `json:"kept"`
	Total int64   `json:"total"`
	Ratio float64 `json:"ratio"`
}

// Matrix is a cohort-by-period retention grid in row-major order.
type Matrix struct {
	Cohorts []string `json:"cohorts"`
	Periods []string `json:"periods"`
	Cells   []Rate   `json:"cells"`
}

// Stats is a counters view of the tracker.
type Stats struct {
	Users   int `json:"users"`
	Cohorts int `json:"cohorts"`
	Events  int `json:"events"`
	Frozen  int `json:"frozen"`
}

// Limits caps users, events and the width of a matrix.
type Limits struct {
	MaxUsers   int
	MaxEvents  int
	MaxPeriods int
}

// CohortRetentionMatrix assigns users to the period of their first activity
// and keeps per-period activity for retention queries.
type CohortRetentionMatrix struct {
	mu      sync.Mutex
	limits  Limits
	unit    string
	cohorts map[string]string
	active  map[string]map[string]bool
	frozen  map[string]bool
	events  int
}

type periodPoint struct {
	label string
	start time.Time
}

type snapshotData struct {
	Version int                        `json:"version"`
	Unit    string                     `json:"unit"`
	Cohorts map[string]string          `json:"cohorts"`
	Active  map[string]map[string]bool `json:"active"`
	Frozen  map[string]bool            `json:"frozen"`
	Events  int                        `json:"events"`
}

func NewCohortRetentionMatrix(limits Limits) *CohortRetentionMatrix {
	return &CohortRetentionMatrix{
		limits:  limits,
		unit:    PeriodMonth,
		cohorts: make(map[string]string),
		active:  make(map[string]map[string]bool),
		frozen:  make(map[string]bool),
	}
}

func (m *CohortRetentionMatrix) Ingest(ev Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.record(ev, false)
}

func (m *CohortRetentionMatrix) Cohort(user string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cohort, ok := m.cohorts[user]
	return cohort, ok
}

func (m *CohortRetentionMatrix) CohortList() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.cohortListLocked()
}

func (m *CohortRetentionMatrix) Matrix(from, to string) (Matrix, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	start, err := m.parsePeriod(from)
	if err != nil {
		return Matrix{}, err
	}
	end, err := m.parsePeriod(to)
	if err != nil {
		return Matrix{}, err
	}
	if start.start.After(end.start) {
		return Matrix{}, ErrBadRange
	}

	width, err := m.rangeWidth(start, end)
	if err != nil {
		return Matrix{}, err
	}
	if m.limits.MaxPeriods > 0 && width > int64(m.limits.MaxPeriods) {
		return Matrix{}, ErrPeriodLimit
	}

	periods := make([]string, 0, int(width))
	for label := start.label; ; {
		periods = append(periods, label)
		if label == end.label {
			break
		}
		label = m.nextPeriod(label)
	}

	cohorts := make([]string, 0)
	for _, cohort := range m.cohorts {
		if cohort >= from && cohort <= to {
			cohorts = append(cohorts, cohort)
		}
	}
	cohorts = uniqueSorted(cohorts)

	rowCounts := make(map[string]int64, len(cohorts))
	for _, cohort := range m.cohorts {
		if cohort >= from && cohort <= to {
			rowCounts[cohort]++
		}
	}

	keptCounts := make(map[string]map[string]int64, len(cohorts))
	for period, users := range m.active {
		for user := range users {
			cohort := m.cohorts[user]
			if cohort < from || cohort > to {
				continue
			}
			if keptCounts[cohort] == nil {
				keptCounts[cohort] = make(map[string]int64, len(periods))
			}
			keptCounts[cohort][period]++
		}
	}

	cells := make([]Rate, 0, len(cohorts)*len(periods))
	for _, cohort := range cohorts {
		for _, period := range periods {
			cells = append(cells, rate(keptCounts[cohort][period], rowCounts[cohort]))
		}
	}

	return Matrix{
		Cohorts: cohorts,
		Periods: periods,
		Cells:   cells,
	}, nil
}

func (m *CohortRetentionMatrix) Retention(cohort, period string) (Rate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.cohortExistsLocked(cohort) {
		return Rate{}, ErrUnknownCohort
	}
	if _, err := m.parsePeriod(period); err != nil {
		return Rate{}, err
	}

	var total, kept int64
	for user, assigned := range m.cohorts {
		if assigned != cohort {
			continue
		}
		total++
		if m.active[period][user] {
			kept++
		}
	}
	return rate(kept, total), nil
}

func (m *CohortRetentionMatrix) Backfill(ev Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.record(ev, true)
}

func (m *CohortRetentionMatrix) Freeze(cohort string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.cohortExistsLocked(cohort) {
		return ErrUnknownCohort
	}
	m.frozen[cohort] = true
	return nil
}

func (m *CohortRetentionMatrix) SetPeriod(p Period) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if p.Unit != PeriodMonth && p.Unit != PeriodWeek {
		return ErrInvalidPeriodUnit
	}
	if m.unit == p.Unit {
		return nil
	}
	if m.events > 0 {
		return ErrPeriodLocked
	}
	m.unit = p.Unit
	return nil
}

func (m *CohortRetentionMatrix) Stats() Stats {
	m.mu.Lock()
	defer m.mu.Unlock()

	return Stats{
		Users:   len(m.cohorts),
		Cohorts: len(m.cohortListLocked()),
		Events:  m.events,
		Frozen:  len(m.frozen),
	}
}

func (m *CohortRetentionMatrix) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	active := make(map[string]map[string]bool, len(m.active))
	for period, users := range m.active {
		active[period] = make(map[string]bool, len(users))
		for user, present := range users {
			active[period][user] = present
		}
	}
	frozen := make(map[string]bool, len(m.frozen))
	for cohort, isFrozen := range m.frozen {
		frozen[cohort] = isFrozen
	}

	data, err := json.Marshal(snapshotData{
		Version: snapshotVersion,
		Unit:    m.unit,
		Cohorts: m.cohorts,
		Active:  active,
		Frozen:  frozen,
		Events:  m.events,
	})
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func (m *CohortRetentionMatrix) Restore(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	var snap snapshotData
	if err := decoder.Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrBadSnapshot
	}

	if err := m.validateSnapshot(&snap); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.unit = snap.Unit
	m.cohorts = snap.Cohorts
	m.active = snap.Active
	m.frozen = snap.Frozen
	m.events = snap.Events
	return nil
}

func (m *CohortRetentionMatrix) record(ev Event, backfill bool) error {
	if strings.TrimSpace(ev.User) == "" {
		return ErrBlankUser
	}
	if ev.At.IsZero() {
		return ErrInvalidEvent
	}

	period := m.label(ev.At)
	cohort, exists := m.cohorts[ev.User]
	if backfill {
		if exists && m.frozen[cohort] {
			return ErrFrozenCohort
		}
		if !exists && m.frozen[period] {
			return ErrFrozenCohort
		}
	}

	if !exists && m.limits.MaxUsers > 0 && len(m.cohorts) >= m.limits.MaxUsers {
		return ErrUserLimit
	}
	if m.limits.MaxEvents > 0 && m.events >= m.limits.MaxEvents {
		return ErrEventLimit
	}

	if !exists {
		m.cohorts[ev.User] = period
	}
	if m.active[period] == nil {
		m.active[period] = make(map[string]bool)
	}
	m.active[period][ev.User] = true
	m.events++
	return nil
}

func (m *CohortRetentionMatrix) cohortListLocked() []string {
	cohorts := make([]string, 0)
	seen := make(map[string]struct{})
	for _, cohort := range m.cohorts {
		if _, ok := seen[cohort]; ok {
			continue
		}
		seen[cohort] = struct{}{}
		cohorts = append(cohorts, cohort)
	}
	sort.Strings(cohorts)
	return cohorts
}

func (m *CohortRetentionMatrix) cohortExistsLocked(cohort string) bool {
	for _, assigned := range m.cohorts {
		if assigned == cohort {
			return true
		}
	}
	return false
}

func (m *CohortRetentionMatrix) label(at time.Time) string {
	if m.unit == PeriodWeek {
		year, week := at.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	}
	return fmt.Sprintf("%04d-%02d", at.Year(), int(at.Month()))
}

func (m *CohortRetentionMatrix) parsePeriod(label string) (periodPoint, error) {
	if strings.TrimSpace(label) == "" {
		return periodPoint{}, ErrBlankPeriod
	}
	switch m.unit {
	case PeriodMonth:
		year, month, err := parseMonthLabel(label)
		if err != nil {
			return periodPoint{}, ErrBadPeriod
		}
		return periodPoint{
			label: fmt.Sprintf("%04d-%02d", year, month),
			start: time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC),
		}, nil
	case PeriodWeek:
		year, week, err := parseWeekLabel(label)
		if err != nil {
			return periodPoint{}, ErrBadPeriod
		}
		start := isoWeekStart(year, week)
		gotYear, gotWeek := start.ISOWeek()
		if gotYear != year || gotWeek != week {
			return periodPoint{}, ErrBadPeriod
		}
		return periodPoint{
			label: fmt.Sprintf("%04d-W%02d", year, week),
			start: start,
		}, nil
	default:
		return periodPoint{}, ErrInvalidPeriodUnit
	}
}

func (m *CohortRetentionMatrix) nextPeriod(label string) string {
	if m.unit == PeriodMonth {
		year, month, _ := parseMonthLabel(label)
		if month == 12 {
			return fmt.Sprintf("%04d-01", year+1)
		}
		return fmt.Sprintf("%04d-%02d", year, month+1)
	}

	year, week, _ := parseWeekLabel(label)
	next := isoWeekStart(year, week).AddDate(0, 0, 7)
	nextYear, nextWeek := next.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", nextYear, nextWeek)
}

func (m *CohortRetentionMatrix) rangeWidth(from, to periodPoint) (int64, error) {
	if m.unit == PeriodMonth {
		fromYear, fromMonth, _ := parseMonthLabel(from.label)
		toYear, toMonth, _ := parseMonthLabel(to.label)
		width := int64(toYear-fromYear)*12 + int64(toMonth-fromMonth) + 1
		if width <= 0 {
			return 0, ErrBadRange
		}
		return width, nil
	}

	days := (to.start.Unix() - from.start.Unix()) / 86400
	if days < 0 {
		return 0, ErrBadRange
	}
	return days/7 + 1, nil
}

func (m *CohortRetentionMatrix) validateSnapshot(snap *snapshotData) error {
	if snap.Version != snapshotVersion || (snap.Unit != PeriodMonth && snap.Unit != PeriodWeek) {
		return ErrBadSnapshot
	}
	if snap.Cohorts == nil {
		return ErrBadSnapshot
	}
	if snap.Active == nil {
		snap.Active = make(map[string]map[string]bool)
	}
	if snap.Frozen == nil {
		snap.Frozen = make(map[string]bool)
	}
	if snap.Events < 0 || snap.Events < len(snap.Cohorts) {
		return ErrBadSnapshot
	}
	if m.limits.MaxUsers > 0 && len(snap.Cohorts) > m.limits.MaxUsers {
		return ErrBadSnapshot
	}
	if m.limits.MaxEvents > 0 && snap.Events > m.limits.MaxEvents {
		return ErrBadSnapshot
	}

	validator := CohortRetentionMatrix{unit: snap.Unit}
	for user, cohort := range snap.Cohorts {
		if strings.TrimSpace(user) == "" {
			return ErrBadSnapshot
		}
		if _, err := validator.parsePeriod(cohort); err != nil {
			return ErrBadSnapshot
		}
	}
	for cohort := range snap.Frozen {
		if !snap.Frozen[cohort] {
			return ErrBadSnapshot
		}
		if _, exists := cohortIn(snap.Cohorts, cohort); !exists {
			return ErrBadSnapshot
		}
	}
	for period, users := range snap.Active {
		if _, err := validator.parsePeriod(period); err != nil {
			return ErrBadSnapshot
		}
		for user, present := range users {
			if !present {
				return ErrBadSnapshot
			}
			if _, exists := snap.Cohorts[user]; !exists {
				return ErrBadSnapshot
			}
		}
	}
	for user, cohort := range snap.Cohorts {
		if !snap.Active[cohort][user] {
			return ErrBadSnapshot
		}
	}
	return nil
}

func rate(kept, total int64) Rate {
	ratio := float64(0)
	if total > 0 {
		ratio = float64(kept) / float64(total)
	}
	return Rate{Kept: kept, Total: total, Ratio: ratio}
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	sort.Strings(values)
	result := values[:1]
	for _, value := range values[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}
	return result
}

func cohortIn(cohorts map[string]string, target string) (string, bool) {
	for _, cohort := range cohorts {
		if cohort == target {
			return cohort, true
		}
	}
	return "", false
}

func parseMonthLabel(label string) (int, int, error) {
	if len(label) != len("2006-01") || label[4] != '-' {
		return 0, 0, fmt.Errorf("bad month label")
	}
	year, err := fixedDigits(label[:4])
	if err != nil {
		return 0, 0, err
	}
	month, err := fixedDigits(label[5:])
	if err != nil || month < 1 || month > 12 {
		return 0, 0, fmt.Errorf("bad month label")
	}
	return year, month, nil
}

func parseWeekLabel(label string) (int, int, error) {
	if len(label) != len("2006-W02") || label[4] != '-' || label[5] != 'W' {
		return 0, 0, fmt.Errorf("bad week label")
	}
	year, err := fixedDigits(label[:4])
	if err != nil {
		return 0, 0, err
	}
	week, err := fixedDigits(label[6:])
	if err != nil || week < 1 || week > 53 {
		return 0, 0, fmt.Errorf("bad week label")
	}
	return year, week, nil
}

func fixedDigits(value string) (int, error) {
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, fmt.Errorf("non-digit value")
		}
	}
	return strconv.Atoi(value)
}

func isoWeekStart(year, week int) time.Time {
	jan4 := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	offset := (int(jan4.Weekday()) + 6) % 7
	start := jan4.AddDate(0, 0, -offset)
	return start.AddDate(0, 0, (week-1)*7)
}
