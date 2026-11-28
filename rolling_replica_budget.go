package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Action kinds returned by Step.
const (
	ActionSurge     = "surge"
	ActionScaleDown = "scale_down"
	ActionWait      = "wait"
)

// Rollout phases reported by Status.
const (
	PhaseProgressing = "progressing"
	PhasePaused      = "paused"
	PhaseFrozen      = "frozen"
	PhaseComplete    = "complete"
)

var (
	ErrInvalidSpec        = errors.New("invalid rolling spec")
	ErrInvalidObservation = errors.New("invalid replica observation")
	ErrRevisionUnknown    = errors.New("revision has never been observed")
	ErrCurrentRevision    = errors.New("revision is already the rollout target")
	ErrRevisionLimit      = errors.New("revision history limit reached")
	ErrNotReady           = errors.New("target revision is not ready")
	ErrBlankReason        = errors.New("pause reason is required")
	ErrNotPaused          = errors.New("rollout is not paused")
	ErrProgressTimeout    = errors.New("progress deadline exceeded")
	ErrBadSnapshot        = errors.New("invalid rollout snapshot")
)

// Spec describes one rollout: the target revision plus the budgets and caps.
type Spec struct {
	Revision               string
	Desired                int
	MaxSurge               int
	MaxUnavailable         int
	StableWindow           int
	RevisionLimit          int
	MaxReplicasPerRevision int
	StepsPerMinute         int
	ProgressDeadline       time.Duration
}

// Action is one replica change emitted by Step; scale down reports Delta -1.
type Action struct {
	Kind     string
	Revision string
	Delta    int
	Reason   string
}

// Status is the externally visible state of the rollout.
type Status struct {
	TargetRevision string
	StableRevision string
	Phase          string
	Desired        int
	TargetTotal    int
	TargetReady    int
	StableTotal    int
	StableReady    int
	Available      int
	ReadyStreak    int
	RevisionCount  int
	Reason         string
}

// Revision is one entry of the revision history.
type Revision struct {
	Name       string
	Total      int
	Ready      int
	Stable     bool
	ObservedAt time.Time
}

type RollingReplicaBudget struct {
	spec Spec
}

func NewRollingReplicaBudget(spec Spec) *RollingReplicaBudget {
	return &RollingReplicaBudget{spec: spec}
}

func (r *RollingReplicaBudget) SetClock(now time.Time) {}

func (r *RollingReplicaBudget) SetSpec(spec Spec) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Observe(rev string, ready, total int) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Step() (Action, error) {
	return Action{}, errNotImplemented
}

func (r *RollingReplicaBudget) Pause(reason string) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Resume() error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Promote(rev string) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Rollback(rev string) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Status() Status {
	return Status{}
}

func (r *RollingReplicaBudget) Deadline(now time.Time) error {
	return errNotImplemented
}

func (r *RollingReplicaBudget) Revisions() []Revision {
	return nil
}

func (r *RollingReplicaBudget) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *RollingReplicaBudget) Restore(data []byte) error {
	return errNotImplemented
}
