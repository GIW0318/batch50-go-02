package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrUnsupportedSize reports a page size outside the supported tiers.
	ErrUnsupportedSize = errors.New("unsupported hugepage size")
	// ErrNoFreePages reports that no node can satisfy the request.
	ErrNoFreePages = errors.New("no free hugepages")
	// ErrDoubleRelease reports a second release of the same allocation.
	ErrDoubleRelease = errors.New("allocation already released")
	// ErrOvercommitCap reports an overcommit setting or reservation beyond the cap.
	ErrOvercommitCap = errors.New("overcommit cap exceeded")
	// ErrUnknownReservation reports a reservation identifier that is not tracked.
	ErrUnknownReservation = errors.New("unknown reservation")
)

// HugepageSize identifies a hugepage tier.
type HugepageSize int

// Supported hugepage tiers.
const (
	Size2MB HugepageSize = iota + 1
	Size1GB
)

// NodeCapacity describes the pages installed on one NUMA node.
type NodeCapacity struct {
	Node     int
	Pages2MB int
	Pages1GB int
}

// PoolConfig carries the pool layout and policy.
type PoolConfig struct {
	Nodes             []NodeCapacity
	CrossNodeFallback bool
	OvercommitPercent int
	ReservationTTL    int64
}

// AllocResult describes one successful allocation.
type AllocResult struct {
	AllocID   string
	Size      HugepageSize
	Pages     int
	Node      int
	CrossNode bool
}

// PoolStats reports reservation and occupancy counters.
type PoolStats struct {
	Reserved2MB       int
	Reserved1GB       int
	InUse2MB          int
	InUse1GB          int
	OvercommitPercent int
}

// HugepagePoolAllocator manages per-node hugepage pools.
type HugepagePoolAllocator struct {
	cfg PoolConfig
}

// NewHugepagePoolAllocator builds a pool allocator from cfg.
func NewHugepagePoolAllocator(cfg PoolConfig) *HugepagePoolAllocator {
	return &HugepagePoolAllocator{cfg: cfg}
}

// Reserve records a reservation for pages on node.
func (p *HugepagePoolAllocator) Reserve(id string, size HugepageSize, pages, node int) error {
	return errNotImplemented
}

// CancelReservation drops an unused reservation.
func (p *HugepagePoolAllocator) CancelReservation(id string) error { return errNotImplemented }

// Allocate turns a reservation into an allocation.
func (p *HugepagePoolAllocator) Allocate(reservationID, allocID string, size HugepageSize, pages, node int) (AllocResult, error) {
	return AllocResult{}, errNotImplemented
}

// Release returns an allocation to its original pool and node.
func (p *HugepagePoolAllocator) Release(allocID string) error { return errNotImplemented }

// NodeFree returns the free page count of a node for one tier.
func (p *HugepagePoolAllocator) NodeFree(node int, size HugepageSize) int { return 0 }

// Defrag compacts free page slots on a node and returns the moved count.
func (p *HugepagePoolAllocator) Defrag(node int) int { return 0 }

// SetOvercommit changes the overcommit percentage within the hard cap.
func (p *HugepagePoolAllocator) SetOvercommit(percent int) error { return errNotImplemented }

// AllocStats snapshots the pool counters.
func (p *HugepagePoolAllocator) AllocStats() PoolStats { return PoolStats{} }

// Snapshot serialises the pool state.
func (p *HugepagePoolAllocator) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore loads a previously captured pool state.
func (p *HugepagePoolAllocator) Restore(data []byte) error { return errNotImplemented }
