package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

func NewCohortRetentionMatrix(limits Limits) *CohortRetentionMatrix {
	return &CohortRetentionMatrix{limits: limits}
}

func (m *CohortRetentionMatrix) Ingest(ev Event) error {
	return errNotImplemented
}

func (m *CohortRetentionMatrix) Cohort(user string) (string, bool) {
	return "", false
}

func (m *CohortRetentionMatrix) CohortList() []string {
	return nil
}

func (m *CohortRetentionMatrix) Matrix(from, to string) (Matrix, error) {
	return Matrix{}, errNotImplemented
}

func (m *CohortRetentionMatrix) Retention(cohort, period string) (Rate, error) {
	return Rate{}, errNotImplemented
}

func (m *CohortRetentionMatrix) Backfill(ev Event) error {
	return errNotImplemented
}

func (m *CohortRetentionMatrix) Freeze(cohort string) error {
	return errNotImplemented
}

func (m *CohortRetentionMatrix) SetPeriod(p Period) error {
	return errNotImplemented
}

func (m *CohortRetentionMatrix) Stats() Stats {
	return Stats{}
}

func (m *CohortRetentionMatrix) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (m *CohortRetentionMatrix) Restore(data []byte) error {
	return errNotImplemented
}
