package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Directions reported by Decision.
const (
	DirectionUp   = "up"
	DirectionDown = "down"
	DirectionNone = "none"
)

// Window kinds accepted by SetWindow and policy kinds accepted by AddPolicy.
const (
	KindScaleUp   = "scale_up"
	KindScaleDown = "scale_down"
)

// Policy selection rules.
const (
	SelectMax = "max"
	SelectMin = "min"
)

// Reasons reported by Decision.
const (
	ReasonScaled     = "scaled"
	ReasonTolerance  = "within_tolerance"
	ReasonFrozen     = "frozen"
	ReasonClampedMax = "clamped_to_max"
	ReasonClampedMin = "clamped_to_min"
)

var (
	ErrInvalidBounds    = errors.New("invalid replica bounds")
	ErrInvalidTolerance = errors.New("invalid tolerance")
	ErrInvalidWindow    = errors.New("invalid stabilization window")
	ErrInvalidPolicy    = errors.New("invalid scaling policy")
	ErrPolicyLimit      = errors.New("scaling policy limit reached")
	ErrInvalidSample    = errors.New("invalid metric sample")
	ErrSampleLimit      = errors.New("metric sample limit reached")
	ErrInvalidReplicas  = errors.New("invalid replica count")
	ErrFrozen           = errors.New("autoscaler is frozen")
	ErrBlankReason      = errors.New("freeze reason is required")
	ErrBadSnapshot      = errors.New("invalid autoscaler snapshot")
)

// Limits caps the engine bookkeeping.
type Limits struct {
	MaxSamplesPerMetric int
	MaxPolicies         int
	MaxWindow           time.Duration
	MaxReplicas         int
}

// Sample is one observed metric reading.
type Sample struct {
	Metric  string
	Current float64
	Target  float64
	At      time.Time
}

// Policy caps how many replicas may change in one direction over a period.
type Policy struct {
	Kind         string
	SelectPolicy string
	Value        int
	Period       time.Duration
}

// Decision explains the desired replica count.
type Decision struct {
	Desired   int
	Current   int
	Metric    string
	Ratio     float64
	Direction string
	Change    int
	Policies  int
	Frozen    bool
	Reason    string
}

type HpaDecisionEngine struct {
	limits Limits
}

func NewHpaDecisionEngine(limits Limits) *HpaDecisionEngine {
	return &HpaDecisionEngine{limits: limits}
}

func (e *HpaDecisionEngine) SetBounds(min, max int) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) SetReplicas(n int) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) SetTolerance(pct float64) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) SetWindow(kind string, d time.Duration) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) AddPolicy(kind, selectPolicy string, value int, period time.Duration) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) Observe(metric string, current, target float64, at time.Time) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) Samples(metric string) []Sample {
	return nil
}

func (e *HpaDecisionEngine) Desired(now time.Time) (int, error) {
	return 0, errNotImplemented
}

func (e *HpaDecisionEngine) Freeze(reason string) error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) Unfreeze() error {
	return errNotImplemented
}

func (e *HpaDecisionEngine) Explain() (Decision, error) {
	return Decision{}, errNotImplemented
}

func (e *HpaDecisionEngine) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (e *HpaDecisionEngine) Restore(data []byte) error {
	return errNotImplemented
}
