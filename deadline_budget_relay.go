package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	SpanActive    = "active"
	SpanFinished  = "finished"
	SpanCancelled = "cancelled"
	SpanExpired   = "expired"
)

var (
	ErrBadContext     = errors.New("request identity is required")
	ErrBadBudget      = errors.New("budget must be positive and within the cap")
	ErrBadDuration    = errors.New("duration must be positive")
	ErrReserveExceeds = errors.New("reserve exceeds the remaining budget")
	ErrSpanNotFound   = errors.New("span not found")
	ErrSpanFinished   = errors.New("span is already finished")
	ErrLimitExceeded  = errors.New("span tree exceeds the configured limits")
	ErrReasonTooLong  = errors.New("cancel reason is too long")
	ErrBadSnapshot    = errors.New("invalid relay snapshot")
)

// Context is the inbound request identity and optional upstream deadline.
type Context struct {
	Tenant   string    `json:"tenant"`
	Request  string    `json:"request"`
	Deadline time.Time `json:"deadline"`
}

// Span is one node of a request tree with a hard deadline.
type Span struct {
	ID           string        `json:"id"`
	Parent       string        `json:"parent"`
	Request      string        `json:"request"`
	Depth        int           `json:"depth"`
	State        string        `json:"state"`
	Outcome      string        `json:"outcome"`
	CancelReason string        `json:"cancel_reason"`
	Deadline     time.Time     `json:"deadline"`
	Budget       time.Duration `json:"budget"`
	Reserved     time.Duration `json:"reserved"`
}

// Stats counts relay activity since the last reset.
type Stats struct {
	Started   int           `json:"started"`
	Active    int           `json:"active"`
	Finished  int           `json:"finished"`
	Cancelled int           `json:"cancelled"`
	Spans     int           `json:"spans"`
	MaxDepth  int           `json:"max_depth"`
	Reserved  time.Duration `json:"reserved"`
}

// RelayConfig caps tree width, span count and cancel reason size.
type RelayConfig struct {
	MaxSpans     int           `json:"max_spans"`
	MaxChildren  int           `json:"max_children"`
	MaxReasonLen int           `json:"max_reason_len"`
	MaxBudget    time.Duration `json:"max_budget"`
}

// DeadlineBudgetRelay propagates deadlines and per hop reserves.
type DeadlineBudgetRelay struct {
	mu    sync.Mutex
	cfg   RelayConfig
	clock func() time.Time
	spans map[string]Span
	order []string
	last  time.Time
	stats Stats
}

func NewDeadlineBudgetRelay(cfg RelayConfig) *DeadlineBudgetRelay {
	return &DeadlineBudgetRelay{cfg: cfg}
}

func (r *DeadlineBudgetRelay) SetClock(now func() time.Time) error {
	return errNotImplemented
}

func (r *DeadlineBudgetRelay) Start(parent Context, budget time.Duration) (Span, error) {
	return Span{}, errNotImplemented
}

func (r *DeadlineBudgetRelay) Child(parent Span, reserve time.Duration) (Span, error) {
	return Span{}, errNotImplemented
}

func (r *DeadlineBudgetRelay) Remaining(s Span, at time.Time) (time.Duration, error) {
	return 0, errNotImplemented
}

func (r *DeadlineBudgetRelay) Reserve(s Span, d time.Duration) error {
	return errNotImplemented
}

func (r *DeadlineBudgetRelay) Cancel(s Span, reason string) error {
	return errNotImplemented
}

func (r *DeadlineBudgetRelay) Finish(s Span, outcome string) error {
	return errNotImplemented
}

func (r *DeadlineBudgetRelay) Expired(s Span, at time.Time) bool {
	return false
}

func (r *DeadlineBudgetRelay) Span(id string) (Span, bool) {
	return Span{}, false
}

func (r *DeadlineBudgetRelay) Children(s Span) []Span {
	return nil
}

func (r *DeadlineBudgetRelay) Stats() Stats {
	return Stats{}
}

func (r *DeadlineBudgetRelay) ResetStats() error {
	return errNotImplemented
}

func (r *DeadlineBudgetRelay) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *DeadlineBudgetRelay) Restore(data []byte) error {
	return errNotImplemented
}
