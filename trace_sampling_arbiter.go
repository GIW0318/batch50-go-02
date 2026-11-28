package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrServiceRequired  = errors.New("service name is required")
	ErrServiceExists    = errors.New("service already registered")
	ErrServiceLimit     = errors.New("service limit reached")
	ErrServiceUnknown   = errors.New("service not found")
	ErrInvalidRate      = errors.New("sampling rate out of range")
	ErrTraceRequired    = errors.New("trace id is required")
	ErrRateStepTooLarge = errors.New("rate change exceeds step limit")
	ErrCooldown         = errors.New("rate adjustment is cooling down")
	ErrBadSnapshot      = errors.New("invalid arbiter snapshot")
)

// SamplingConfig carries service, budget and rate-change limits.
type SamplingConfig struct {
	MaxServices     int
	MaxDecisions    int
	DefaultRate     float64
	RateStep        float64
	Cooldown        time.Duration
	ServiceBudget   int
	PriorityReserve int
}

// Decision is one sampling verdict for a trace.
type Decision struct {
	TraceID   string
	Service   string
	Sampled   bool
	Priority  bool
	Bucket    int
	Threshold int
	Cached    bool
}

// ServiceState is the visible projection of one registered service.
type ServiceState struct {
	Name      string
	Rate      float64
	Budget    int
	Used      int
	WindowSec int64
}

// TraceSamplingArbiter keeps per-service sampling rates, a global consistent
// threshold, per-second budgets and a bounded decision cache.
type TraceSamplingArbiter struct {
	cfg SamplingConfig
	mu  sync.Mutex
}

func NewTraceSamplingArbiter(cfg SamplingConfig) *TraceSamplingArbiter {
	return &TraceSamplingArbiter{cfg: cfg}
}

func (a *TraceSamplingArbiter) RegisterService(name string, rate float64) error {
	return errNotImplemented
}

func (a *TraceSamplingArbiter) Decide(traceID, service string, priority bool, now time.Time) (Decision, error) {
	return Decision{}, errNotImplemented
}

func (a *TraceSamplingArbiter) DecisionFor(traceID string) (Decision, bool) {
	return Decision{}, false
}

func (a *TraceSamplingArbiter) AdjustRate(service string, newRate float64, now time.Time) (float64, error) {
	return 0, errNotImplemented
}

func (a *TraceSamplingArbiter) Budget(service string, now time.Time) (used, limit int, err error) {
	return 0, 0, errNotImplemented
}

func (a *TraceSamplingArbiter) Services() []string {
	return nil
}

func (a *TraceSamplingArbiter) GlobalThreshold() int {
	return 0
}

func (a *TraceSamplingArbiter) Decisions() int {
	return 0
}

func (a *TraceSamplingArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *TraceSamplingArbiter) Restore(data []byte) error {
	return errNotImplemented
}
