package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"sort"
	"strings"
	"sync"
)

// RoundingStableRemainder splits the pool remainder one cent at a time.
const RoundingStableRemainder = "stable_remainder"

var (
	ErrBlankPool       = errors.New("pool name is required")
	ErrInvalidAmount   = errors.New("amount must be positive")
	ErrPoolExists      = errors.New("pool already defined")
	ErrPoolLimit       = errors.New("pool limit reached")
	ErrPoolNotFound    = errors.New("pool not found")
	ErrBlankTenant     = errors.New("tenant is required")
	ErrInvalidWeight   = errors.New("weight must not be negative")
	ErrWeightCap       = errors.New("weight exceeds per-tenant cap")
	ErrWeightLimit     = errors.New("weight entry limit reached")
	ErrTenantLimit     = errors.New("tenant limit reached")
	ErrNoWeights       = errors.New("pool has no weights")
	ErrChargeLimit     = errors.New("charge entry limit reached")
	ErrTenantNotFound  = errors.New("tenant not found")
	ErrBlankTag        = errors.New("tag is required")
	ErrInvalidRounding = errors.New("rounding mode is unknown")
	ErrBadSnapshot     = errors.New("invalid allocator snapshot")
)

// Limits bounds the allocator tables.
type Limits struct {
	MaxPools   int   `json:"max_pools"`
	MaxTenants int   `json:"max_tenants"`
	MaxWeights int   `json:"max_weights"`
	MaxWeight  int64 `json:"max_weight"`
	MaxCharges int   `json:"max_charges"`
}

// Rounding selects how the integer remainder of a pool is distributed.
type Rounding struct {
	Mode string `json:"mode"`
}

// Charge is one tenant share of one shared pool.
type Charge struct {
	Pool   string `json:"pool"`
	Tenant string `json:"tenant"`
	Amount int64  `json:"amount"`
	Units  int64  `json:"units"`
}

// Bill is the showback statement of one tenant.
type Bill struct {
	Tenant string   `json:"tenant"`
	Shared int64    `json:"shared"`
	Direct int64    `json:"direct"`
	Total  int64    `json:"total"`
	Tags   []string `json:"tags"`
	Lines  []Charge `json:"lines"`
}

// Report is the reconciliation summary of the whole ledger.
type Report struct {
	Pools       int   `json:"pools"`
	Allocated   int64 `json:"allocated"`
	DirectTotal int64 `json:"direct_total"`
	Balanced    bool  `json:"balanced"`
}

type poolState struct {
	amount    int64
	weights   map[string]int64
	charges   []Charge
	allocated bool
	sealed    bool
}

// CostShowbackAllocator spreads shared cost over tenants by usage weight.
type CostShowbackAllocator struct {
	mu sync.RWMutex

	limits   Limits
	rounding Rounding
	pools    map[string]*poolState
	tenants  map[string]struct{}
	direct   map[string]int64
	tags     map[string][]string
}

func NewCostShowbackAllocator(limits Limits) *CostShowbackAllocator {
	return &CostShowbackAllocator{
		limits:  limits,
		pools:   make(map[string]*poolState),
		tenants: make(map[string]struct{}),
		direct:  make(map[string]int64),
		tags:    make(map[string][]string),
	}
}

func (a *CostShowbackAllocator) AddPool(pool string, amount int64) error {
	if strings.TrimSpace(pool) == "" {
		return ErrBlankPool
	}
	if amount <= 0 {
		return ErrInvalidAmount
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.pools[pool]; ok {
		return ErrPoolExists
	}
	if len(a.pools) >= a.limits.MaxPools {
		return ErrPoolLimit
	}
	a.pools[pool] = &poolState{
		amount:  amount,
		weights: make(map[string]int64),
	}
	return nil
}

func (a *CostShowbackAllocator) SetWeight(pool, tenant string, w int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.pools[pool]
	if !ok {
		return ErrPoolNotFound
	}
	if strings.TrimSpace(tenant) == "" {
		return ErrBlankTenant
	}
	if w < 0 {
		return ErrInvalidWeight
	}
	if w > a.limits.MaxWeight {
		return ErrWeightCap
	}

	_, tenantKnown := a.tenants[tenant]
	if _, weightKnown := p.weights[tenant]; !weightKnown {
		if len(p.weights) >= a.limits.MaxWeights {
			return ErrWeightLimit
		}
	}
	if !tenantKnown && len(a.tenants) >= a.limits.MaxTenants {
		return ErrTenantLimit
	}

	p.weights[tenant] = w
	a.tenants[tenant] = struct{}{}
	return nil
}

func (a *CostShowbackAllocator) Allocate(pool string) ([]Charge, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.pools[pool]
	if !ok {
		return nil, ErrPoolNotFound
	}
	if p.allocated && p.sealed {
		return cloneCharges(p.charges), nil
	}

	tenants := make([]string, 0, len(p.weights))
	for tenant, weight := range p.weights {
		if weight > 0 {
			tenants = append(tenants, tenant)
		}
	}
	if len(tenants) == 0 {
		return nil, ErrNoWeights
	}
	if len(tenants) > a.limits.MaxCharges {
		return nil, ErrChargeLimit
	}

	sort.Strings(tenants)
	charges := make([]Charge, 0, len(tenants))
	totalWeight := new(big.Int)
	for _, tenant := range tenants {
		totalWeight.Add(totalWeight, big.NewInt(p.weights[tenant]))
	}

	var distributed int64
	for _, tenant := range tenants {
		weight := p.weights[tenant]
		numerator := new(big.Int).Mul(big.NewInt(p.amount), big.NewInt(weight))
		share := new(big.Int).Quo(numerator, totalWeight).Int64()
		distributed += share
		charges = append(charges, Charge{
			Pool:   pool,
			Tenant: tenant,
			Amount: share,
			Units:  weight,
		})
	}

	remaining := p.amount - distributed
	for i := int64(0); i < remaining; i++ {
		charges[i%int64(len(charges))].Amount++
	}

	positive := make([]Charge, 0, len(charges))
	for _, charge := range charges {
		if charge.Amount > 0 {
			positive = append(positive, charge)
		}
	}

	p.charges = positive
	p.allocated = true
	p.sealed = true
	return cloneCharges(p.charges), nil
}

func (a *CostShowbackAllocator) Direct(tenant string, amount int64) error {
	if strings.TrimSpace(tenant) == "" {
		return ErrBlankTenant
	}
	if amount <= 0 {
		return ErrInvalidAmount
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.tenants[tenant]; !ok {
		if len(a.tenants) >= a.limits.MaxTenants {
			return ErrTenantLimit
		}
	}
	current := a.direct[tenant]
	if current > maxInt64-amount {
		return ErrInvalidAmount
	}
	a.direct[tenant] = current + amount
	a.tenants[tenant] = struct{}{}
	return nil
}

func (a *CostShowbackAllocator) Bill(tenant string) (Bill, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if _, ok := a.tenants[tenant]; !ok {
		return Bill{}, ErrTenantNotFound
	}

	bill := Bill{
		Tenant: tenant,
		Direct: a.direct[tenant],
		Tags:   append([]string(nil), a.tags[tenant]...),
	}
	for _, pool := range a.poolNamesLocked() {
		for _, charge := range a.pools[pool].charges {
			if charge.Tenant != tenant {
				continue
			}
			bill.Shared += charge.Amount
			bill.Lines = append(bill.Lines, charge)
		}
	}
	bill.Total = bill.Shared + bill.Direct
	return bill, nil
}

func (a *CostShowbackAllocator) SetRounding(r Rounding) error {
	if r.Mode != "" && r.Mode != RoundingStableRemainder {
		return ErrInvalidRounding
	}
	a.mu.Lock()
	a.rounding = r
	a.mu.Unlock()
	return nil
}

func (a *CostShowbackAllocator) Backfill(tenant, tag string) error {
	if strings.TrimSpace(tag) == "" {
		return ErrBlankTag
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.tenants[tenant]; !ok {
		return ErrTenantNotFound
	}
	for _, existing := range a.tags[tenant] {
		if existing == tag {
			return nil
		}
	}
	a.tags[tenant] = append(a.tags[tenant], tag)
	return nil
}

func (a *CostShowbackAllocator) Reconcile() (Report, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	report := Report{Pools: len(a.pools), Balanced: true}
	for _, pool := range a.poolNamesLocked() {
		p := a.pools[pool]
		if !p.allocated {
			report.Balanced = false
			continue
		}

		var sum int64
		for _, charge := range p.charges {
			if charge.Amount > maxInt64-sum {
				return Report{}, ErrInvalidAmount
			}
			sum += charge.Amount
		}
		if sum != p.amount {
			report.Balanced = false
		}
		if report.Allocated > maxInt64-sum {
			return Report{}, ErrInvalidAmount
		}
		report.Allocated += sum
	}

	for _, amount := range a.direct {
		if report.DirectTotal > maxInt64-amount {
			return Report{}, ErrInvalidAmount
		}
		report.DirectTotal += amount
	}
	return report, nil
}

func (a *CostShowbackAllocator) Close(pool string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.pools[pool]
	if !ok {
		return ErrPoolNotFound
	}
	p.sealed = false
	return nil
}

func (a *CostShowbackAllocator) Pools() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.poolNamesLocked()
}

const snapshotVersion = 1

type snapshotDoc struct {
	Version  int            `json:"version"`
	Pools    []snapshotPool `json:"pools"`
	Tenants  []string       `json:"tenants"`
	Direct   []snapshotCost `json:"direct"`
	Tags     []snapshotTags `json:"tags"`
	Rounding Rounding       `json:"rounding"`
}

type snapshotPool struct {
	Name      string           `json:"name"`
	Amount    int64            `json:"amount"`
	Weights   []snapshotWeight `json:"weights"`
	Charges   []Charge         `json:"charges"`
	Allocated bool             `json:"allocated"`
	Sealed    bool             `json:"sealed"`
}

type snapshotWeight struct {
	Tenant string `json:"tenant"`
	Weight int64  `json:"weight"`
}

type snapshotCost struct {
	Tenant string `json:"tenant"`
	Amount int64  `json:"amount"`
}

type snapshotTags struct {
	Tenant string   `json:"tenant"`
	Tags   []string `json:"tags"`
}

func (a *CostShowbackAllocator) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	doc := snapshotDoc{
		Version:  snapshotVersion,
		Pools:    make([]snapshotPool, 0, len(a.pools)),
		Tenants:  sortedTenants(a.tenants),
		Direct:   make([]snapshotCost, 0, len(a.direct)),
		Tags:     make([]snapshotTags, 0, len(a.tags)),
		Rounding: a.rounding,
	}

	for _, poolName := range a.poolNamesLocked() {
		p := a.pools[poolName]
		weights := make([]snapshotWeight, 0, len(p.weights))
		for _, tenant := range sortedWeightTenants(p.weights) {
			weights = append(weights, snapshotWeight{Tenant: tenant, Weight: p.weights[tenant]})
		}
		doc.Pools = append(doc.Pools, snapshotPool{
			Name:      poolName,
			Amount:    p.amount,
			Weights:   weights,
			Charges:   cloneCharges(p.charges),
			Allocated: p.allocated,
			Sealed:    p.sealed,
		})
	}

	directTenants := make([]string, 0, len(a.direct))
	for tenant := range a.direct {
		directTenants = append(directTenants, tenant)
	}
	sort.Strings(directTenants)
	for _, tenant := range directTenants {
		doc.Direct = append(doc.Direct, snapshotCost{Tenant: tenant, Amount: a.direct[tenant]})
	}

	tagTenants := make([]string, 0, len(a.tags))
	for tenant := range a.tags {
		tagTenants = append(tagTenants, tenant)
	}
	sort.Strings(tagTenants)
	for _, tenant := range tagTenants {
		doc.Tags = append(doc.Tags, snapshotTags{
			Tenant: tenant,
			Tags:   append([]string(nil), a.tags[tenant]...),
		})
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (a *CostShowbackAllocator) Restore(data []byte) error {
	if len(data) == 0 || len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var doc snapshotDoc
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}

	state, err := a.stateFromSnapshot(doc)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	a.pools = state.pools
	a.tenants = state.tenants
	a.direct = state.direct
	a.tags = state.tags
	a.rounding = state.rounding
	a.mu.Unlock()
	return nil
}

type allocatorState struct {
	pools    map[string]*poolState
	tenants  map[string]struct{}
	direct   map[string]int64
	tags     map[string][]string
	rounding Rounding
}

func (a *CostShowbackAllocator) stateFromSnapshot(doc snapshotDoc) (allocatorState, error) {
	if doc.Version != snapshotVersion || doc.Pools == nil || doc.Tenants == nil ||
		doc.Direct == nil || doc.Tags == nil {
		return allocatorState{}, ErrBadSnapshot
	}
	if doc.Rounding.Mode != "" && doc.Rounding.Mode != RoundingStableRemainder {
		return allocatorState{}, ErrBadSnapshot
	}
	if len(doc.Pools) > a.limits.MaxPools || len(doc.Tenants) > a.limits.MaxTenants {
		return allocatorState{}, ErrBadSnapshot
	}

	tenants := make(map[string]struct{}, len(doc.Tenants))
	for _, tenant := range doc.Tenants {
		if strings.TrimSpace(tenant) == "" {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := tenants[tenant]; exists {
			return allocatorState{}, ErrBadSnapshot
		}
		tenants[tenant] = struct{}{}
	}

	pools := make(map[string]*poolState, len(doc.Pools))
	for _, snapshot := range doc.Pools {
		if strings.TrimSpace(snapshot.Name) == "" || snapshot.Amount <= 0 ||
			snapshot.Weights == nil || snapshot.Charges == nil {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := pools[snapshot.Name]; exists {
			return allocatorState{}, ErrBadSnapshot
		}
		if len(snapshot.Weights) > a.limits.MaxWeights || len(snapshot.Charges) > a.limits.MaxCharges {
			return allocatorState{}, ErrBadSnapshot
		}

		p := &poolState{
			amount:    snapshot.Amount,
			weights:   make(map[string]int64, len(snapshot.Weights)),
			charges:   make([]Charge, 0, len(snapshot.Charges)),
			allocated: snapshot.Allocated,
			sealed:    snapshot.Sealed,
		}
		for _, weight := range snapshot.Weights {
			if strings.TrimSpace(weight.Tenant) == "" || weight.Weight < 0 || weight.Weight > a.limits.MaxWeight {
				return allocatorState{}, ErrBadSnapshot
			}
			if _, exists := p.weights[weight.Tenant]; exists {
				return allocatorState{}, ErrBadSnapshot
			}
			if _, exists := tenants[weight.Tenant]; !exists {
				return allocatorState{}, ErrBadSnapshot
			}
			p.weights[weight.Tenant] = weight.Weight
		}

		if !snapshot.Allocated {
			if snapshot.Sealed || len(snapshot.Charges) != 0 {
				return allocatorState{}, ErrBadSnapshot
			}
		} else {
			if len(snapshot.Charges) == 0 {
				return allocatorState{}, ErrBadSnapshot
			}
			seenCharges := make(map[string]struct{}, len(snapshot.Charges))
			var chargeTotal int64
			for _, charge := range snapshot.Charges {
				_, hasWeight := p.weights[charge.Tenant]
				if charge.Pool != snapshot.Name || charge.Amount <= 0 || charge.Units <= 0 ||
					!hasWeight {
					return allocatorState{}, ErrBadSnapshot
				}
				if _, exists := seenCharges[charge.Tenant]; exists {
					return allocatorState{}, ErrBadSnapshot
				}
				if charge.Amount > maxInt64-chargeTotal {
					return allocatorState{}, ErrBadSnapshot
				}
				seenCharges[charge.Tenant] = struct{}{}
				p.charges = append(p.charges, charge)
				chargeTotal += charge.Amount
			}
			if chargeTotal != snapshot.Amount {
				return allocatorState{}, ErrBadSnapshot
			}
		}
		pools[snapshot.Name] = p
	}

	direct := make(map[string]int64, len(doc.Direct))
	for _, cost := range doc.Direct {
		if cost.Amount <= 0 || strings.TrimSpace(cost.Tenant) == "" {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := tenants[cost.Tenant]; !exists {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := direct[cost.Tenant]; exists {
			return allocatorState{}, ErrBadSnapshot
		}
		direct[cost.Tenant] = cost.Amount
	}

	tags := make(map[string][]string, len(doc.Tags))
	for _, entry := range doc.Tags {
		if strings.TrimSpace(entry.Tenant) == "" || entry.Tags == nil {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := tenants[entry.Tenant]; !exists {
			return allocatorState{}, ErrBadSnapshot
		}
		if _, exists := tags[entry.Tenant]; exists {
			return allocatorState{}, ErrBadSnapshot
		}
		seenTags := make(map[string]struct{}, len(entry.Tags))
		for _, tag := range entry.Tags {
			if strings.TrimSpace(tag) == "" {
				return allocatorState{}, ErrBadSnapshot
			}
			if _, exists := seenTags[tag]; exists {
				return allocatorState{}, ErrBadSnapshot
			}
			seenTags[tag] = struct{}{}
		}
		tags[entry.Tenant] = append([]string(nil), entry.Tags...)
	}

	return allocatorState{
		pools:    pools,
		tenants:  tenants,
		direct:   direct,
		tags:     tags,
		rounding: doc.Rounding,
	}, nil
}

func (a *CostShowbackAllocator) poolNamesLocked() []string {
	names := make([]string, 0, len(a.pools))
	for name := range a.pools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedTenants(tenants map[string]struct{}) []string {
	names := make([]string, 0, len(tenants))
	for tenant := range tenants {
		names = append(names, tenant)
	}
	sort.Strings(names)
	return names
}

func sortedWeightTenants(weights map[string]int64) []string {
	names := make([]string, 0, len(weights))
	for tenant := range weights {
		names = append(names, tenant)
	}
	sort.Strings(names)
	return names
}

func cloneCharges(charges []Charge) []Charge {
	if len(charges) == 0 {
		return []Charge{}
	}
	return append([]Charge(nil), charges...)
}

const maxInt64 = int64(^uint64(0) >> 1)
