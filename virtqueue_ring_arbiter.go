package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	DescFlagNext     = 0x0001
	DescFlagWrite    = 0x0002
	DescFlagIndirect = 0x0004
)

var (
	ErrQueueSize        = errors.New("queue size must be a power of two within the cap")
	ErrQueueFull        = errors.New("no free descriptor left")
	ErrBadDescriptor    = errors.New("invalid descriptor")
	ErrChainCycle       = errors.New("descriptor chain contains a cycle or duplicate")
	ErrChainTooLong     = errors.New("descriptor chain exceeds the limit")
	ErrAlreadyPublished = errors.New("descriptor chain already published")
	ErrUnknownHead      = errors.New("used entry does not match a published head")
	ErrBadBatch         = errors.New("used batch exceeds the limit")
	ErrBadSnapshot      = errors.New("invalid virtqueue snapshot")
)

type Limits struct {
	MaxSize  int `json:"max_size"`
	MaxChain int `json:"max_chain"`
	MaxBatch int `json:"max_batch"`
}

type Descriptor struct {
	Index     int    `json:"index"`
	Addr      uint64 `json:"addr"`
	Length    int    `json:"length"`
	Flags     uint16 `json:"flags"`
	Next      int    `json:"next"`
	InUse     bool   `json:"in_use"`
	Published bool   `json:"published"`
}

type Stats struct {
	Size          int    `json:"size"`
	Free          int    `json:"free"`
	InFlight      int    `json:"in_flight"`
	Kicks         uint64 `json:"kicks"`
	Interrupts    uint64 `json:"interrupts"`
	AvailIndex    uint16 `json:"avail_index"`
	UsedIndex     uint16 `json:"used_index"`
	Notifications bool   `json:"notifications"`
}

type VirtqueueRingArbiter struct {
	mu            sync.Mutex
	limits        Limits
	size          int
	descriptors   []Descriptor
	avail         []int
	availIndex    uint16
	usedIndex     uint16
	inFlight      int
	kicks         uint64
	interrupts    uint64
	notifications bool
}

func NewVirtqueueRingArbiter(limits Limits) *VirtqueueRingArbiter {
	return &VirtqueueRingArbiter{limits: limits}
}

func (q *VirtqueueRingArbiter) SetSize(n int) error {
	return errNotImplemented
}

func (q *VirtqueueRingArbiter) AddBuffer(addr uint64, length int, flags uint16) (int, error) {
	return 0, errNotImplemented
}

func (q *VirtqueueRingArbiter) Chain(heads []int) (int, error) {
	return 0, errNotImplemented
}

func (q *VirtqueueRingArbiter) Publish(head int) error {
	return errNotImplemented
}

func (q *VirtqueueRingArbiter) Available() []int {
	return nil
}

func (q *VirtqueueRingArbiter) Consume(used []int) error {
	return errNotImplemented
}

func (q *VirtqueueRingArbiter) UsedIndex() uint16 {
	return 0
}

func (q *VirtqueueRingArbiter) SetNotification(enable bool) error {
	return errNotImplemented
}

func (q *VirtqueueRingArbiter) Reset() error {
	return errNotImplemented
}

func (q *VirtqueueRingArbiter) Stats() Stats {
	return Stats{}
}

func (q *VirtqueueRingArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (q *VirtqueueRingArbiter) Restore(data []byte) error {
	return errNotImplemented
}
