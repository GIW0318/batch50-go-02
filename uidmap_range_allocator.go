package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// HostRangeBase is the first host subordinate id handed out.
const HostRangeBase uint32 = 100000

// Namespace states.
const (
	StateActive   = "active"
	StateFrozen   = "frozen"
	StateReleased = "released"
)

var (
	ErrBlankOwner        = errors.New("owner is required")
	ErrBlankNamespace    = errors.New("namespace is required")
	ErrBadLength         = errors.New("requested length must be positive")
	ErrOwnerQuota        = errors.New("owner subordinate range quota exceeded")
	ErrNamespaceExists   = errors.New("namespace already exists")
	ErrNamespaceLimit    = errors.New("namespace limit reached")
	ErrNamespaceNotFound = errors.New("namespace not found")
	ErrNamespaceReleased = errors.New("namespace is released")
	ErrRangeInvalid      = errors.New("range is invalid")
	ErrRangeOverlap      = errors.New("range overlaps an existing mapping")
	ErrHostNotReserved   = errors.New("host range is not reserved by the owner")
	ErrSegmentLimit      = errors.New("mapping segment limit reached")
	ErrFrozen            = errors.New("mapping is frozen")
	ErrGroupWriteDenied  = errors.New("group writes are disabled for this namespace")
	ErrBadSnapshot       = errors.New("invalid uidmap snapshot")
)

// Limits caps per-owner ranges, per-namespace segments and live namespaces.
type Limits struct {
	MaxTotalPerOwner uint32
	MaxSegmentsPerNS int
	MaxNamespaces    int
}

// Range is a half-open interval [Start, Start+Length).
type Range struct {
	Start  uint32 `json:"start"`
	Length uint32 `json:"length"`
}

// Segment maps one host range to one inner range.
type Segment struct {
	Host  Range `json:"host"`
	Inner Range `json:"inner"`
}

// Usage reports the subordinate budget consumed by one owner.
type Usage struct {
	Owner      string `json:"owner"`
	Reserved   uint32 `json:"reserved"`
	Segments   int    `json:"segments"`
	Namespaces int    `json:"namespaces"`
}

// NamespaceInfo is the visible state of one namespace.
type NamespaceInfo struct {
	ID                string    `json:"id"`
	Owner             string    `json:"owner"`
	State             string    `json:"state"`
	SetgroupsDisabled bool      `json:"setgroups_disabled"`
	Frozen            bool      `json:"frozen"`
	UID               []Segment `json:"uid"`
	GID               []Segment `json:"gid"`
}

// UidmapRangeAllocator allocates subordinate ids and holds id mappings.
type UidmapRangeAllocator struct {
	mu         sync.Mutex
	limits     Limits
	owners     map[string][]Range
	usedBy     map[Range]string
	namespaces map[string]*NamespaceInfo
}

func NewUidmapRangeAllocator(limits Limits) *UidmapRangeAllocator {
	return &UidmapRangeAllocator{
		limits:     limits,
		owners:     map[string][]Range{},
		usedBy:     map[Range]string{},
		namespaces: map[string]*NamespaceInfo{},
	}
}

func (a *UidmapRangeAllocator) CreateNamespace(ns, owner string) error {
	return errNotImplemented
}

func (a *UidmapRangeAllocator) Reserve(owner string, length int) (Range, error) {
	return Range{}, errNotImplemented
}

func (a *UidmapRangeAllocator) Release(ns string) int {
	return 0
}

func (a *UidmapRangeAllocator) MapUID(ns string, host, inner Range) error {
	return errNotImplemented
}

func (a *UidmapRangeAllocator) MapGID(ns string, host, inner Range, setgroups bool) error {
	return errNotImplemented
}

func (a *UidmapRangeAllocator) Freeze(ns string) error {
	return errNotImplemented
}

func (a *UidmapRangeAllocator) Resolve(ns string, inner uint32) (uint32, bool) {
	return 0, false
}

func (a *UidmapRangeAllocator) Usage(owner string) Usage {
	return Usage{}
}

func (a *UidmapRangeAllocator) Namespace(ns string) (NamespaceInfo, bool) {
	return NamespaceInfo{}, false
}

func (a *UidmapRangeAllocator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *UidmapRangeAllocator) Restore(data []byte) error {
	return errNotImplemented
}
