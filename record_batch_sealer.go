package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

const recordOverheadBytes = 32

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

type pendingRecord struct {
	ID         string
	Payload    []byte
	AppendedAt int64
}

type batchState struct {
	Batch          SealedBatch
	Records        []pendingRecord
	AckWindowTicks int64
}

type RecordBatchSealer struct {
	mu      sync.Mutex
	limits  BatchLimits
	pending []pendingRecord
	batches map[int64]*batchState
	nextSeq int64
	tick    int64

	lastTimedSealTick int64
}

func NewRecordBatchSealer(limits BatchLimits) *RecordBatchSealer {
	return &RecordBatchSealer{
		limits:            limits,
		batches:           make(map[int64]*batchState),
		nextSeq:           1,
		lastTimedSealTick: -1,
	}
}

func (s *RecordBatchSealer) Append(id string, payload []byte) error {
	if strings.TrimSpace(id) == "" || len(payload) == 0 {
		return ErrInvalidRecord
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.pending {
		if s.pending[i].ID == id {
			return ErrDuplicateRecord
		}
	}
	if s.limits.MaxPendingRecords > 0 && len(s.pending) >= s.limits.MaxPendingRecords {
		return ErrPendingLimit
	}

	record := pendingRecord{
		ID:         id,
		Payload:    append([]byte(nil), payload...),
		AppendedAt: s.tick,
	}
	s.pending = append(s.pending, record)
	return nil
}

func (s *RecordBatchSealer) Seal() (SealedBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sealLocked()
}

func (s *RecordBatchSealer) sealLocked() (SealedBatch, error) {
	if len(s.pending) == 0 {
		return SealedBatch{}, ErrNothingToSeal
	}

	timeTriggered := s.limits.MaxHoldTicks > 0 &&
		s.tick-s.pending[0].AppendedAt >= s.limits.MaxHoldTicks
	if timeTriggered && s.lastTimedSealTick == s.tick {
		return SealedBatch{}, ErrNothingToSeal
	}

	batch, consumed := s.packLocked()
	records := copyPendingRecords(s.pending[:consumed])
	s.pending = append([]pendingRecord(nil), s.pending[consumed:]...)

	seq := s.nextSeq
	s.nextSeq++
	batch.Seq = seq
	batch.SealedTick = s.tick
	stored := &batchState{
		Batch:          batch,
		Records:        records,
		AckWindowTicks: s.limits.MaxAckWindowTicks,
	}
	s.batches[seq] = stored

	if timeTriggered {
		s.lastTimedSealTick = s.tick
	}
	return cloneSealedBatch(batch), nil
}

func (s *RecordBatchSealer) Flush() ([]SealedBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	batches := make([]SealedBatch, 0)
	for len(s.pending) > 0 {
		batch, consumed := s.packLocked()
		records := copyPendingRecords(s.pending[:consumed])
		s.pending = append([]pendingRecord(nil), s.pending[consumed:]...)

		seq := s.nextSeq
		s.nextSeq++
		batch.Seq = seq
		batch.SealedTick = s.tick
		s.batches[seq] = &batchState{
			Batch:          batch,
			Records:        records,
			AckWindowTicks: s.limits.MaxAckWindowTicks,
		}
		batches = append(batches, cloneSealedBatch(batch))
	}
	return batches, nil
}

// packLocked selects the longest prefix that fits the current caps. An
// oversized first record is allowed to occupy a batch by itself.
func (s *RecordBatchSealer) packLocked() (SealedBatch, int) {
	batch := SealedBatch{RecordIDs: make([]string, 0), Notes: make([]string, 0)}
	maxRecords := s.limits.MaxRecords
	maxBytes := s.limits.MaxBytes

	for i, record := range s.pending {
		recordBytes := len(record.Payload) + recordOverheadBytes
		if i == 0 && maxBytes > 0 && recordBytes > maxBytes {
			batch.RecordIDs = append(batch.RecordIDs, record.ID)
			batch.Bytes = recordBytes
			batch.Notes = append(batch.Notes,
				"record exceeds batch byte limit and was sealed alone")
			return batch, 1
		}

		if maxRecords > 0 && len(batch.RecordIDs) >= maxRecords {
			break
		}
		if maxBytes > 0 && batch.Bytes+recordBytes > maxBytes {
			break
		}

		batch.RecordIDs = append(batch.RecordIDs, record.ID)
		batch.Bytes += recordBytes
	}
	return batch, len(batch.RecordIDs)
}

func copyPendingRecords(records []pendingRecord) []pendingRecord {
	result := make([]pendingRecord, len(records))
	for i, record := range records {
		result[i] = pendingRecord{
			ID:         record.ID,
			Payload:    append([]byte(nil), record.Payload...),
			AppendedAt: record.AppendedAt,
		}
	}
	return result
}

func (s *RecordBatchSealer) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

func (s *RecordBatchSealer) Ack(seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, ok := s.batches[seq]
	if !ok {
		return ErrUnknownBatch
	}
	if batch.Batch.Acked {
		return ErrAlreadyAcked
	}
	if batch.Batch.RolledBack {
		return ErrUnknownBatch
	}
	batch.Batch.Acked = true
	return nil
}

func (s *RecordBatchSealer) Rollback(seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, ok := s.batches[seq]
	if !ok {
		return ErrUnknownBatch
	}
	if batch.Batch.RolledBack {
		return nil
	}
	if batch.Batch.Acked && s.tick-batch.Batch.SealedTick > batch.AckWindowTicks {
		return ErrRollbackWindowClosed
	}
	if s.limits.MaxPendingRecords > 0 &&
		len(s.pending)+len(batch.Records) > s.limits.MaxPendingRecords {
		return ErrPendingLimit
	}

	restored := make([]pendingRecord, len(batch.Records))
	for i := range batch.Records {
		restored[i] = pendingRecord{
			ID:         batch.Records[i].ID,
			Payload:    append([]byte(nil), batch.Records[i].Payload...),
			AppendedAt: batch.Records[i].AppendedAt,
		}
	}
	s.pending = append(restored, s.pending...)
	batch.Batch.RolledBack = true
	return nil
}

func (s *RecordBatchSealer) SetLimits(limits BatchLimits) error {
	if limits.MaxRecords <= 0 || limits.MaxBytes <= 0 ||
		limits.MaxPendingRecords <= 0 || limits.MaxHoldTicks <= 0 ||
		limits.MaxAckWindowTicks <= 0 {
		return ErrInvalidLimits
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = limits
	return nil
}

func (s *RecordBatchSealer) Tick() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tick++
	return s.tick
}

func (s *RecordBatchSealer) Batch(seq int64) (SealedBatch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, ok := s.batches[seq]
	if !ok {
		return SealedBatch{}, false
	}
	return cloneSealedBatch(batch.Batch), true
}

func (s *RecordBatchSealer) Batches() []SealedBatch {
	s.mu.Lock()
	defer s.mu.Unlock()

	seqs := make([]int64, 0, len(s.batches))
	for seq := range s.batches {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })

	batches := make([]SealedBatch, 0, len(seqs))
	for _, seq := range seqs {
		batches = append(batches, cloneSealedBatch(s.batches[seq].Batch))
	}
	return batches
}

func (s *RecordBatchSealer) Stats() SealerStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := SealerStats{Pending: len(s.pending), Sealed: len(s.batches)}
	for _, batch := range s.batches {
		if batch.Batch.Acked {
			stats.Acked++
		}
		if batch.Batch.RolledBack {
			stats.RolledBack++
		}
	}
	return stats
}

type snapshotLimits struct {
	MaxRecords        int   `json:"max_records"`
	MaxBytes          int   `json:"max_bytes"`
	MaxPendingRecords int   `json:"max_pending_records"`
	MaxHoldTicks      int64 `json:"max_hold_ticks"`
	MaxAckWindowTicks int64 `json:"max_ack_window_ticks"`
}

type snapshotRecord struct {
	ID         string `json:"id"`
	Payload    []byte `json:"payload"`
	AppendedAt int64  `json:"appended_at,omitempty"`
}

type snapshotBatch struct {
	Seq            int64            `json:"seq"`
	RecordIDs      []string         `json:"record_ids"`
	Bytes          int              `json:"bytes"`
	SealedTick     int64            `json:"sealed_tick"`
	Acked          bool             `json:"acked"`
	RolledBack     bool             `json:"rolled_back"`
	Notes          []string         `json:"notes,omitempty"`
	Records        []snapshotRecord `json:"records"`
	AckWindowTicks int64            `json:"ack_window_ticks"`
}

type sealerSnapshotState struct {
	Limits            snapshotLimits   `json:"limits"`
	Pending           []snapshotRecord `json:"pending"`
	Batches           []snapshotBatch  `json:"batches"`
	NextSeq           int64            `json:"next_seq"`
	Tick              int64            `json:"tick"`
	LastTimedSealTick int64            `json:"last_timed_seal_tick"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	State    json.RawMessage `json:"state"`
}

const (
	sealerSnapshotMagic   = "gsb-record-batch-sealer"
	sealerSnapshotVersion = 1
)

func (s *RecordBatchSealer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := sealerSnapshotState{
		Limits: snapshotLimits{
			MaxRecords:        s.limits.MaxRecords,
			MaxBytes:          s.limits.MaxBytes,
			MaxPendingRecords: s.limits.MaxPendingRecords,
			MaxHoldTicks:      s.limits.MaxHoldTicks,
			MaxAckWindowTicks: s.limits.MaxAckWindowTicks,
		},
		Pending:           snapshotRecords(s.pending),
		NextSeq:           s.nextSeq,
		Tick:              s.tick,
		LastTimedSealTick: s.lastTimedSealTick,
	}

	seqs := make([]int64, 0, len(s.batches))
	for seq := range s.batches {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	state.Batches = make([]snapshotBatch, 0, len(seqs))
	for _, seq := range seqs {
		stored := s.batches[seq]
		state.Batches = append(state.Batches, snapshotBatch{
			Seq:            stored.Batch.Seq,
			RecordIDs:      append([]string(nil), stored.Batch.RecordIDs...),
			Bytes:          stored.Batch.Bytes,
			SealedTick:     stored.Batch.SealedTick,
			Acked:          stored.Batch.Acked,
			RolledBack:     stored.Batch.RolledBack,
			Notes:          append([]string(nil), stored.Batch.Notes...),
			Records:        snapshotRecords(stored.Records),
			AckWindowTicks: stored.AckWindowTicks,
		})
	}

	stateJSON, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(stateJSON)
	envelope := snapshotEnvelope{
		Magic:    sealerSnapshotMagic,
		Version:  sealerSnapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		State:    stateJSON,
	}
	return json.Marshal(envelope)
}

func snapshotRecords(records []pendingRecord) []snapshotRecord {
	result := make([]snapshotRecord, len(records))
	for i, record := range records {
		result[i] = snapshotRecord{
			ID:         record.ID,
			Payload:    append([]byte(nil), record.Payload...),
			AppendedAt: record.AppendedAt,
		}
	}
	return result
}

func (s *RecordBatchSealer) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = restored.limits
	s.pending = restored.pending
	s.batches = restored.batches
	s.nextSeq = restored.nextSeq
	s.tick = restored.tick
	s.lastTimedSealTick = restored.lastTimedSealTick
	return nil
}

func decodeSnapshot(data []byte) (*RecordBatchSealer, error) {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	if envelope.Magic != sealerSnapshotMagic ||
		envelope.Version != sealerSnapshotVersion ||
		len(envelope.State) == 0 {
		return nil, ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.State)
	expected, err := hex.DecodeString(envelope.Checksum)
	if err != nil || !bytes.Equal(expected, sum[:]) {
		return nil, ErrBadSnapshot
	}

	var state sealerSnapshotState
	if err := json.Unmarshal(envelope.State, &state); err != nil {
		return nil, err
	}
	return validateSnapshotState(state)
}

func validateSnapshotState(state sealerSnapshotState) (*RecordBatchSealer, error) {
	if state.NextSeq < 1 || state.Tick < 0 ||
		state.LastTimedSealTick < -1 || state.LastTimedSealTick > state.Tick {
		return nil, ErrBadSnapshot
	}

	limits := BatchLimits{
		MaxRecords:        state.Limits.MaxRecords,
		MaxBytes:          state.Limits.MaxBytes,
		MaxPendingRecords: state.Limits.MaxPendingRecords,
		MaxHoldTicks:      state.Limits.MaxHoldTicks,
		MaxAckWindowTicks: state.Limits.MaxAckWindowTicks,
	}
	if limits.MaxRecords <= 0 || limits.MaxBytes <= 0 ||
		limits.MaxPendingRecords <= 0 || limits.MaxHoldTicks <= 0 ||
		limits.MaxAckWindowTicks <= 0 {
		return nil, ErrBadSnapshot
	}

	pending := make([]pendingRecord, len(state.Pending))
	for i, record := range state.Pending {
		if strings.TrimSpace(record.ID) == "" || len(record.Payload) == 0 || record.AppendedAt < 0 {
			return nil, ErrBadSnapshot
		}
		pending[i] = pendingRecord{
			ID:         record.ID,
			Payload:    append([]byte(nil), record.Payload...),
			AppendedAt: record.AppendedAt,
		}
	}
	batches := make(map[int64]*batchState, len(state.Batches))
	for _, record := range pending {
		if record.AppendedAt > state.Tick {
			return nil, ErrBadSnapshot
		}
	}
	maxSeq := int64(0)
	for _, batch := range state.Batches {
		if batch.Seq < 1 || batch.SealedTick < 0 || batch.SealedTick > state.Tick ||
			batch.Bytes < 0 || batch.AckWindowTicks <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := batches[batch.Seq]; exists {
			return nil, ErrBadSnapshot
		}
		if len(batch.Records) != len(batch.RecordIDs) || batch.Bytes == 0 {
			return nil, ErrBadSnapshot
		}

		records := make([]pendingRecord, len(batch.Records))
		bytesTotal := 0
		for i, record := range batch.Records {
			if record.ID != batch.RecordIDs[i] || strings.TrimSpace(record.ID) == "" ||
				len(record.Payload) == 0 || record.AppendedAt < 0 ||
				record.AppendedAt > batch.SealedTick {
				return nil, ErrBadSnapshot
			}
			records[i] = pendingRecord{
				ID:         record.ID,
				Payload:    append([]byte(nil), record.Payload...),
				AppendedAt: record.AppendedAt,
			}
			bytesTotal += len(record.Payload) + recordOverheadBytes
		}
		if bytesTotal != batch.Bytes {
			return nil, ErrBadSnapshot
		}

		sealed := SealedBatch{
			Seq:        batch.Seq,
			RecordIDs:  append([]string(nil), batch.RecordIDs...),
			Bytes:      batch.Bytes,
			SealedTick: batch.SealedTick,
			Acked:      batch.Acked,
			RolledBack: batch.RolledBack,
			Notes:      append([]string(nil), batch.Notes...),
		}
		batches[batch.Seq] = &batchState{
			Batch:          sealed,
			Records:        records,
			AckWindowTicks: batch.AckWindowTicks,
		}
		if batch.Seq > maxSeq {
			maxSeq = batch.Seq
		}
	}
	if state.NextSeq <= maxSeq {
		return nil, ErrBadSnapshot
	}

	return &RecordBatchSealer{
		limits:            limits,
		pending:           pending,
		batches:           batches,
		nextSeq:           state.NextSeq,
		tick:              state.Tick,
		lastTimedSealTick: state.LastTimedSealTick,
	}, nil
}

func cloneSealedBatch(batch SealedBatch) SealedBatch {
	return SealedBatch{
		Seq:        batch.Seq,
		RecordIDs:  append([]string(nil), batch.RecordIDs...),
		Bytes:      batch.Bytes,
		SealedTick: batch.SealedTick,
		Acked:      batch.Acked,
		RolledBack: batch.RolledBack,
		Notes:      append([]string(nil), batch.Notes...),
	}
}
