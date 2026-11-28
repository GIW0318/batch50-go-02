package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

type virtqueueSnapshot struct {
	Size          int          `json:"size"`
	Descriptors   []Descriptor `json:"descriptors"`
	Avail         []int        `json:"avail"`
	AvailIndex    uint16       `json:"avail_index"`
	UsedIndex     uint16       `json:"used_index"`
	Kicks         uint64       `json:"kicks"`
	Interrupts    uint64       `json:"interrupts"`
	Notifications bool         `json:"notifications"`
}

func NewVirtqueueRingArbiter(limits Limits) *VirtqueueRingArbiter {
	return &VirtqueueRingArbiter{limits: limits, notifications: true}
}

func (q *VirtqueueRingArbiter) SetSize(n int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.validSize(n) {
		return ErrQueueSize
	}
	q.size = n
	q.resetLocked()
	return nil
}

func (q *VirtqueueRingArbiter) validSize(n int) bool {
	if n < 2 || n&(n-1) != 0 {
		return false
	}
	if q.limits.MaxSize > 0 && n > q.limits.MaxSize {
		return false
	}
	return true
}

func (q *VirtqueueRingArbiter) resetLocked() {
	q.descriptors = make([]Descriptor, q.size)
	for i := range q.descriptors {
		q.descriptors[i].Index = i
		q.descriptors[i].Next = -1
	}
	q.avail = nil
	q.availIndex = 0
	q.usedIndex = 0
	q.inFlight = 0
	q.kicks = 0
	q.interrupts = 0
}

func (q *VirtqueueRingArbiter) AddBuffer(addr uint64, length int, flags uint16) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := range q.descriptors {
		if !q.descriptors[i].InUse {
			q.descriptors[i] = Descriptor{
				Index:  i,
				Addr:   addr,
				Length: length,
				Flags:  flags,
				Next:   -1,
				InUse:  true,
			}
			return i, nil
		}
	}
	return 0, ErrQueueFull
}

func (q *VirtqueueRingArbiter) Chain(heads []int) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(heads) == 0 {
		return 0, ErrBadDescriptor
	}
	if q.limits.MaxChain > 0 && len(heads) > q.limits.MaxChain {
		return 0, ErrChainTooLong
	}
	seen := make(map[int]struct{}, len(heads))
	for _, idx := range heads {
		if idx < 0 || idx >= q.size || !q.descriptors[idx].InUse || q.descriptors[idx].Published {
			return 0, ErrBadDescriptor
		}
		if _, dup := seen[idx]; dup {
			return 0, ErrChainCycle
		}
		seen[idx] = struct{}{}
	}
	for i, idx := range heads {
		next := -1
		if i+1 < len(heads) {
			next = heads[i+1]
		}
		q.descriptors[idx].Next = next
	}
	return heads[0], nil
}

func (q *VirtqueueRingArbiter) Publish(head int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if head < 0 || head >= q.size || !q.descriptors[head].InUse {
		return ErrBadDescriptor
	}
	chain := make([]int, 0, 1)
	visited := make(map[int]struct{})
	for cur := head; cur != -1; {
		if cur < 0 || cur >= q.size || !q.descriptors[cur].InUse {
			return ErrBadDescriptor
		}
		if _, dup := visited[cur]; dup {
			return ErrBadDescriptor
		}
		visited[cur] = struct{}{}
		d := q.descriptors[cur]
		if d.Published {
			return ErrAlreadyPublished
		}
		if d.Length <= 0 {
			return ErrBadDescriptor
		}
		chain = append(chain, cur)
		cur = d.Next
	}
	for _, idx := range chain {
		q.descriptors[idx].Published = true
	}
	q.avail = append(q.avail, head)
	q.availIndex++
	q.inFlight++
	if q.notifications {
		q.kicks++
	}
	return nil
}

func (q *VirtqueueRingArbiter) Available() []int {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]int, len(q.avail))
	copy(out, q.avail)
	return out
}

func (q *VirtqueueRingArbiter) Consume(used []int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.limits.MaxBatch > 0 && len(used) > q.limits.MaxBatch {
		return ErrBadBatch
	}
	if len(used) == 0 {
		return nil
	}
	inFlightHeads := make(map[int]struct{}, len(q.avail))
	for _, head := range q.avail {
		inFlightHeads[head] = struct{}{}
	}
	batch := make(map[int]struct{}, len(used))
	for _, head := range used {
		if _, ok := inFlightHeads[head]; !ok {
			return ErrUnknownHead
		}
		if _, dup := batch[head]; dup {
			return ErrUnknownHead
		}
		batch[head] = struct{}{}
	}
	remaining := make([]int, 0, len(q.avail)-len(used))
	for _, head := range q.avail {
		if _, consumed := batch[head]; !consumed {
			remaining = append(remaining, head)
		}
	}
	q.avail = remaining
	for _, head := range used {
		q.freeChainLocked(head)
	}
	q.usedIndex += uint16(len(used))
	q.inFlight -= len(used)
	q.interrupts++
	return nil
}

func (q *VirtqueueRingArbiter) freeChainLocked(head int) {
	visited := make(map[int]struct{})
	for cur := head; cur != -1; {
		if cur < 0 || cur >= q.size {
			return
		}
		if _, dup := visited[cur]; dup {
			return
		}
		visited[cur] = struct{}{}
		next := q.descriptors[cur].Next
		q.descriptors[cur] = Descriptor{Index: cur, Next: -1}
		cur = next
	}
}

func (q *VirtqueueRingArbiter) UsedIndex() uint16 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.usedIndex
}

func (q *VirtqueueRingArbiter) SetNotification(enable bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.notifications = enable
	return nil
}

func (q *VirtqueueRingArbiter) Reset() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.resetLocked()
	return nil
}

func (q *VirtqueueRingArbiter) Stats() Stats {
	q.mu.Lock()
	defer q.mu.Unlock()
	free := 0
	for _, d := range q.descriptors {
		if !d.InUse {
			free++
		}
	}
	return Stats{
		Size:          q.size,
		Free:          free,
		InFlight:      q.inFlight,
		Kicks:         q.kicks,
		Interrupts:    q.interrupts,
		AvailIndex:    q.availIndex,
		UsedIndex:     q.usedIndex,
		Notifications: q.notifications,
	}
}

func (q *VirtqueueRingArbiter) Snapshot() ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	snap := virtqueueSnapshot{
		Size:          q.size,
		Descriptors:   make([]Descriptor, len(q.descriptors)),
		Avail:         make([]int, len(q.avail)),
		AvailIndex:    q.availIndex,
		UsedIndex:     q.usedIndex,
		Kicks:         q.kicks,
		Interrupts:    q.interrupts,
		Notifications: q.notifications,
	}
	copy(snap.Descriptors, q.descriptors)
	copy(snap.Avail, q.avail)
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (q *VirtqueueRingArbiter) Restore(data []byte) error {
	var snap virtqueueSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.validateSnapshotLocked(&snap); err != nil {
		return err
	}
	descriptors := make([]Descriptor, len(snap.Descriptors))
	copy(descriptors, snap.Descriptors)
	avail := make([]int, len(snap.Avail))
	copy(avail, snap.Avail)
	q.size = snap.Size
	q.descriptors = descriptors
	q.avail = avail
	q.availIndex = snap.AvailIndex
	q.usedIndex = snap.UsedIndex
	q.inFlight = len(avail)
	q.kicks = snap.Kicks
	q.interrupts = snap.Interrupts
	q.notifications = snap.Notifications
	return nil
}

func (q *VirtqueueRingArbiter) validateSnapshotLocked(snap *virtqueueSnapshot) error {
	size := snap.Size
	if !q.validSize(size) {
		return ErrBadSnapshot
	}
	if len(snap.Descriptors) != size {
		return ErrBadSnapshot
	}
	published := 0
	for i, d := range snap.Descriptors {
		if d.Index != i {
			return ErrBadSnapshot
		}
		if d.Next < -1 || d.Next >= size {
			return ErrBadSnapshot
		}
		if !d.InUse {
			if d.Published || d.Next != -1 {
				return ErrBadSnapshot
			}
			continue
		}
		if d.Next != -1 && !snap.Descriptors[d.Next].InUse {
			return ErrBadSnapshot
		}
		if d.Published {
			if d.Length <= 0 {
				return ErrBadSnapshot
			}
			published++
		}
	}
	if len(snap.Avail) > size {
		return ErrBadSnapshot
	}
	if snap.AvailIndex-snap.UsedIndex != uint16(len(snap.Avail)) {
		return ErrBadSnapshot
	}
	heads := make(map[int]struct{}, len(snap.Avail))
	visited := make(map[int]struct{}, published)
	for _, head := range snap.Avail {
		if head < 0 || head >= size {
			return ErrBadSnapshot
		}
		d := snap.Descriptors[head]
		if !d.InUse || !d.Published {
			return ErrBadSnapshot
		}
		if _, dup := heads[head]; dup {
			return ErrBadSnapshot
		}
		heads[head] = struct{}{}
		for cur := head; cur != -1; {
			cd := snap.Descriptors[cur]
			if !cd.InUse || !cd.Published {
				return ErrBadSnapshot
			}
			if _, dup := visited[cur]; dup {
				return ErrBadSnapshot
			}
			visited[cur] = struct{}{}
			cur = cd.Next
		}
	}
	if len(visited) != published {
		return ErrBadSnapshot
	}
	return nil
}
