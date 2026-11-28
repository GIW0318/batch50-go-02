package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidUser     = errors.New("invalid user")
	ErrInvalidReason   = errors.New("invalid rotation reason")
	ErrInvalidOp       = errors.New("unknown operation")
	ErrSessionNotFound = errors.New("session not found")
	ErrSessionClosed   = errors.New("session closed")
	ErrQuotaExceeded   = errors.New("session quota exceeded")
	ErrBadSnapshot     = errors.New("malformed snapshot payload")
)

const (
	SessionActive   = "active"
	SessionDraining = "draining"
	SessionClosed   = "closed"
	SessionRevoked  = "revoked"

	OpRead  = "read"
	OpWrite = "write"

	ReasonPrivilegeChange = "privilege_change"
	ReasonPasswordChange  = "password_change"
	ReasonRevoked         = "revoked"

	DenyWriteForbidden   = "write_forbidden"
	DenySessionClosed    = "session_closed"
	DenyUnknownOperation = "unknown_operation"
)

type Attrs struct {
	Roles      []string
	Privileged bool
}

type Session struct {
	ID         string
	UserID     string
	Generation int
	State      string
	Attrs      Attrs
	CreatedAt  time.Time
	RotatedAt  time.Time
}

type Decision struct {
	Allowed    bool
	Reason     string
	SessionID  string
	AuditID    string
	Generation int
}

type Drain struct {
	SessionID string
	UserID    string
	StartedAt time.Time
	Until     time.Time
	Completed bool
	ReadOnly  bool
}

type FenceConfig struct {
	MaxActivePerUser int
	DrainWindow      time.Duration
}

type SessionRotationFence struct {
	cfg FenceConfig
}

func NewSessionRotationFence(cfg FenceConfig) *SessionRotationFence {
	return &SessionRotationFence{cfg: cfg}
}

func (f *SessionRotationFence) SetNow(now time.Time) {
}

func (f *SessionRotationFence) Create(userID string, attrs Attrs) (Session, error) {
	return Session{}, errNotImplemented
}

func (f *SessionRotationFence) Rotate(sessionID, reason string) (Session, error) {
	return Session{}, errNotImplemented
}

func (f *SessionRotationFence) Authorize(sessionID, op string) (Decision, error) {
	return Decision{}, errNotImplemented
}

func (f *SessionRotationFence) DrainState(sessionID string) (Drain, error) {
	return Drain{}, errNotImplemented
}

func (f *SessionRotationFence) CompleteDrain(sessionID string) error {
	return errNotImplemented
}

func (f *SessionRotationFence) RevokeUser(userID string) int {
	return 0
}

func (f *SessionRotationFence) Lookup(sessionID string) (Session, bool) {
	return Session{}, false
}

func (f *SessionRotationFence) ActiveCount(userID string) int {
	return 0
}

func (f *SessionRotationFence) ExpireDrains() int {
	return 0
}

func (f *SessionRotationFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (f *SessionRotationFence) Restore(data []byte) error {
	return errNotImplemented
}
