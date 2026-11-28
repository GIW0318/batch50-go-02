package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankPool       = errors.New("pool name is required")
	ErrInvalidCapacity = errors.New("capacity must be positive")
	ErrInvalidUsage    = errors.New("used must not be negative")
	ErrInvalidSample   = errors.New("sample timestamp is invalid")
	ErrPoolNotFound    = errors.New("pool not found")
	ErrPoolLimit       = errors.New("pool limit reached")
	ErrInvalidPolicy   = errors.New("capacity policy is invalid")
	ErrPlanNotFound    = errors.New("plan not found")
	ErrPlanExpired     = errors.New("plan has expired")
	ErrPlanLimit       = errors.New("plan limit reached")
	ErrBadSnapshot     = errors.New("invalid capacity snapshot")
)

// Limits bounds the planner tables.
type Limits struct {
	MaxPools   int `json:"max_pools"`
	MaxSamples int `json:"max_samples"`
	MaxPlans   int `json:"max_plans"`
}

// Policy configures extrapolation and headroom rules.
type Policy struct {
	LookbackSeconds int64   `json:"lookback_seconds"`
	MinSamples      int     `json:"min_samples"`
	NPlusOne        int     `json:"n_plus_one"`
	LeadSeconds     int64   `json:"lead_seconds"`
	MaxSlope        float64 `json:"max_slope"`
	PlanTTLSeconds  int64   `json:"plan_ttl_seconds"`
}

// Trend is the fitted growth of one pool.
type Trend struct {
	Pool         string  `json:"pool"`
	Slope        float64 `json:"slope"`
	Samples      int     `json:"samples"`
	Insufficient bool    `json:"insufficient"`
}

// Headroom is the free space a pool must keep.
type Headroom struct {
	Pool     string `json:"pool"`
	Used     int64  `json:"used"`
	Cap      int64  `json:"cap"`
	Margin   int64  `json:"margin"`
	NPlusOne int64  `json:"n_plus_one"`
	LeadTime int64  `json:"lead_time"`
}

// Plan is one capacity expansion recommendation.
type Plan struct {
	ID        string `json:"id"`
	Pool      string `json:"pool"`
	Add       int64  `json:"add"`
	ExpiresAt int64  `json:"expires_at"`
	Acked     bool   `json:"acked"`
}

// Stats summarises the planner.
type Stats struct {
	Pools        int `json:"pools"`
	Samples      int `json:"samples"`
	Plans        int `json:"plans"`
	Insufficient int `json:"insufficient_pools"`
}

// CapacityHeadroomPlanner extrapolates utilisation and recommends expansions.
type CapacityHeadroomPlanner struct {
	limits Limits
}

func NewCapacityHeadroomPlanner(limits Limits) *CapacityHeadroomPlanner {
	return &CapacityHeadroomPlanner{limits: limits}
}

func (p *CapacityHeadroomPlanner) Observe(pool string, used, cap int64, at int64) error {
	return errNotImplemented
}

func (p *CapacityHeadroomPlanner) Trend(pool string, at int64) (Trend, error) {
	return Trend{}, errNotImplemented
}

func (p *CapacityHeadroomPlanner) Headroom(pool string, at int64) (Headroom, error) {
	return Headroom{}, errNotImplemented
}

func (p *CapacityHeadroomPlanner) Recommend(pool string, at int64) (Plan, error) {
	return Plan{}, errNotImplemented
}

func (p *CapacityHeadroomPlanner) SetPolicy(policy Policy) error {
	return errNotImplemented
}

func (p *CapacityHeadroomPlanner) Project(pool string, at int64) (int64, error) {
	return 0, errNotImplemented
}

func (p *CapacityHeadroomPlanner) Ack(pool, planID string) error {
	return errNotImplemented
}

func (p *CapacityHeadroomPlanner) Stats() Stats {
	return Stats{}
}

func (p *CapacityHeadroomPlanner) SetNow(at int64) error {
	return errNotImplemented
}

func (p *CapacityHeadroomPlanner) Pools() []string {
	return nil
}

func (p *CapacityHeadroomPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *CapacityHeadroomPlanner) Restore(data []byte) error {
	return errNotImplemented
}
