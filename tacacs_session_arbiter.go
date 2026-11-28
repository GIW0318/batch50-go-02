package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidInput     = errors.New("invalid input")
	ErrBlankIdentity    = errors.New("device and user are required")
	ErrUnknownDevice    = errors.New("device has no shared secret")
	ErrUnknownUser      = errors.New("user has no credential")
	ErrSessionLimit     = errors.New("session limit reached")
	ErrSessionNotFound  = errors.New("session not found")
	ErrSessionClosed    = errors.New("session is closed")
	ErrNoSession        = errors.New("no session is bound to this connection")
	ErrOutOfSync        = errors.New("sequence out of sync")
	ErrBodyCorrupt      = errors.New("body failed authentication")
	ErrNotAuthenticated = errors.New("session is not authenticated")
	ErrNotAuthorized    = errors.New("session is not authorized")
	ErrSessionMismatch  = errors.New("packet does not belong to this session")
	ErrPhaseMismatch    = errors.New("packet does not match the session phase")
	ErrCommandLimit     = errors.New("device command limit reached")
	ErrAccountingFull   = errors.New("accounting buffer is full")
	ErrBadSnapshot      = errors.New("invalid session snapshot")
)

const (
	PhaseAuthenticating = "authenticating"
	PhaseAuthorizing    = "authorizing"
	PhaseAccounting     = "accounting"
	PhaseClosed         = "closed"
)

const (
	StatusPass = "pass"
	StatusFail = "fail"
)

const (
	ReasonGranted     = "granted"
	ReasonDefaultDeny = "default_deny"
)

// ArbiterConfig carries the per-user and per-device caps.
type ArbiterConfig struct {
	MaxSessionsPerUser   int
	MaxCommandsPerDevice int
	MaxAccountingRecords int
}

// Session is the handle returned when a connection is opened.
type Session struct {
	ID      string
	Device  string
	User    string
	Phase   string
	NextSeq uint8
}

// Reply is the answer to an authentication packet.
type Reply struct {
	Seq           uint8
	Status        string
	Message       string
	Authenticated bool
}

// Command is one authorization request together with its sealed proof.
type Command struct {
	Name  string
	Args  []string
	Proof []byte
}

// Decision is the answer to an authorization packet.
type Decision struct {
	Seq     uint8
	Allowed bool
	Reason  string
}

// Record is one accounting entry.
type Record struct {
	Task  string
	Bytes int
}

// State is the read model of one session.
type State struct {
	ID         string
	Device     string
	User       string
	Phase      string
	NextSeq    uint8
	Closed     bool
	Reason     string
	AuthOK     bool
	Authorized bool
	Commands   int
	Accounting int
}

// TacacsSessionArbiter keeps the AAA session ledger of one connection.
type TacacsSessionArbiter struct {
	cfg ArbiterConfig
	mu  sync.Mutex
}

func NewTacacsSessionArbiter(cfg ArbiterConfig) *TacacsSessionArbiter {
	return &TacacsSessionArbiter{cfg: cfg}
}

func (a *TacacsSessionArbiter) SetDeviceSecret(device, secret string) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) SetCredential(user, password string) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) Seal(device string, seq uint8, payload string) ([]byte, error) {
	return nil, errNotImplemented
}

func (a *TacacsSessionArbiter) OpenSession(device, user string) (Session, error) {
	return Session{}, errNotImplemented
}

func (a *TacacsSessionArbiter) BindSession(id string) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) Authenticate(seq uint8, body []byte) (Reply, error) {
	return Reply{}, errNotImplemented
}

func (a *TacacsSessionArbiter) Authorize(seq uint8, cmd Command) (Decision, error) {
	return Decision{}, errNotImplemented
}

func (a *TacacsSessionArbiter) Account(seq uint8, rec Record) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) CloseSession(reason string) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) SessionState(id string) State {
	return State{}
}

func (a *TacacsSessionArbiter) GrantCommand(device, command string, allowed bool) error {
	return errNotImplemented
}

func (a *TacacsSessionArbiter) AccountingCount(id string) int {
	return 0
}

func (a *TacacsSessionArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *TacacsSessionArbiter) Restore(data []byte) error {
	return errNotImplemented
}
