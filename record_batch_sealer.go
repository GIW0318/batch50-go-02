package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidRecord        = errors.New("invalid collect record")
	ErrDuplicateRecord      = errors.New("collect record already pending")
	ErrPendingLimit         = errors.New("pending record limit reached")
	ErrNothingToSeal        = errors.New("no records to seal")
	ErrInvalidLimits        = errors.New("invalid batch limits")
	ErrUnknownBatch         = errors.New("batch not found")
	ErrAlreadyAcked         = errors.New("batch already acknowledged")
	ErrRollbackWindowClosed = errors.New("rollback window closed")
	ErrBadSnapshot          = errors.New("invalid sealer snapshot")
)

// BatchLimits carries the hard caps of batch sealing.
type BatchLimits struct {
	MaxRecords        int
	MaxBytes          int
	MaxPendingRecords int
	MaxHoldTicks      int64
	MaxAckWindowTicks int64
}

// CollectRecord is one captured record waiting to be sealed.
type CollectRecord struct {
	ID      string
	Payload []byte
}

// SealedBatch is one sealed commit unit. Notes carries the reason when a single
// record exceeds the batch byte limit and therefore gets its own batch.
type SealedBatch struct {
	Seq        int64
	RecordIDs  []string
	Bytes      int
	SealedTick int64
	Acked      bool
	RolledBack bool
	Notes      []string
}

// SealerStats is a point in time counter snapshot.
type SealerStats struct {
	Pending    int
	Sealed     int
	Acked      int
	RolledBack int
}

type RecordBatchSealer struct {
	mu sync.Mutex
}

func NewRecordBatchSealer(limits BatchLimits) *RecordBatchSealer {
	return &RecordBatchSealer{}
}

func (s *RecordBatchSealer) Append(id string, payload []byte) error {
	return errNotImplemented
}

func (s *RecordBatchSealer) Seal() (SealedBatch, error) {
	return SealedBatch{}, errNotImplemented
}

func (s *RecordBatchSealer) Flush() ([]SealedBatch, error) {
	return nil, errNotImplemented
}

func (s *RecordBatchSealer) Pending() int {
	return 0
}

func (s *RecordBatchSealer) Ack(seq int64) error {
	return errNotImplemented
}

func (s *RecordBatchSealer) Rollback(seq int64) error {
	return errNotImplemented
}

func (s *RecordBatchSealer) SetLimits(limits BatchLimits) error {
	return errNotImplemented
}

func (s *RecordBatchSealer) Tick() int64 {
	return 0
}

func (s *RecordBatchSealer) Batch(seq int64) (SealedBatch, bool) {
	return SealedBatch{}, false
}

func (s *RecordBatchSealer) Batches() []SealedBatch {
	return nil
}

func (s *RecordBatchSealer) Stats() SealerStats {
	return SealerStats{}
}

func (s *RecordBatchSealer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *RecordBatchSealer) Restore(data []byte) error {
	return errNotImplemented
}
