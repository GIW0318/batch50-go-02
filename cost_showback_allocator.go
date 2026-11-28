package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

// CostShowbackAllocator spreads shared cost over tenants by usage weight.
type CostShowbackAllocator struct {
	limits Limits
}

func NewCostShowbackAllocator(limits Limits) *CostShowbackAllocator {
	return &CostShowbackAllocator{limits: limits}
}

func (a *CostShowbackAllocator) AddPool(pool string, amount int64) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) SetWeight(pool, tenant string, w int64) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) Allocate(pool string) ([]Charge, error) {
	return nil, errNotImplemented
}

func (a *CostShowbackAllocator) Direct(tenant string, amount int64) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) Bill(tenant string) (Bill, error) {
	return Bill{}, errNotImplemented
}

func (a *CostShowbackAllocator) SetRounding(r Rounding) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) Backfill(tenant, tag string) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) Reconcile() (Report, error) {
	return Report{}, errNotImplemented
}

func (a *CostShowbackAllocator) Close(pool string) error {
	return errNotImplemented
}

func (a *CostShowbackAllocator) Pools() []string {
	return nil
}

func (a *CostShowbackAllocator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *CostShowbackAllocator) Restore(data []byte) error {
	return errNotImplemented
}
