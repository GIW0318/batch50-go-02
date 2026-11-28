package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidOp reports an operation other than read or write.
	ErrInvalidOp = errors.New("invalid operation")
	// ErrInvalidSectors reports a non-positive or inconsistent sector count.
	ErrInvalidSectors = errors.New("invalid sector count")
	// ErrQueueFull reports a submission beyond the queue depth cap.
	ErrQueueFull = errors.New("queue full")
	// ErrBadSnapshot reports snapshot bytes that cannot be decoded.
	ErrBadSnapshot = errors.New("bad snapshot data")
)

const (
	opRead  = "read"
	opWrite = "write"
)

// IORequest is one block layer request.
type IORequest struct {
	ID          string
	Device      string
	Op          string
	StartSector int64
	Sectors     int64
	Segments    int
	Seq         int64
	ArrivedAt   int64
	Barrier     bool
}

// MergerConfig carries queue and merge limits.
type MergerConfig struct {
	MaxSegments   int
	MaxQueueDepth int
	AgeThreshold  int64
}

// MergerStats reports request counters.
type MergerStats struct {
	Submitted  int
	Merged     int
	Dispatched int
	QueueDepth int
}

// deviceQueue holds the pending requests of one device plus any barrier
// sequence numbers registered through Barrier.
type deviceQueue struct {
	requests    []IORequest
	barrierSeqs []int64
}

// BlockIOMerger merges and dispatches per-device request queues.
type BlockIOMerger struct {
	cfg MergerConfig

	mu      sync.RWMutex
	devices map[string]*deviceQueue

	submitted  int
	merged     int
	dispatched int
}

// NewBlockIOMerger builds a merger from cfg.
func NewBlockIOMerger(cfg MergerConfig) *BlockIOMerger {
	return &BlockIOMerger{
		cfg:     cfg,
		devices: make(map[string]*deviceQueue),
	}
}

// Submit appends a request to the device queue.
func (m *BlockIOMerger) Submit(req IORequest) error {
	if req.Device == "" || (req.Op != opRead && req.Op != opWrite) {
		return ErrInvalidOp
	}
	if req.Sectors <= 0 || req.StartSector < 0 {
		return ErrInvalidSectors
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	q := m.devices[req.Device]
	if q == nil {
		q = &deviceQueue{}
		m.devices[req.Device] = q
	}
	if len(q.requests) >= m.cfg.MaxQueueDepth {
		return ErrQueueFull
	}

	q.requests = append(q.requests, req)
	m.submitted++
	return nil
}

// Merge folds mergeable requests on a device and returns the merge count.
func (m *BlockIOMerger) Merge(device string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	q := m.devices[device]
	if q == nil || len(q.requests) == 0 {
		return 0
	}

	merged := make([]IORequest, 0, len(q.requests))
	count := 0

	for _, req := range q.requests {
		// A barrier request is a hard merge boundary and never merges.
		if req.Barrier || len(merged) == 0 {
			merged = append(merged, req)
			continue
		}

		idx := len(merged) - 1
		last := merged[idx]
		if last.Barrier ||
			last.Op != req.Op ||
			!adjacentOrOverlap(last, req) ||
			crossesBarrierSeq(q.barrierSeqs, last.Seq, req.Seq) ||
			last.Segments+req.Segments > m.cfg.MaxSegments {
			// Keep the original request boundary: no data is dropped or
			// resized when merging would breach the segment cap.
			merged = append(merged, req)
			continue
		}

		end := last.StartSector + last.Sectors
		if reqEnd := req.StartSector + req.Sectors; reqEnd > end {
			end = reqEnd
		}
		last.Sectors = end - last.StartSector
		last.Segments = last.Segments + req.Segments
		last.Barrier = false
		merged[idx] = last
		count++
	}

	q.requests = merged
	m.merged += count
	return count
}

// Dispatch removes the next batch of requests from the device queue.
func (m *BlockIOMerger) Dispatch(device string) ([]IORequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	q := m.devices[device]
	if q == nil || len(q.requests) == 0 {
		return []IORequest{}, nil
	}

	batch := orderedRequests(q)
	m.dispatched += len(batch)
	q.requests = q.requests[:0]
	return batch, nil
}

// QueueDepth returns the pending request count of a device.
func (m *BlockIOMerger) QueueDepth(device string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	q := m.devices[device]
	if q == nil {
		return 0
	}
	return len(q.requests)
}

// OldestAge returns how long the oldest request has waited.
func (m *BlockIOMerger) OldestAge(device string, now int64) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	q := m.devices[device]
	if q == nil || len(q.requests) == 0 {
		return 0, nil
	}

	age := now - q.requests[0].ArrivedAt
	if age < 0 {
		age = 0
	}
	return age, nil
}

// Barrier marks a sequence number as a merge and ordering boundary.
func (m *BlockIOMerger) Barrier(device string, seq int64) error {
	if device == "" {
		return ErrInvalidOp
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	q := m.devices[device]
	if q == nil {
		q = &deviceQueue{}
		m.devices[device] = q
	}
	for _, existing := range q.barrierSeqs {
		if existing == seq {
			return nil
		}
	}
	q.barrierSeqs = append(q.barrierSeqs, seq)
	return nil
}

// Stats snapshots the merger counters.
func (m *BlockIOMerger) Stats() MergerStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	depth := 0
	for _, q := range m.devices {
		depth += len(q.requests)
	}
	return MergerStats{
		Submitted:  m.submitted,
		Merged:     m.merged,
		Dispatched: m.dispatched,
		QueueDepth: depth,
	}
}

// deviceSnapshot is the serialised view of one device queue.
type deviceSnapshot struct {
	Requests    []IORequest `json:"requests"`
	BarrierSeqs []int64     `json:"barrier_seqs,omitempty"`
}

// mergerSnapshot is the full serialised merger state.
type mergerSnapshot struct {
	Config     MergerConfig             `json:"config"`
	Submitted  int                      `json:"submitted"`
	Merged     int                      `json:"merged"`
	Dispatched int                      `json:"dispatched"`
	Devices    map[string]deviceSnapshot `json:"devices"`
}

// Snapshot serialises the per-device queues.
func (m *BlockIOMerger) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snap := mergerSnapshot{
		Config:     m.cfg,
		Submitted:  m.submitted,
		Merged:     m.merged,
		Dispatched: m.dispatched,
		Devices:    make(map[string]deviceSnapshot, len(m.devices)),
	}
	for device, q := range m.devices {
		requests := make([]IORequest, len(q.requests))
		copy(requests, q.requests)
		barrierSeqs := make([]int64, len(q.barrierSeqs))
		copy(barrierSeqs, q.barrierSeqs)
		snap.Devices[device] = deviceSnapshot{
			Requests:    requests,
			BarrierSeqs: barrierSeqs,
		}
	}
	return json.Marshal(snap)
}

// Restore loads a previously captured queue state.
func (m *BlockIOMerger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap mergerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.cfg = snap.Config
	m.submitted = snap.Submitted
	m.merged = snap.Merged
	m.dispatched = snap.Dispatched
	m.devices = make(map[string]*deviceQueue, len(snap.Devices))
	for device, ds := range snap.Devices {
		requests := make([]IORequest, len(ds.Requests))
		copy(requests, ds.Requests)
		barrierSeqs := make([]int64, len(ds.BarrierSeqs))
		copy(barrierSeqs, ds.BarrierSeqs)
		m.devices[device] = &deviceQueue{
			requests:    requests,
			barrierSeqs: barrierSeqs,
		}
	}
	return nil
}

// Pending returns the queued requests of a device.
func (m *BlockIOMerger) Pending(device string) []IORequest {
	m.mu.RLock()
	defer m.mu.RUnlock()

	q := m.devices[device]
	if q == nil || len(q.requests) == 0 {
		return nil
	}
	out := make([]IORequest, len(q.requests))
	copy(out, q.requests)
	return out
}

// adjacentOrOverlap reports whether two sector ranges touch: adjacent ranges
// share an edge and overlapping ranges share at least one sector.
func adjacentOrOverlap(a, b IORequest) bool {
	aEnd := a.StartSector + a.Sectors
	bEnd := b.StartSector + b.Sectors
	return b.StartSector <= aEnd && bEnd >= a.StartSector
}

// crossesBarrierSeq reports whether a registered barrier sequence number lies
// between the two request sequence numbers, making them unmergeable.
func crossesBarrierSeq(barrierSeqs []int64, a, b int64) bool {
	lo, hi := a, b
	if lo > hi {
		lo, hi = hi, lo
	}
	for _, seq := range barrierSeqs {
		if seq >= lo && seq <= hi {
			return true
		}
	}
	return false
}

// orderedRequests returns the queue in dispatch order: barrier boundaries
// preserve queue ordering, while each segment between barriers is served from
// the oldest arrival to the newest.
func orderedRequests(q *deviceQueue) []IORequest {
	out := make([]IORequest, 0, len(q.requests))
	group := make([]IORequest, 0, len(q.requests))

	flush := func() {
		if len(group) == 0 {
			return
		}
		sort.SliceStable(group, func(i, j int) bool {
			return group[i].ArrivedAt < group[j].ArrivedAt
		})
		out = append(out, group...)
		group = group[:0]
	}

	havePrev := false
	prevSeq := int64(0)
	for _, req := range q.requests {
		if req.Barrier || (havePrev && crossesBarrierSeq(q.barrierSeqs, prevSeq, req.Seq)) {
			flush()
			out = append(out, req)
			havePrev = false
			continue
		}
		group = append(group, req)
		prevSeq = req.Seq
		havePrev = true
	}
	flush()
	return out
}
