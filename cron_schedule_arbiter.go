package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

type CronScheduleArbiter struct {
	limits Limits
}

func NewCronScheduleArbiter(limits Limits) *CronScheduleArbiter {
	return &CronScheduleArbiter{limits: limits}
}

func (a *CronScheduleArbiter) SetClock(now time.Time) {}

func (a *CronScheduleArbiter) SetSchedule(expr string) error {
	return errNotImplemented
}

func (a *CronScheduleArbiter) Next(after time.Time) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

func (a *CronScheduleArbiter) Due(now time.Time) ([]time.Time, error) {
	return nil, errNotImplemented
}

func (a *CronScheduleArbiter) Missed(from, to time.Time, max int) []time.Time {
	return nil
}

func (a *CronScheduleArbiter) Concurrency(policy string) error {
	return errNotImplemented
}

func (a *CronScheduleArbiter) Start(jobID string, at time.Time) error {
	return errNotImplemented
}

func (a *CronScheduleArbiter) Finish(jobID string, at time.Time) error {
	return errNotImplemented
}

func (a *CronScheduleArbiter) SetDeadline(d time.Duration) error {
	return errNotImplemented
}

func (a *CronScheduleArbiter) State() (State, error) {
	return State{}, errNotImplemented
}

func (a *CronScheduleArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *CronScheduleArbiter) Restore(data []byte) error {
	return errNotImplemented
}
