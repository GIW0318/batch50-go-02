package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidVersion     = errors.New("invalid version")
	ErrPolicyExists       = errors.New("policy version already registered")
	ErrVersionRegression  = errors.New("policy version must increase")
	ErrPolicyWeaker       = errors.New("policy parameters must strengthen")
	ErrUnknownVersion     = errors.New("policy version unknown")
	ErrUserNotFound       = errors.New("credential not found")
	ErrInvalidFingerprint = errors.New("invalid fingerprint")
	ErrTicketNotFound     = errors.New("rehash ticket not found")
	ErrTicketClosed       = errors.New("rehash ticket already closed")
	ErrConcurrentRehash   = errors.New("rehash already in flight for user")
	ErrBadSnapshot        = errors.New("malformed snapshot payload")
)

const (
	TicketOpen      = "open"
	TicketCommitted = "committed"
	TicketAborted   = "aborted"
)

// Params is one password hashing parameter set.
type Params struct {
	Iterations int
	MemoryKiB  int
}

// Credential is one stored password digest descriptor.
type Credential struct {
	UserID      string
	Fingerprint string
	Version     int
	UpdatedAt   time.Time
}

// RehashPlan states whether a credential should be recomputed on login.
type RehashPlan struct {
	UserID      string
	FromVersion int
	ToVersion   int
	Needed      bool
	Queued      bool
}

// Ticket is one in-flight rehash attempt.
type Ticket struct {
	ID          string
	UserID      string
	FromVersion int
	ToVersion   int
	State       string
	OpenedAt    time.Time
}

// BudgetState reports the migration budget of one login window.
type BudgetState struct {
	Used        int
	Remaining   int
	WindowStart time.Time
}

type PlannerConfig struct {
	MaxMigrationsPerWindow int
	Window                 time.Duration
	MaxOpenTickets         int
}

type CredentialRehashPlanner struct {
	cfg PlannerConfig
}

func NewCredentialRehashPlanner(cfg PlannerConfig) *CredentialRehashPlanner {
	return &CredentialRehashPlanner{cfg: cfg}
}

func (p *CredentialRehashPlanner) SetNow(now time.Time) {
}

func (p *CredentialRehashPlanner) RegisterPolicy(version int, params Params) error {
	return errNotImplemented
}

func (p *CredentialRehashPlanner) CurrentVersion() int {
	return 0
}

func (p *CredentialRehashPlanner) RollbackPolicy(version int) error {
	return errNotImplemented
}

func (p *CredentialRehashPlanner) Enroll(userID, fingerprint string, version int) error {
	return errNotImplemented
}

func (p *CredentialRehashPlanner) Credential(userID string) (Credential, bool) {
	return Credential{}, false
}

func (p *CredentialRehashPlanner) Plan(userID string) (RehashPlan, error) {
	return RehashPlan{}, errNotImplemented
}

func (p *CredentialRehashPlanner) BeginRehash(userID string) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (p *CredentialRehashPlanner) CommitRehash(ticketID, fingerprint string, version int) error {
	return errNotImplemented
}

func (p *CredentialRehashPlanner) AbortRehash(ticketID string) error {
	return errNotImplemented
}

func (p *CredentialRehashPlanner) TicketState(ticketID string) (Ticket, bool) {
	return Ticket{}, false
}

func (p *CredentialRehashPlanner) Budget(userID string) (BudgetState, error) {
	return BudgetState{}, errNotImplemented
}

func (p *CredentialRehashPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *CredentialRehashPlanner) Restore(data []byte) error {
	return errNotImplemented
}
