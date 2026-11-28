package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl2-03"
)

func batchLimits() impl.BatchLimits {
	return impl.BatchLimits{
		MaxRecords:        10,
		MaxBytes:          10000,
		MaxPendingRecords: 100,
		MaxHoldTicks:      100,
		MaxAckWindowTicks: 5,
	}
}

func batchPayload(n int) []byte {
	payload := make([]byte, n)
	for i := range payload {
		payload[i] = 'a'
	}
	return payload
}

func mustAppend(t *testing.T, s *impl.RecordBatchSealer, id string, size int) {
	t.Helper()
	if err := s.Append(id, batchPayload(size)); err != nil {
		t.Fatalf("append %s failed: %v", id, err)
	}
}

func mustSeal(t *testing.T, s *impl.RecordBatchSealer) impl.SealedBatch {
	t.Helper()
	batch, err := s.Seal()
	if err != nil {
		t.Fatalf("seal failed: %v", err)
	}
	return batch
}

func TestAppendRejectsBlankIDAndEmptyPayload(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())

	if err := s.Append("   ", batchPayload(8)); !errors.Is(err, impl.ErrInvalidRecord) {
		t.Fatalf("blank id error = %v, want ErrInvalidRecord", err)
	}
	if err := s.Append("rec-1", nil); !errors.Is(err, impl.ErrInvalidRecord) {
		t.Fatalf("empty payload error = %v, want ErrInvalidRecord", err)
	}
	if err := s.Append("rec-2", []byte{}); !errors.Is(err, impl.ErrInvalidRecord) {
		t.Fatalf("zero length payload error = %v, want ErrInvalidRecord", err)
	}
	if got := s.Pending(); got != 0 {
		t.Fatalf("pending = %d, want 0", got)
	}
}

func TestAppendRejectsDuplicateID(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())
	mustAppend(t, s, "rec-1", 8)

	if err := s.Append("rec-1", batchPayload(9)); !errors.Is(err, impl.ErrDuplicateRecord) {
		t.Fatalf("duplicate record error = %v, want ErrDuplicateRecord", err)
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("pending = %d, want 1", got)
	}
}

func TestAppendEnforcesPendingLimit(t *testing.T) {
	limits := batchLimits()
	limits.MaxPendingRecords = 2
	s := impl.NewRecordBatchSealer(limits)
	mustAppend(t, s, "rec-1", 8)
	mustAppend(t, s, "rec-2", 8)

	if err := s.Append("rec-3", batchPayload(8)); !errors.Is(err, impl.ErrPendingLimit) {
		t.Fatalf("over pending limit error = %v, want ErrPendingLimit", err)
	}
	if got := s.Pending(); got != 2 {
		t.Fatalf("pending = %d, want 2", got)
	}
}

func TestSealEmptyQueueRejected(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())

	if _, err := s.Seal(); !errors.Is(err, impl.ErrNothingToSeal) {
		t.Fatalf("seal empty error = %v, want ErrNothingToSeal", err)
	}
	if got := s.Stats().Sealed; got != 0 {
		t.Fatalf("sealed count = %d, want 0", got)
	}
}

func TestSealByRecordCount(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 3
	s := impl.NewRecordBatchSealer(limits)
	mustAppend(t, s, "rec-1", 5)
	mustAppend(t, s, "rec-2", 5)
	mustAppend(t, s, "rec-3", 5)

	batch := mustSeal(t, s)
	if batch.Seq != 1 {
		t.Fatalf("batch seq = %d, want 1", batch.Seq)
	}
	if len(batch.RecordIDs) != 3 {
		t.Fatalf("record ids = %v, want three records", batch.RecordIDs)
	}
	if batch.RecordIDs[0] != "rec-1" || batch.RecordIDs[1] != "rec-2" || batch.RecordIDs[2] != "rec-3" {
		t.Fatalf("record order = %v, want rec-1, rec-2, rec-3", batch.RecordIDs)
	}
	if batch.Bytes != 3*(5+32) {
		t.Fatalf("batch bytes = %d, want %d", batch.Bytes, 3*(5+32))
	}
	if got := s.Pending(); got != 0 {
		t.Fatalf("pending = %d, want 0", got)
	}
}

func TestSealByByteLimit(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 100
	limits.MaxBytes = 100
	s := impl.NewRecordBatchSealer(limits)
	mustAppend(t, s, "rec-1", 40)
	mustAppend(t, s, "rec-2", 40)

	first := mustSeal(t, s)
	if len(first.RecordIDs) != 1 || first.RecordIDs[0] != "rec-1" {
		t.Fatalf("first batch records = %v, want only rec-1", first.RecordIDs)
	}
	if first.Bytes != 40+32 {
		t.Fatalf("first batch bytes = %d, want %d", first.Bytes, 40+32)
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("pending after first seal = %d, want 1", got)
	}
	second := mustSeal(t, s)
	if second.Seq != 2 || len(second.RecordIDs) != 1 || second.RecordIDs[0] != "rec-2" {
		t.Fatalf("second batch = seq %d records %v, want seq 2 with rec-2", second.Seq, second.RecordIDs)
	}
}

func TestSealLeavesRemainderPending(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 2
	s := impl.NewRecordBatchSealer(limits)
	for i := 1; i <= 5; i++ {
		mustAppend(t, s, "rec-"+string(rune('0'+i)), 4)
	}

	first := mustSeal(t, s)
	if len(first.RecordIDs) != 2 {
		t.Fatalf("first batch records = %d, want 2", len(first.RecordIDs))
	}
	if got := s.Pending(); got != 3 {
		t.Fatalf("pending after first seal = %d, want 3", got)
	}
	second := mustSeal(t, s)
	if second.Seq != 2 || len(second.RecordIDs) != 2 {
		t.Fatalf("second batch = seq %d records %d, want seq 2 with 2 records", second.Seq, len(second.RecordIDs))
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("pending after second seal = %d, want 1", got)
	}
}

func TestSequenceMonotonicAcrossSeals(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())

	for want := int64(1); want <= 3; want++ {
		mustAppend(t, s, "rec-"+string(rune('0'+want)), 6)
		batch := mustSeal(t, s)
		if batch.Seq != want {
			t.Fatalf("seal %d produced seq %d", want, batch.Seq)
		}
	}
	stored, ok := s.Batch(2)
	if !ok {
		t.Fatal("batch 2 not found")
	}
	if stored.Seq != 2 || len(stored.RecordIDs) != 1 {
		t.Fatalf("stored batch 2 = seq %d records %v", stored.Seq, stored.RecordIDs)
	}
	if _, ok := s.Batch(9); ok {
		t.Fatal("batch 9 should not exist")
	}
}

func TestSealedBatchIsImmutable(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 5
	s := impl.NewRecordBatchSealer(limits)
	mustAppend(t, s, "rec-1", 6)
	mustAppend(t, s, "rec-2", 6)
	sealed := mustSeal(t, s)

	mustAppend(t, s, "rec-3", 6)
	stored, ok := s.Batch(sealed.Seq)
	if !ok {
		t.Fatalf("batch %d not found", sealed.Seq)
	}
	if len(stored.RecordIDs) != 2 || stored.RecordIDs[0] != "rec-1" || stored.RecordIDs[1] != "rec-2" {
		t.Fatalf("sealed batch records changed to %v", stored.RecordIDs)
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("pending = %d, want 1", got)
	}
}

func TestAckUnknownAndAlreadyAcked(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())
	mustAppend(t, s, "rec-1", 6)
	batch := mustSeal(t, s)

	if err := s.Ack(99); !errors.Is(err, impl.ErrUnknownBatch) {
		t.Fatalf("ack unknown error = %v, want ErrUnknownBatch", err)
	}
	if err := s.Ack(batch.Seq); err != nil {
		t.Fatalf("first ack failed: %v", err)
	}
	if err := s.Ack(batch.Seq); !errors.Is(err, impl.ErrAlreadyAcked) {
		t.Fatalf("second ack error = %v, want ErrAlreadyAcked", err)
	}
	if got := s.Stats().Acked; got != 1 {
		t.Fatalf("acked count = %d, want 1", got)
	}
}

func TestRollbackUnackedBatchRestoresPending(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 3
	s := impl.NewRecordBatchSealer(limits)
	mustAppend(t, s, "rec-1", 6)
	mustAppend(t, s, "rec-2", 6)
	mustAppend(t, s, "rec-3", 6)
	sealed := mustSeal(t, s)

	if err := s.Rollback(99); !errors.Is(err, impl.ErrUnknownBatch) {
		t.Fatalf("rollback unknown error = %v, want ErrUnknownBatch", err)
	}
	if err := s.Rollback(sealed.Seq); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if got := s.Pending(); got != 3 {
		t.Fatalf("pending after rollback = %d, want 3", got)
	}
	stored, ok := s.Batch(sealed.Seq)
	if !ok || !stored.RolledBack {
		t.Fatalf("batch %d should be marked rolled back", sealed.Seq)
	}
	again := mustSeal(t, s)
	if again.Seq != sealed.Seq+1 {
		t.Fatalf("re-seal seq = %d, want %d", again.Seq, sealed.Seq+1)
	}
	if len(again.RecordIDs) != 3 || again.RecordIDs[0] != "rec-1" || again.RecordIDs[2] != "rec-3" {
		t.Fatalf("re-sealed records = %v, want rec-1, rec-2, rec-3", again.RecordIDs)
	}
}

func TestFlushSealsAllPending(t *testing.T) {
	limits := batchLimits()
	limits.MaxRecords = 2
	s := impl.NewRecordBatchSealer(limits)
	for i := 1; i <= 5; i++ {
		mustAppend(t, s, "rec-"+string(rune('0'+i)), 4)
	}

	batches, err := s.Flush()
	if err != nil {
		t.Fatalf("flush failed: %v", err)
	}
	if len(batches) != 3 {
		t.Fatalf("flushed batches = %d, want 3", len(batches))
	}
	for i, batch := range batches {
		if batch.Seq != int64(i+1) {
			t.Fatalf("batch %d seq = %d, want %d", i, batch.Seq, i+1)
		}
	}
	if len(batches[0].RecordIDs) != 2 || len(batches[1].RecordIDs) != 2 || len(batches[2].RecordIDs) != 1 {
		t.Fatalf("batch sizes = %d/%d/%d, want 2/2/1",
			len(batches[0].RecordIDs), len(batches[1].RecordIDs), len(batches[2].RecordIDs))
	}
	if got := s.Pending(); got != 0 {
		t.Fatalf("pending after flush = %d, want 0", got)
	}
}

func TestSetLimitsValidatesAndApplies(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())

	invalid := batchLimits()
	invalid.MaxRecords = 0
	if err := s.SetLimits(invalid); !errors.Is(err, impl.ErrInvalidLimits) {
		t.Fatalf("invalid limits error = %v, want ErrInvalidLimits", err)
	}

	tighter := batchLimits()
	tighter.MaxRecords = 1
	if err := s.SetLimits(tighter); err != nil {
		t.Fatalf("set limits failed: %v", err)
	}
	mustAppend(t, s, "rec-1", 6)
	mustAppend(t, s, "rec-2", 6)
	batch := mustSeal(t, s)
	if len(batch.RecordIDs) != 1 {
		t.Fatalf("batch records = %d, want 1 under the new limit", len(batch.RecordIDs))
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("pending = %d, want 1", got)
	}
}

func TestStatsAndTick(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())
	if got := s.Tick(); got != 1 {
		t.Fatalf("first tick = %d, want 1", got)
	}
	if got := s.Tick(); got != 2 {
		t.Fatalf("second tick = %d, want 2", got)
	}
	mustAppend(t, s, "rec-1", 6)
	mustAppend(t, s, "rec-2", 6)
	batch := mustSeal(t, s)
	if err := s.Ack(batch.Seq); err != nil {
		t.Fatalf("ack failed: %v", err)
	}

	stats := s.Stats()
	if stats.Pending != 0 || stats.Sealed != 1 || stats.Acked != 1 {
		t.Fatalf("stats = %+v, want pending 0 sealed 1 acked 1", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := impl.NewRecordBatchSealer(batchLimits())
	mustAppend(t, s, "rec-1", 6)
	mustAppend(t, s, "rec-2", 6)
	mustAppend(t, s, "rec-3", 6)
	batch := mustSeal(t, s)
	if err := s.Ack(batch.Seq); err != nil {
		t.Fatalf("ack failed: %v", err)
	}
	mustAppend(t, s, "rec-4", 6)
	mustAppend(t, s, "rec-5", 6)

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewRecordBatchSealer(impl.BatchLimits{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if got := restored.Pending(); got != 2 {
		t.Fatalf("restored pending = %d, want 2", got)
	}
	stats := restored.Stats()
	if stats.Sealed != 1 || stats.Acked != 1 {
		t.Fatalf("restored stats = %+v, want sealed 1 acked 1", stats)
	}
	stored, ok := restored.Batch(batch.Seq)
	if !ok {
		t.Fatalf("restored batch %d not found", batch.Seq)
	}
	if !stored.Acked || len(stored.RecordIDs) != 3 {
		t.Fatalf("restored batch = acked %v records %v", stored.Acked, stored.RecordIDs)
	}

	if err := restored.Restore([]byte("not-a-sealer-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Pending(); got != 2 {
		t.Fatalf("pending after corrupt restore = %d, want 2", got)
	}
}
