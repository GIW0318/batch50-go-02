package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// OverlapPolicy 决定重叠分片的裁决方式。
type OverlapPolicy string

const (
	OverlapReject    OverlapPolicy = "reject"
	OverlapFirstWins OverlapPolicy = "first_wins"
)

var (
	ErrBlankDatagram        = errors.New("datagram id is required")
	ErrDatagramExists       = errors.New("datagram already active")
	ErrUnknownDatagram      = errors.New("datagram not found")
	ErrOffsetUnaligned      = errors.New("fragment offset must be a non-negative multiple of eight")
	ErrBadFragmentLength    = errors.New("fragment length is invalid for its position")
	ErrFragmentOverlap      = errors.New("fragment overlaps covered bytes")
	ErrDatagramLimit        = errors.New("active datagram limit reached")
	ErrByteBudget           = errors.New("reassembly byte budget exceeded")
	ErrFragmentLimit        = errors.New("datagram fragment limit reached")
	ErrIncomplete           = errors.New("reassembly has gaps or lacks a final fragment")
	ErrFirstFragmentMissing = errors.New("first fragment is missing")
	ErrLengthConflict       = errors.New("declared total length conflicts with covered bytes")
	ErrInvalidTotal         = errors.New("declared total length must be positive")
	ErrInvalidPolicy        = errors.New("unsupported overlap policy")
	ErrBadSnapshot          = errors.New("invalid reassembly snapshot")
)

// ReassemblyLimits 是重组台账的硬上限配置。
type ReassemblyLimits struct {
	MaxDatagrams  int
	MaxTotalBytes int
	MaxFragments  int
	Timeout       time.Duration
}

// Reassembly 是一组分片重组的元信息。
type Reassembly struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"started_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// State 是一组重组的当前进度。
type State struct {
	DatagramID string `json:"datagram_id"`
	Fragments  int    `json:"fragments"`
	Bytes      int    `json:"bytes"`
	NextOffset int    `json:"next_offset"`
	TotalLen   int    `json:"total_len"`
	Complete   bool   `json:"complete"`
}

// Stats 是重组台账的累计计数。
type Stats struct {
	Active    int `json:"active"`
	Completed int `json:"completed"`
	Dropped   int `json:"dropped"`
	Rejected  int `json:"rejected"`
	Bytes     int `json:"bytes"`
}

// FragmentOverlapFence 维护分片重组的安全裁决。
type FragmentOverlapFence struct {
	cfg ReassemblyLimits
}

func NewFragmentOverlapFence(cfg ReassemblyLimits) *FragmentOverlapFence {
	return &FragmentOverlapFence{cfg: cfg}
}

func (f *FragmentOverlapFence) Begin(datagramID string, now time.Time) (Reassembly, error) {
	return Reassembly{}, errNotImplemented
}

func (f *FragmentOverlapFence) DeclareTotal(datagramID string, totalLen int) error {
	return errNotImplemented
}

func (f *FragmentOverlapFence) Add(datagramID string, offset int, more bool, payload []byte) (State, error) {
	return State{}, errNotImplemented
}

func (f *FragmentOverlapFence) Finish(datagramID string) ([]byte, error) {
	return nil, errNotImplemented
}

func (f *FragmentOverlapFence) Abort(datagramID string) error {
	return errNotImplemented
}

func (f *FragmentOverlapFence) SetPolicy(policy OverlapPolicy) error {
	return errNotImplemented
}

func (f *FragmentOverlapFence) Policy() OverlapPolicy {
	return ""
}

func (f *FragmentOverlapFence) Stats() Stats {
	return Stats{}
}

func (f *FragmentOverlapFence) Status(datagramID string) (State, error) {
	return State{}, errNotImplemented
}

func (f *FragmentOverlapFence) Sweep(now time.Time) int {
	return 0
}

func (f *FragmentOverlapFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (f *FragmentOverlapFence) Restore(data []byte) error {
	return errNotImplemented
}
