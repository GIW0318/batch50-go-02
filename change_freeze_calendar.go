package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankWindowID     = errors.New("window id is required")
	ErrInvalidWindow     = errors.New("window interval is invalid")
	ErrWindowExists      = errors.New("window already exists")
	ErrWindowNotFound    = errors.New("window not found")
	ErrWindowLimit       = errors.New("window limit reached")
	ErrBlankRequestID    = errors.New("request id is required")
	ErrInvalidTime       = errors.New("timestamp is invalid")
	ErrInvalidScope      = errors.New("scope is invalid")
	ErrScopeLimit        = errors.New("scope entry limit reached")
	ErrInvalidUntil      = errors.New("exception expiry is invalid")
	ErrExceptionNotFound = errors.New("exception not found")
	ErrExceptionLimit    = errors.New("exception limit reached")
	ErrBadSnapshot       = errors.New("invalid freeze snapshot")
)

// Limits bounds the calendar tables.
type Limits struct {
	MaxWindows    int `json:"max_windows"`
	MaxExceptions int `json:"max_exceptions"`
	MaxScopeKinds int `json:"max_scope_kinds"`
}

// Scope narrows a freeze window to an environment, a service and change kinds.
type Scope struct {
	Env     string   `json:"env"`
	Service string   `json:"service"`
	Kinds   []string `json:"kinds"`
}

// Window is one freeze window over a half-open interval.
type Window struct {
	ID     string `json:"id"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Reason string `json:"reason"`
	Scope  Scope  `json:"scope"`
}

// Request is one change request that wants to be released.
type Request struct {
	ID      string `json:"id"`
	Env     string `json:"env"`
	Service string `json:"service"`
	Kind    string `json:"kind"`
}

// Verdict is the release decision of one request at one point in time.
type Verdict struct {
	Allowed     bool   `json:"allowed"`
	WindowID    string `json:"window_id"`
	ExceptionID string `json:"exception_id"`
	Reason      string `json:"reason"`
}

// Exception is a time bounded exemption bound to one request.
type Exception struct {
	ID      string  `json:"id"`
	Request Request `json:"request"`
	Until   int64   `json:"until"`
	Revoked bool    `json:"revoked"`
}

// Stats summarises the calendar.
type Stats struct {
	Windows    int `json:"windows"`
	Exceptions int `json:"exceptions"`
	Revoked    int `json:"revoked"`
}

// ChangeFreezeCalendar decides whether change requests may proceed.
type ChangeFreezeCalendar struct {
	limits Limits
}

func NewChangeFreezeCalendar(limits Limits) *ChangeFreezeCalendar {
	return &ChangeFreezeCalendar{limits: limits}
}

func (c *ChangeFreezeCalendar) AddWindow(w Window) error {
	return errNotImplemented
}

func (c *ChangeFreezeCalendar) RemoveWindow(id string) error {
	return errNotImplemented
}

func (c *ChangeFreezeCalendar) Check(req Request, at int64) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (c *ChangeFreezeCalendar) Grant(req Request, until int64) (Exception, error) {
	return Exception{}, errNotImplemented
}

func (c *ChangeFreezeCalendar) Revoke(id string) error {
	return errNotImplemented
}

func (c *ChangeFreezeCalendar) Windows(from, to int64) ([]Window, error) {
	return nil, errNotImplemented
}

func (c *ChangeFreezeCalendar) SetScope(scope Scope) error {
	return errNotImplemented
}

func (c *ChangeFreezeCalendar) Stats() Stats {
	return Stats{}
}

func (c *ChangeFreezeCalendar) Exceptions() []Exception {
	return nil
}

func (c *ChangeFreezeCalendar) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *ChangeFreezeCalendar) Restore(data []byte) error {
	return errNotImplemented
}
