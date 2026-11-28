package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	ActionPending    = "pending"
	ActionInProgress = "in_progress"
	ActionVerifying  = "verifying"
	ActionClosed     = "closed"
)

var (
	ErrInvalidAction      = errors.New("invalid action item")
	ErrActionNotFound     = errors.New("action not found")
	ErrActionLimit        = errors.New("action limit reached")
	ErrDependencyNotFound = errors.New("dependency target not found")
	ErrDependencyCycle    = errors.New("dependency cycle detected")
	ErrDependencyLimit    = errors.New("dependency limit reached")
	ErrDependenciesOpen   = errors.New("dependencies are still open")
	ErrInvalidTransition  = errors.New("invalid action transition")
	ErrEvidenceRequired   = errors.New("evidence is required")
	ErrEvidenceLimit      = errors.New("evidence limit reached")
	ErrReviewerRequired   = errors.New("reviewer is required")
	ErrReviewerConflict   = errors.New("reviewer must differ from owner")
	ErrNotOverdue         = errors.New("action is not overdue")
	ErrEscalationStep     = errors.New("escalation step out of order")
	ErrEscalationLimit    = errors.New("escalation level limit reached")
	ErrBadSnapshot        = errors.New("invalid ledger snapshot")
)

// LedgerConfig carries the hard caps for the action ledger.
type LedgerConfig struct {
	MaxActions          int
	MaxDependencies     int
	MaxEvidence         int
	MaxEscalationLevels int
}

// ActionItem is one postmortem follow-up registered by an incident owner.
type ActionItem struct {
	Source   string
	Title    string
	Owner    string
	Deadline time.Time
}

// Evidence is one proof item attached before the review.
type Evidence struct {
	ID  string
	URI string
	At  time.Time
}

// ActionState is the visible projection of one action item.
type ActionState struct {
	ID              string
	State           string
	Owner           string
	Deadline        time.Time
	EvidenceCount   int
	Dependencies    []string
	EscalationLevel int
	ClosedAt        time.Time
}

// PostmortemActionLedger tracks follow-up actions, their dependencies,
// evidence, review outcome and overdue escalation watermarks.
type PostmortemActionLedger struct {
	cfg LedgerConfig
	mu  sync.Mutex
}

func NewPostmortemActionLedger(cfg LedgerConfig) *PostmortemActionLedger {
	return &PostmortemActionLedger{cfg: cfg}
}

func (l *PostmortemActionLedger) Register(item ActionItem) (string, error) {
	return "", errNotImplemented
}

func (l *PostmortemActionLedger) AddDependency(actionID, dependsOn string) error {
	return errNotImplemented
}

func (l *PostmortemActionLedger) Start(actionID string, at time.Time) error {
	return errNotImplemented
}

func (l *PostmortemActionLedger) AttachEvidence(actionID string, ev Evidence) error {
	return errNotImplemented
}

func (l *PostmortemActionLedger) SubmitForReview(actionID string) error {
	return errNotImplemented
}

func (l *PostmortemActionLedger) Review(actionID, reviewerID string, approve bool, at time.Time) error {
	return errNotImplemented
}

func (l *PostmortemActionLedger) Escalate(actionID string, step int) (int, error) {
	return 0, errNotImplemented
}

func (l *PostmortemActionLedger) Overdue(now time.Time) []string {
	return nil
}

func (l *PostmortemActionLedger) Status(actionID string) (ActionState, error) {
	return ActionState{}, errNotImplemented
}

func (l *PostmortemActionLedger) Dependencies(actionID string) ([]string, error) {
	return nil, errNotImplemented
}

func (l *PostmortemActionLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *PostmortemActionLedger) Restore(data []byte) error {
	return errNotImplemented
}
