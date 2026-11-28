package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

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

type samplePoint struct {
	Used int64 `json:"used"`
	Cap  int64 `json:"cap"`
	At   int64 `json:"at"`
}

type poolState struct {
	name    string
	samples []samplePoint // kept sorted by At
}

// CapacityHeadroomPlanner extrapolates utilisation and recommends expansions.
type CapacityHeadroomPlanner struct {
	mu         sync.RWMutex
	limits     Limits
	policy     Policy
	hasPolicy  bool
	now        int64
	pools      map[string]*poolState
	plans      map[string]*Plan
	planByPool map[string]string
	planSeq    int
}

func NewCapacityHeadroomPlanner(limits Limits) *CapacityHeadroomPlanner {
	return &CapacityHeadroomPlanner{
		limits:     limits,
		pools:      make(map[string]*poolState),
		plans:      make(map[string]*Plan),
		planByPool: make(map[string]string),
	}
}

func (p *CapacityHeadroomPlanner) Observe(pool string, used, cap int64, at int64) error {
	name := strings.TrimSpace(pool)
	if name == "" {
		return ErrBlankPool
	}
	if cap <= 0 {
		return ErrInvalidCapacity
	}
	if used < 0 {
		return ErrInvalidUsage
	}
	if at < 0 {
		return ErrInvalidSample
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st, ok := p.pools[name]
	if !ok {
		if p.limits.MaxPools > 0 && len(p.pools) >= p.limits.MaxPools {
			return ErrPoolLimit
		}
		st = &poolState{name: name}
		p.pools[name] = st
	}
	for i := range st.samples {
		if st.samples[i].At == at {
			st.samples[i].Used = used
			st.samples[i].Cap = cap
			return nil
		}
	}
	idx := sort.Search(len(st.samples), func(i int) bool { return st.samples[i].At > at })
	st.samples = append(st.samples, samplePoint{})
	copy(st.samples[idx+1:], st.samples[idx:])
	st.samples[idx] = samplePoint{Used: used, Cap: cap, At: at}
	if p.limits.MaxSamples > 0 {
		for len(st.samples) > p.limits.MaxSamples {
			st.samples = st.samples[1:]
		}
	}
	return nil
}

// trendLocked fits the windowed slope; caller must hold the lock.
func (p *CapacityHeadroomPlanner) trendLocked(name string, at int64) (Trend, error) {
	st, ok := p.pools[name]
	if !ok {
		return Trend{}, ErrPoolNotFound
	}
	t := Trend{Pool: name}
	lo := at - p.policy.LookbackSeconds
	var pts []samplePoint
	for _, s := range st.samples {
		if s.At > at {
			continue
		}
		if p.hasPolicy && s.At < lo {
			continue
		}
		pts = append(pts, s)
	}
	t.Samples = len(pts)
	minSamples := 1
	if p.hasPolicy {
		minSamples = p.policy.MinSamples
	}
	if len(pts) < minSamples {
		t.Insufficient = true
		return t, nil
	}
	var sumX, sumY float64
	for _, s := range pts {
		sumX += float64(s.At)
		sumY += float64(s.Used)
	}
	n := float64(len(pts))
	meanX, meanY := sumX/n, sumY/n
	var num, den float64
	for _, s := range pts {
		dx := float64(s.At) - meanX
		num += dx * (float64(s.Used) - meanY)
		den += dx * dx
	}
	slope := 0.0
	if den > 0 {
		slope = num / den
	}
	if slope < 0 {
		slope = 0
	}
	if p.hasPolicy && p.policy.MaxSlope > 0 && slope > p.policy.MaxSlope {
		slope = p.policy.MaxSlope
	}
	t.Slope = slope
	return t, nil
}

func (p *CapacityHeadroomPlanner) Trend(pool string, at int64) (Trend, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.trendLocked(pool, at)
}

// headroomLocked computes the required margin; caller must hold the lock.
func (p *CapacityHeadroomPlanner) headroomLocked(name string, at int64) (Headroom, error) {
	st, ok := p.pools[name]
	if !ok {
		return Headroom{}, ErrPoolNotFound
	}
	latest := st.samples[len(st.samples)-1]
	tr, err := p.trendLocked(name, at)
	if err != nil {
		return Headroom{}, err
	}
	h := Headroom{Pool: name, Used: latest.Used, Cap: latest.Cap}
	if p.hasPolicy {
		if n := int64(p.policy.NPlusOne); n > 1 {
			h.NPlusOne = (latest.Used + n - 2) / (n - 1)
		}
		h.LeadTime = int64(math.Round(tr.Slope * float64(p.policy.LeadSeconds)))
	}
	h.Margin = h.NPlusOne
	if h.LeadTime > h.Margin {
		h.Margin = h.LeadTime
	}
	if h.Margin < 0 {
		h.Margin = 0
	}
	return h, nil
}

func (p *CapacityHeadroomPlanner) Headroom(pool string, at int64) (Headroom, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.headroomLocked(pool, at)
}

func (p *CapacityHeadroomPlanner) Recommend(pool string, at int64) (Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.pools[pool]; !ok {
		return Plan{}, ErrPoolNotFound
	}
	if id, ok := p.planByPool[pool]; ok {
		if pl := p.plans[id]; pl != nil && at < pl.ExpiresAt {
			return *pl, nil
		}
		delete(p.plans, id)
		delete(p.planByPool, pool)
	}
	for id, pl := range p.plans {
		if at >= pl.ExpiresAt {
			delete(p.plans, id)
			delete(p.planByPool, pl.Pool)
		}
	}
	if p.limits.MaxPlans > 0 && len(p.plans) >= p.limits.MaxPlans {
		return Plan{}, ErrPlanLimit
	}
	h, err := p.headroomLocked(pool, at)
	if err != nil {
		return Plan{}, err
	}
	add := h.Used + h.Margin - h.Cap
	if add < 1 {
		add = 1
	}
	p.planSeq++
	plan := &Plan{
		ID:        fmt.Sprintf("plan-%s-%d", pool, p.planSeq),
		Pool:      pool,
		Add:       add,
		ExpiresAt: at + p.policy.PlanTTLSeconds,
	}
	p.plans[plan.ID] = plan
	p.planByPool[pool] = plan.ID
	return *plan, nil
}

func (p *CapacityHeadroomPlanner) SetPolicy(policy Policy) error {
	if policy.LookbackSeconds <= 0 ||
		policy.PlanTTLSeconds <= 0 ||
		policy.MinSamples < 1 ||
		policy.NPlusOne < 2 ||
		policy.LeadSeconds < 0 ||
		policy.MaxSlope <= 0 {
		return ErrInvalidPolicy
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.policy = policy
	p.hasPolicy = true
	return nil
}

func (p *CapacityHeadroomPlanner) Project(pool string, at int64) (int64, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	st, ok := p.pools[pool]
	if !ok {
		return 0, ErrPoolNotFound
	}
	latest := st.samples[len(st.samples)-1]
	tr, err := p.trendLocked(pool, at)
	if err != nil {
		return 0, err
	}
	proj := float64(latest.Used) + tr.Slope*float64(at-latest.At)
	if proj < 0 {
		proj = 0
	}
	return int64(math.Round(proj)), nil
}

func (p *CapacityHeadroomPlanner) Ack(pool, planID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pl, ok := p.plans[planID]
	if !ok || pl.Pool != pool {
		return ErrPlanNotFound
	}
	if pl.Acked {
		return nil
	}
	if p.now > pl.ExpiresAt {
		return ErrPlanExpired
	}
	pl.Acked = true
	return nil
}

func (p *CapacityHeadroomPlanner) Stats() Stats {
	p.mu.RLock()
	defer p.mu.RUnlock()
	s := Stats{Pools: len(p.pools), Plans: len(p.plans)}
	for _, st := range p.pools {
		s.Samples += len(st.samples)
		if tr, err := p.trendLocked(st.name, p.now); err == nil && tr.Insufficient {
			s.Insufficient++
		}
	}
	return s
}

func (p *CapacityHeadroomPlanner) SetNow(at int64) error {
	if at < 0 {
		return ErrInvalidSample
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = at
	return nil
}

func (p *CapacityHeadroomPlanner) Pools() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	names := make([]string, 0, len(p.pools))
	for name := range p.pools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type poolSnapshot struct {
	Name    string        `json:"name"`
	Samples []samplePoint `json:"samples"`
}

type plannerSnapshot struct {
	Policy    Policy         `json:"policy"`
	HasPolicy bool           `json:"has_policy"`
	Now       int64          `json:"now"`
	PlanSeq   int            `json:"plan_seq"`
	Pools     []poolSnapshot `json:"pools"`
	Plans     []Plan         `json:"plans"`
}

func (p *CapacityHeadroomPlanner) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snap := plannerSnapshot{
		Policy:    p.policy,
		HasPolicy: p.hasPolicy,
		Now:       p.now,
		PlanSeq:   p.planSeq,
		Pools:     make([]poolSnapshot, 0, len(p.pools)),
		Plans:     make([]Plan, 0, len(p.plans)),
	}
	names := make([]string, 0, len(p.pools))
	for name := range p.pools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		st := p.pools[name]
		samples := make([]samplePoint, len(st.samples))
		copy(samples, st.samples)
		snap.Pools = append(snap.Pools, poolSnapshot{Name: name, Samples: samples})
	}
	ids := make([]string, 0, len(p.plans))
	for id := range p.plans {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		snap.Plans = append(snap.Plans, *p.plans[id])
	}
	return json.Marshal(snap)
}

func (p *CapacityHeadroomPlanner) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap plannerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	pools := make(map[string]*poolState, len(snap.Pools))
	for _, ps := range snap.Pools {
		name := strings.TrimSpace(ps.Name)
		if name == "" {
			return ErrBadSnapshot
		}
		if _, dup := pools[name]; dup {
			return ErrBadSnapshot
		}
		st := &poolState{name: name}
		seen := make(map[int64]bool, len(ps.Samples))
		for _, s := range ps.Samples {
			if s.Cap <= 0 || s.Used < 0 || s.At < 0 || seen[s.At] {
				return ErrBadSnapshot
			}
			seen[s.At] = true
			st.samples = append(st.samples, s)
		}
		sort.Slice(st.samples, func(i, j int) bool { return st.samples[i].At < st.samples[j].At })
		pools[name] = st
	}
	plans := make(map[string]*Plan, len(snap.Plans))
	planByPool := make(map[string]string, len(snap.Plans))
	for _, pl := range snap.Plans {
		if pl.ID == "" || pl.ExpiresAt < 0 {
			return ErrBadSnapshot
		}
		if _, ok := pools[pl.Pool]; !ok {
			return ErrBadSnapshot
		}
		if _, dup := plans[pl.ID]; dup {
			return ErrBadSnapshot
		}
		cp := pl
		plans[pl.ID] = &cp
		planByPool[pl.Pool] = pl.ID
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.policy = snap.Policy
	p.hasPolicy = snap.HasPolicy
	p.now = snap.Now
	p.planSeq = snap.PlanSeq
	p.pools = pools
	p.plans = plans
	p.planByPool = planByPool
	return nil
}
