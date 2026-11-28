package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyEvent       = errors.New("event id is required")
	ErrEmptyUser        = errors.New("user id is required")
	ErrInvalidTimestamp = errors.New("event timestamp must not be negative")
	ErrDuplicateEvent   = errors.New("event already ingested")
	ErrInvalidLimits    = errors.New("session limits must be positive")
	ErrNoActiveSession  = errors.New("no active session")
	ErrBadSnapshot      = errors.New("invalid sessionizer snapshot")
)

type Event struct {
	ID      string `json:"id"`
	UserID  string `json:"user_id"`
	At      int64  `json:"at"`
	Payload string `json:"payload"`
}

type Session struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Count  int    `json:"count"`
}

type SessionLimits struct {
	IdleGapMs        int64 `json:"idle_gap_ms"`
	MaxDurationMs    int64 `json:"max_duration_ms"`
	MaxActiveUsers   int   `json:"max_active_users"`
	MaxClosedPerUser int   `json:"max_closed_per_user"`
}

type ClickstreamSessionizer struct {
	limits SessionLimits
}

func NewClickstreamSessionizer(limits SessionLimits) *ClickstreamSessionizer {
	return &ClickstreamSessionizer{limits: limits}
}

func (s *ClickstreamSessionizer) Ingest(ev Event) (Session, error) {
	return Session{}, errNotImplemented
}

func (s *ClickstreamSessionizer) IngestBatch(events []Event) (int, error) {
	return 0, errNotImplemented
}

func (s *ClickstreamSessionizer) SessionFor(userID string, at int64) (Session, bool) {
	return Session{}, false
}

func (s *ClickstreamSessionizer) Active(userID string) (Session, bool) { return Session{}, false }

func (s *ClickstreamSessionizer) Closed(userID string) []Session { return nil }

func (s *ClickstreamSessionizer) Sessions(userID string) []Session { return nil }

func (s *ClickstreamSessionizer) Flush(userID string) (Session, error) {
	return Session{}, errNotImplemented
}

func (s *ClickstreamSessionizer) SetNow(now int64) {}

func (s *ClickstreamSessionizer) SweepIdle() int { return 0 }

func (s *ClickstreamSessionizer) Evictions() int { return 0 }

func (s *ClickstreamSessionizer) Duplicate() int { return 0 }

func (s *ClickstreamSessionizer) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (s *ClickstreamSessionizer) Restore(data []byte) error { return errNotImplemented }
