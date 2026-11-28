package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// PTY states.
const (
	StateActive         = "active"
	StatePendingReclaim = "pending_reclaim"
	StateReleased       = "released"
)

var (
	ErrBlankOwner        = errors.New("owner is required")
	ErrBlankSession      = errors.New("session is required")
	ErrPTYLimit          = errors.New("per-user pty limit reached")
	ErrPTYNotFound       = errors.New("pty not found")
	ErrPTYReleased       = errors.New("pty is released")
	ErrPTYPendingReclaim = errors.New("pty is pending reclaim")
	ErrSessionHeld       = errors.New("controlling session is already attached")
	ErrNotAuthorized     = errors.New("session may not write to this pty")
	ErrWriteTooLarge     = errors.New("write exceeds the per-call limit")
	ErrBadTTL            = errors.New("ticket ttl must be positive")
	ErrTTLTooLong        = errors.New("ticket ttl exceeds the limit")
	ErrTicketLimit       = errors.New("per-pty injection ticket limit reached")
	ErrTicketNotFound    = errors.New("injection ticket not found")
	ErrBadSnapshot       = errors.New("invalid pty snapshot")
)

// Limits caps ptys per user, tickets per pty, ticket lifetime and write size.
type Limits struct {
	MaxPTYPerUser    int
	MaxTicketsPerPTY int
	MaxTicketTTL     time.Duration
	MaxWriteBytes    int
}

// PTY is one pseudo terminal allocated to an owner.
type PTY struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`
	Session   string    `json:"session"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// Ticket is one input injection grant.
type Ticket struct {
	ID        string    `json:"id"`
	PTYID     string    `json:"pty_id"`
	Session   string    `json:"session"`
	ExpiresAt time.Time `json:"expires_at"`
	Revoked   bool      `json:"revoked"`
}

// PtyInjectionArbiter owns pseudo terminals and their injection grants.
type PtyInjectionArbiter struct {
	mu      sync.Mutex
	limits  Limits
	now     time.Time
	session string
	ptys    map[string]*PTY
	tickets map[string]*Ticket
	seq     int64
}

func NewPtyInjectionArbiter(limits Limits) *PtyInjectionArbiter {
	return &PtyInjectionArbiter{
		limits:  limits,
		ptys:    map[string]*PTY{},
		tickets: map[string]*Ticket{},
	}
}

func (a *PtyInjectionArbiter) SetNow(now time.Time) {}

func (a *PtyInjectionArbiter) SetSession(session string) {}

func (a *PtyInjectionArbiter) Allocate(owner string) (PTY, error) {
	return PTY{}, errNotImplemented
}

func (a *PtyInjectionArbiter) Attach(ptyID, session string) error {
	return errNotImplemented
}

func (a *PtyInjectionArbiter) EndSession(session string) []string {
	return nil
}

func (a *PtyInjectionArbiter) GrantInject(ptyID, to string, ttl time.Duration) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (a *PtyInjectionArbiter) RevokeInject(ticket string) error {
	return errNotImplemented
}

func (a *PtyInjectionArbiter) CanInject(ptyID, from string) bool {
	return false
}

func (a *PtyInjectionArbiter) Write(ptyID string, data []byte) (int, error) {
	return 0, errNotImplemented
}

func (a *PtyInjectionArbiter) Release(ptyID string) error {
	return errNotImplemented
}

func (a *PtyInjectionArbiter) PTYInfo(ptyID string) (PTY, bool) {
	return PTY{}, false
}

func (a *PtyInjectionArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *PtyInjectionArbiter) Restore(data []byte) error {
	return errNotImplemented
}
