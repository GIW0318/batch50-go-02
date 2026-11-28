package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidOp reports an operation other than read or write.
	ErrInvalidOp = errors.New("invalid operation")
	// ErrInvalidSectors reports a non-positive or inconsistent sector count.
	ErrInvalidSectors = errors.New("invalid sector count")
	// ErrQueueFull reports a submission beyond the queue depth cap.
	ErrQueueFull = errors.New("queue full")
	// ErrBadSnapshot reports snapshot bytes that cannot be decoded.
	ErrBadSnapshot = errors.New("bad snapshot data")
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

// BlockIOMerger merges and dispatches per-device request queues.
type BlockIOMerger struct {
	cfg MergerConfig
}

// NewBlockIOMerger builds a merger from cfg.
func NewBlockIOMerger(cfg MergerConfig) *BlockIOMerger {
	return &BlockIOMerger{cfg: cfg}
}

// Submit appends a request to the device queue.
func (m *BlockIOMerger) Submit(req IORequest) error { return errNotImplemented }

// Merge folds mergeable requests on a device and returns the merge count.
func (m *BlockIOMerger) Merge(device string) int { return 0 }

// Dispatch removes the next batch of requests from the device queue.
func (m *BlockIOMerger) Dispatch(device string) ([]IORequest, error) {
	return nil, errNotImplemented
}

// QueueDepth returns the pending request count of a device.
func (m *BlockIOMerger) QueueDepth(device string) int { return 0 }

// OldestAge returns how long the oldest request has waited.
func (m *BlockIOMerger) OldestAge(device string, now int64) (int64, error) {
	return 0, errNotImplemented
}

// Barrier marks a sequence number as a merge and ordering boundary.
func (m *BlockIOMerger) Barrier(device string, seq int64) error { return errNotImplemented }

// Stats snapshots the merger counters.
func (m *BlockIOMerger) Stats() MergerStats { return MergerStats{} }

// Snapshot serialises the per-device queues.
func (m *BlockIOMerger) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore loads a previously captured queue state.
func (m *BlockIOMerger) Restore(data []byte) error { return errNotImplemented }

// Pending returns the queued requests of a device.
func (m *BlockIOMerger) Pending(device string) []IORequest { return nil }
