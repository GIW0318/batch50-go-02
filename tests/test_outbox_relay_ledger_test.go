package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server2-04"
)

var outboxNow = time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC)

func outboxLimits() impl.OutboxLimits {
	return impl.OutboxLimits{
		MaxRecords:             32,
		MaxBytes:               4096,
		MaxPendingPerAggregate: 8,
	}
}

func appendRecord(t *testing.T, ledger *impl.OutboxRelayLedger, aggregate, payload string) impl.OutboxRecord {
	t.Helper()
	record, err := ledger.Append(aggregate, []byte(payload), outboxNow)
	if err != nil {
		t.Fatalf("Append(%q, %q) failed: %v", aggregate, payload, err)
	}
	return record
}

func TestAppendRejectsBlankAggregateOrEmptyPayload(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	if _, err := ledger.Append("  ", []byte("payload"), outboxNow); !errors.Is(err, impl.ErrBlankAggregate) {
		t.Fatalf("blank aggregate error = %v, want ErrBlankAggregate", err)
	}
	if _, err := ledger.Append("orders", nil, outboxNow); !errors.Is(err, impl.ErrEmptyPayload) {
		t.Fatalf("empty payload error = %v, want ErrEmptyPayload", err)
	}
	if _, err := ledger.Append("orders", []byte{}, outboxNow); !errors.Is(err, impl.ErrEmptyPayload) {
		t.Fatalf("zero-length payload error = %v, want ErrEmptyPayload", err)
	}
	if got := ledger.Stats().Records; got != 0 {
		t.Fatalf("records after rejected appends = %d, want 0", got)
	}
}

func TestAppendAssignsSequences(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	first := appendRecord(t, ledger, "orders", "o1")
	other := appendRecord(t, ledger, "shipments", "s1")
	second := appendRecord(t, ledger, "orders", "o2")

	if first.Seq != 1 || first.Position != 1 {
		t.Fatalf("first record = seq %d position %d, want 1/1", first.Seq, first.Position)
	}
	if other.Seq != 1 || other.Position != 2 {
		t.Fatalf("other aggregate record = seq %d position %d, want 1/2", other.Seq, other.Position)
	}
	if second.Seq != 2 || second.Position != 3 {
		t.Fatalf("second orders record = seq %d position %d, want 2/3", second.Seq, second.Position)
	}
	if got := ledger.NextSeq("orders"); got != 3 {
		t.Fatalf("NextSeq(orders) = %d, want 3", got)
	}
	if got := ledger.NextSeq("shipments"); got != 2 {
		t.Fatalf("NextSeq(shipments) = %d, want 2", got)
	}
	stats := ledger.Stats()
	if stats.Records != 3 || stats.Pending != 3 {
		t.Fatalf("stats records/pending = %d/%d, want 3/3", stats.Records, stats.Pending)
	}
	if stats.Bytes != 6 {
		t.Fatalf("stats bytes = %d, want 6", stats.Bytes)
	}
	if !second.CreatedAt.Equal(outboxNow) {
		t.Fatalf("created at = %v, want %v", second.CreatedAt, outboxNow)
	}
}

func TestAppendConcurrentSameAggregateUniqueSequence(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	const workers = 16
	var wg sync.WaitGroup
	seqs := make([]int64, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			record, err := ledger.Append("orders", []byte("payload"), outboxNow)
			seqs[idx] = record.Seq
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d Append failed: %v", i, err)
		}
	}
	seen := make(map[int64]bool, workers)
	for _, seq := range seqs {
		if seq < 1 || seq > workers {
			t.Fatalf("sequence %d out of range 1..%d", seq, workers)
		}
		if seen[seq] {
			t.Fatalf("duplicate sequence %d across concurrent appends", seq)
		}
		seen[seq] = true
	}
	if got := ledger.NextSeq("orders"); got != workers+1 {
		t.Fatalf("NextSeq(orders) = %d, want %d", got, workers+1)
	}
	if got := ledger.Pending("orders"); got != workers {
		t.Fatalf("Pending(orders) = %d, want %d", got, workers)
	}
}

func TestAppendEnforcesRecordLimit(t *testing.T) {
	limits := outboxLimits()
	limits.MaxRecords = 2
	ledger := impl.NewOutboxRelayLedger(limits)

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "orders", "o2")
	if _, err := ledger.Append("orders", []byte("o3"), outboxNow); !errors.Is(err, impl.ErrRecordLimit) {
		t.Fatalf("third append error = %v, want ErrRecordLimit", err)
	}
	if got := ledger.Stats().Records; got != 2 {
		t.Fatalf("records after rejected append = %d, want 2", got)
	}
}

func TestAppendEnforcesBytesLimit(t *testing.T) {
	limits := outboxLimits()
	limits.MaxBytes = 10
	ledger := impl.NewOutboxRelayLedger(limits)

	appendRecord(t, ledger, "orders", "123456")
	if _, err := ledger.Append("orders", []byte("abcdef"), outboxNow); !errors.Is(err, impl.ErrBytesLimit) {
		t.Fatalf("over-size append error = %v, want ErrBytesLimit", err)
	}
	if got := ledger.Stats().Bytes; got != 6 {
		t.Fatalf("stats bytes after rejected append = %d, want 6", got)
	}
}

func TestAppendEnforcesAggregateBacklog(t *testing.T) {
	limits := outboxLimits()
	limits.MaxPendingPerAggregate = 2
	ledger := impl.NewOutboxRelayLedger(limits)

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "orders", "o2")
	if _, err := ledger.Append("orders", []byte("o3"), outboxNow); !errors.Is(err, impl.ErrBacklogLimit) {
		t.Fatalf("third orders append error = %v, want ErrBacklogLimit", err)
	}
	appendRecord(t, ledger, "shipments", "s1")
	if got := ledger.Pending("orders"); got != 2 {
		t.Fatalf("Pending(orders) = %d, want 2", got)
	}
	if got := ledger.Pending("shipments"); got != 1 {
		t.Fatalf("Pending(shipments) = %d, want 1", got)
	}
}

func TestRelayReturnsPendingInPositionOrder(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "shipments", "s1")
	appendRecord(t, ledger, "orders", "o2")

	batch, err := ledger.Relay(10)
	if err != nil {
		t.Fatalf("Relay failed: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("batch length = %d, want 3", len(batch))
	}
	for i, wantPosition := range []int64{1, 2, 3} {
		if batch[i].Position != wantPosition {
			t.Fatalf("batch[%d].Position = %d, want %d", i, batch[i].Position, wantPosition)
		}
	}
	if batch[0].Aggregate != "orders" || batch[0].Seq != 1 {
		t.Fatalf("batch[0] = %s/%d, want orders/1", batch[0].Aggregate, batch[0].Seq)
	}
	if batch[1].Aggregate != "shipments" || batch[1].Seq != 1 {
		t.Fatalf("batch[1] = %s/%d, want shipments/1", batch[1].Aggregate, batch[1].Seq)
	}
	if batch[2].Aggregate != "orders" || batch[2].Seq != 2 {
		t.Fatalf("batch[2] = %s/%d, want orders/2", batch[2].Aggregate, batch[2].Seq)
	}
	if got := len(ledger.Records()); got != 3 {
		t.Fatalf("Records length = %d, want 3", got)
	}
}

func TestRelayRejectsInvalidLimit(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	for _, max := range []int{0, -3} {
		if _, err := ledger.Relay(max); !errors.Is(err, impl.ErrInvalidLimit) {
			t.Fatalf("Relay(%d) error = %v, want ErrInvalidLimit", max, err)
		}
	}
}

func TestAckRejectsUnknownRecordAndIsIdempotent(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	if err := ledger.Ack("missing", 1); !errors.Is(err, impl.ErrUnknownRecord) {
		t.Fatalf("unknown aggregate ack error = %v, want ErrUnknownRecord", err)
	}
	if err := ledger.Ack("orders", 99); !errors.Is(err, impl.ErrUnknownRecord) {
		t.Fatalf("unknown sequence ack error = %v, want ErrUnknownRecord", err)
	}
	if err := ledger.Ack("orders", 1); err != nil {
		t.Fatalf("first ack failed: %v", err)
	}
	if err := ledger.Ack("orders", 1); err != nil {
		t.Fatalf("duplicate ack failed: %v", err)
	}
	if got := ledger.Watermark(); got != 1 {
		t.Fatalf("Watermark = %d, want 1", got)
	}
}

func TestAckAdvancesWatermarkInOrder(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "orders", "o2")
	appendRecord(t, ledger, "orders", "o3")

	if err := ledger.Ack("orders", 1); err != nil {
		t.Fatalf("ack seq 1 failed: %v", err)
	}
	if got := ledger.Watermark(); got != 1 {
		t.Fatalf("Watermark after ack 1 = %d, want 1", got)
	}
	if err := ledger.Ack("orders", 2); err != nil {
		t.Fatalf("ack seq 2 failed: %v", err)
	}
	if got := ledger.Watermark(); got != 2 {
		t.Fatalf("Watermark after ack 2 = %d, want 2", got)
	}
	if got := ledger.AckedThrough("orders"); got != 2 {
		t.Fatalf("AckedThrough(orders) = %d, want 2", got)
	}
	if got := ledger.Pending("orders"); got != 1 {
		t.Fatalf("Pending(orders) = %d, want 1", got)
	}
	if got := ledger.Stats().Watermark; got != 2 {
		t.Fatalf("Stats watermark = %d, want 2", got)
	}
}

func TestCleanupRemovesConfirmedRecords(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "orders", "o2")
	appendRecord(t, ledger, "shipments", "s1")
	if err := ledger.Ack("orders", 1); err != nil {
		t.Fatalf("ack seq 1 failed: %v", err)
	}
	if err := ledger.Ack("orders", 2); err != nil {
		t.Fatalf("ack seq 2 failed: %v", err)
	}
	removed, err := ledger.Cleanup(1)
	if err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("Cleanup removed = %d, want 1", removed)
	}
	if got := ledger.Stats().Records; got != 2 {
		t.Fatalf("records after Cleanup = %d, want 2", got)
	}
	batch, err := ledger.Relay(10)
	if err != nil {
		t.Fatalf("Relay after Cleanup failed: %v", err)
	}
	if len(batch) != 1 {
		t.Fatalf("Relay after Cleanup returned %d records, want 1", len(batch))
	}
	if batch[0].Aggregate != "shipments" || batch[0].Seq != 1 {
		t.Fatalf("remaining record = %s/%d, want shipments/1", batch[0].Aggregate, batch[0].Seq)
	}
}

func TestRelayKeepsAggregateOrder(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "shipments", "s1")
	appendRecord(t, ledger, "orders", "o2")
	appendRecord(t, ledger, "shipments", "s2")
	appendRecord(t, ledger, "orders", "o3")

	batch, err := ledger.Relay(10)
	if err != nil {
		t.Fatalf("Relay failed: %v", err)
	}
	orders := make([]int64, 0, 3)
	shipments := make([]int64, 0, 2)
	for _, record := range batch {
		switch record.Aggregate {
		case "orders":
			orders = append(orders, record.Seq)
		case "shipments":
			shipments = append(shipments, record.Seq)
		}
	}
	if len(orders) != 3 || orders[0] != 1 || orders[1] != 2 || orders[2] != 3 {
		t.Fatalf("orders sequences = %v, want [1 2 3]", orders)
	}
	if len(shipments) != 2 || shipments[0] != 1 || shipments[1] != 2 {
		t.Fatalf("shipments sequences = %v, want [1 2]", shipments)
	}
}

func TestConcurrentRelayAckConverges(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	const total = 20
	for i := 0; i < total; i++ {
		appendRecord(t, ledger, []string{"agg-0", "agg-1", "agg-2", "agg-3"}[i%4], "payload")
	}

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := 0; round < 300; round++ {
				if ledger.Watermark() >= total {
					return
				}
				batch, err := ledger.Relay(4)
				if err != nil {
					errs <- err
					return
				}
				for _, record := range batch {
					if err := ledger.Ack(record.Aggregate, record.Seq); err != nil {
						errs <- err
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent relay failed: %v", err)
	}
	if got := ledger.Watermark(); got != total {
		t.Fatalf("Watermark = %d, want %d", got, total)
	}
	if got := ledger.Stats().Pending; got != 0 {
		t.Fatalf("pending after convergence = %d, want 0", got)
	}
}

func TestSnapshotRestoreKeepsSequenceAndWatermark(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())

	appendRecord(t, ledger, "orders", "o1")
	appendRecord(t, ledger, "orders", "o2")
	appendRecord(t, ledger, "shipments", "s1")
	if err := ledger.Ack("orders", 1); err != nil {
		t.Fatalf("ack failed: %v", err)
	}
	snapshot, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewOutboxRelayLedger(outboxLimits())
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Watermark(); got != 1 {
		t.Fatalf("restored watermark = %d, want 1", got)
	}
	if got := restored.NextSeq("orders"); got != 3 {
		t.Fatalf("restored NextSeq(orders) = %d, want 3", got)
	}
	if got := restored.NextSeq("shipments"); got != 2 {
		t.Fatalf("restored NextSeq(shipments) = %d, want 2", got)
	}
	batch, err := restored.Relay(10)
	if err != nil {
		t.Fatalf("Relay after Restore failed: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("restored relay batch = %d records, want 2", len(batch))
	}
	if batch[0].Aggregate != "orders" || batch[0].Seq != 2 {
		t.Fatalf("restored batch[0] = %s/%d, want orders/2", batch[0].Aggregate, batch[0].Seq)
	}
	if batch[1].Aggregate != "shipments" || batch[1].Seq != 1 {
		t.Fatalf("restored batch[1] = %s/%d, want shipments/1", batch[1].Aggregate, batch[1].Seq)
	}
	if got := restored.Stats().Records; got != 3 {
		t.Fatalf("restored records = %d, want 3", got)
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	ledger := impl.NewOutboxRelayLedger(outboxLimits())
	appendRecord(t, ledger, "orders", "o1")

	if err := ledger.Restore([]byte("{not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("broken snapshot error = %v, want ErrBadSnapshot", err)
	}
	if got := ledger.Stats().Records; got != 1 {
		t.Fatalf("records after failed Restore = %d, want 1", got)
	}
	batch, err := ledger.Relay(10)
	if err != nil {
		t.Fatalf("Relay after failed Restore failed: %v", err)
	}
	if len(batch) != 1 || batch[0].Seq != 1 {
		t.Fatalf("relay after failed Restore = %+v, want the original record", batch)
	}
}
