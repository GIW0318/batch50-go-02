package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl-04"
)

func ledgerConfig() impl.Config {
	return impl.Config{MaxShards: 4, MaxWindows: 8, MaxLate: 4, Lateness: 2, WindowSize: 10}
}

func newLedger(t *testing.T, shards ...string) *impl.WatermarkShardLedger {
	t.Helper()
	l := impl.NewWatermarkShardLedger(ledgerConfig())
	for _, id := range shards {
		if err := l.RegisterShard(id); err != nil {
			t.Fatalf("RegisterShard(%q) failed: %v", id, err)
		}
	}
	return l
}

func event(shard string, seq uint64, at int64) impl.Event {
	return impl.Event{Shard: shard, Seq: seq, Time: at, Payload: "payload"}
}

func TestRegisterShardRejectsBlank(t *testing.T) {
	l := impl.NewWatermarkShardLedger(ledgerConfig())
	if err := l.RegisterShard("   "); !errors.Is(err, impl.ErrBlankShard) {
		t.Fatalf("blank shard error = %v, want ErrBlankShard", err)
	}
	if err := l.RegisterShard(""); !errors.Is(err, impl.ErrBlankShard) {
		t.Fatalf("empty shard error = %v, want ErrBlankShard", err)
	}
}

func TestRegisterShardRejectsDuplicate(t *testing.T) {
	l := newLedger(t, "shard-a")
	if err := l.RegisterShard("shard-a"); !errors.Is(err, impl.ErrShardExists) {
		t.Fatalf("duplicate shard error = %v, want ErrShardExists", err)
	}
	if stats := l.Stats(); stats.Shards != 1 {
		t.Fatalf("shard count = %d, want 1", stats.Shards)
	}
}

func TestRegisterShardEnforcesLimit(t *testing.T) {
	l := impl.NewWatermarkShardLedger(impl.Config{MaxShards: 2, MaxWindows: 4, MaxLate: 2, Lateness: 1, WindowSize: 10})
	if err := l.RegisterShard("shard-a"); err != nil {
		t.Fatalf("first RegisterShard failed: %v", err)
	}
	if err := l.RegisterShard("shard-b"); err != nil {
		t.Fatalf("second RegisterShard failed: %v", err)
	}
	if err := l.RegisterShard("shard-c"); !errors.Is(err, impl.ErrShardLimit) {
		t.Fatalf("third RegisterShard error = %v, want ErrShardLimit", err)
	}
}

func TestAdvanceRejectsUnknownShard(t *testing.T) {
	l := impl.NewWatermarkShardLedger(ledgerConfig())
	if err := l.Advance("shard-missing", 10); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard error = %v, want ErrUnknownShard", err)
	}
}

func TestAdvanceRejectsRegression(t *testing.T) {
	l := newLedger(t, "shard-a")
	if err := l.Advance("shard-a", 50); err != nil {
		t.Fatalf("first Advance failed: %v", err)
	}
	if err := l.Advance("shard-a", 40); !errors.Is(err, impl.ErrWatermarkRegression) {
		t.Fatalf("backwards Advance error = %v, want ErrWatermarkRegression", err)
	}
	if got := l.Watermark(); got != 50 {
		t.Fatalf("watermark = %d, want 50", got)
	}
}

func TestWatermarkTracksAllShards(t *testing.T) {
	l := newLedger(t, "shard-a", "shard-b", "shard-c")
	for _, id := range []string{"shard-a", "shard-b", "shard-c"} {
		if err := l.Advance(id, 10); err != nil {
			t.Fatalf("Advance(%s,10) failed: %v", id, err)
		}
	}
	if got := l.Watermark(); got != 10 {
		t.Fatalf("watermark = %d, want 10", got)
	}
	for _, id := range []string{"shard-a", "shard-b", "shard-c"} {
		if err := l.Advance(id, 20); err != nil {
			t.Fatalf("Advance(%s,20) failed: %v", id, err)
		}
	}
	if got := l.Watermark(); got != 20 {
		t.Fatalf("watermark = %d, want 20", got)
	}
}

func TestAddRejectsUnknownShard(t *testing.T) {
	l := impl.NewWatermarkShardLedger(ledgerConfig())
	if _, err := l.Add("shard-missing", event("shard-missing", 1, 5)); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard error = %v, want ErrUnknownShard", err)
	}
}

func TestAddIgnoresDuplicateSeq(t *testing.T) {
	l := newLedger(t, "shard-a")
	first, err := l.Add("shard-a", event("shard-a", 1, 5))
	if err != nil {
		t.Fatalf("first Add failed: %v", err)
	}
	if !first.Accepted || first.Duplicate {
		t.Fatalf("first verdict = %+v, want accepted and not duplicate", first)
	}
	second, err := l.Add("shard-a", event("shard-a", 1, 5))
	if err != nil {
		t.Fatalf("duplicate Add failed: %v", err)
	}
	if !second.Duplicate || second.Accepted {
		t.Fatalf("duplicate verdict = %+v, want duplicate only", second)
	}
	if err := l.Advance("shard-a", 13); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	closed := l.Close(100)
	if len(closed) != 1 {
		t.Fatalf("Close returned %d windows, want 1", len(closed))
	}
	if closed[0].Count != 1 || closed[0].Start != 0 || closed[0].End != 10 {
		t.Fatalf("window = %+v, want one event in [0,10)", closed[0])
	}
}

func TestAddBuffersLateEvent(t *testing.T) {
	l := newLedger(t, "shard-a")
	if err := l.Advance("shard-a", 100); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	verdict, err := l.Add("shard-a", event("shard-a", 7, 5))
	if err != nil {
		t.Fatalf("late Add failed: %v", err)
	}
	if !verdict.Late || verdict.Accepted {
		t.Fatalf("late verdict = %+v, want late only", verdict)
	}
	buffered := l.Late("shard-a")
	if len(buffered) != 1 || buffered[0].Seq != 7 || buffered[0].Time != 5 {
		t.Fatalf("late buffer = %+v, want the single seq 7 event", buffered)
	}
}

func TestCloseAfterWatermarkPassesDeadline(t *testing.T) {
	l := newLedger(t, "shard-a")
	if _, err := l.Add("shard-a", event("shard-a", 1, 5)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := l.Add("shard-a", event("shard-a", 2, 6)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if err := l.Advance("shard-a", 11); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if closed := l.Close(100); len(closed) != 0 {
		t.Fatalf("Close before the lateness deadline returned %d windows", len(closed))
	}
	if err := l.Advance("shard-a", 13); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	closed := l.Close(100)
	if len(closed) != 1 {
		t.Fatalf("Close returned %d windows, want 1", len(closed))
	}
	window := closed[0]
	if window.ID == "" || window.Shard != "shard-a" || window.Start != 0 || window.End != 10 || window.Count != 2 {
		t.Fatalf("window = %+v, want shard-a [0,10) with two events", window)
	}
	if window.Committed {
		t.Fatal("freshly closed window is marked committed")
	}
}

func TestCommitMarksWindowOnce(t *testing.T) {
	l := newLedger(t, "shard-a")
	if _, err := l.Add("shard-a", event("shard-a", 1, 5)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if err := l.Advance("shard-a", 13); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	closed := l.Close(100)
	if len(closed) != 1 {
		t.Fatalf("Close returned %d windows, want 1", len(closed))
	}
	if err := l.Commit(closed[0].ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := l.Commit(closed[0].ID); !errors.Is(err, impl.ErrWindowCommitted) {
		t.Fatalf("second Commit error = %v, want ErrWindowCommitted", err)
	}
	if err := l.Commit("window-missing"); !errors.Is(err, impl.ErrWindowNotFound) {
		t.Fatalf("missing window error = %v, want ErrWindowNotFound", err)
	}
}

func TestCloseSkipsCommittedWindow(t *testing.T) {
	l := newLedger(t, "shard-a")
	if _, err := l.Add("shard-a", event("shard-a", 1, 5)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if err := l.Advance("shard-a", 13); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	first := l.Close(100)
	if len(first) != 1 {
		t.Fatalf("first Close returned %d windows, want 1", len(first))
	}
	if err := l.Commit(first[0].ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	if _, err := l.Add("shard-a", event("shard-a", 2, 15)); err != nil {
		t.Fatalf("Add for the next window failed: %v", err)
	}
	if err := l.Advance("shard-a", 25); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	second := l.Close(100)
	if len(second) != 1 {
		t.Fatalf("second Close returned %d windows, want only the uncommitted one", len(second))
	}
	if second[0].ID == first[0].ID {
		t.Fatalf("Close returned the committed window %q again", second[0].ID)
	}
	if second[0].Count != 1 || second[0].Start != 10 {
		t.Fatalf("second window = %+v, want [10,20) with one event", second[0])
	}
}

func TestSetLatenessRejectsNegative(t *testing.T) {
	l := newLedger(t, "shard-a")
	if err := l.SetLateness(-1); !errors.Is(err, impl.ErrInvalidLateness) {
		t.Fatalf("negative lateness error = %v, want ErrInvalidLateness", err)
	}
	if err := l.SetLateness(5); err != nil {
		t.Fatalf("valid SetLateness failed: %v", err)
	}
}

func TestLateBufferLimitEnforced(t *testing.T) {
	l := impl.NewWatermarkShardLedger(impl.Config{MaxShards: 2, MaxWindows: 4, MaxLate: 2, Lateness: 2, WindowSize: 10})
	if err := l.RegisterShard("shard-a"); err != nil {
		t.Fatalf("RegisterShard failed: %v", err)
	}
	if err := l.Advance("shard-a", 100); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	for seq := uint64(1); seq <= 2; seq++ {
		if _, err := l.Add("shard-a", event("shard-a", seq, int64(seq))); err != nil {
			t.Fatalf("late Add %d failed: %v", seq, err)
		}
	}
	if _, err := l.Add("shard-a", event("shard-a", 3, 3)); !errors.Is(err, impl.ErrLateLimit) {
		t.Fatalf("overflow late Add error = %v, want ErrLateLimit", err)
	}
	if buffered := l.Late("shard-a"); len(buffered) != 2 {
		t.Fatalf("late buffer length = %d, want 2", len(buffered))
	}
}

func TestSnapshotRestoreRejectsCorrupt(t *testing.T) {
	l := newLedger(t, "shard-a", "shard-b")
	if _, err := l.Add("shard-a", event("shard-a", 1, 5)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := l.Add("shard-b", event("shard-b", 1, 6)); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	for _, id := range []string{"shard-a", "shard-b"} {
		if err := l.Advance(id, 13); err != nil {
			t.Fatalf("Advance(%s) failed: %v", id, err)
		}
	}
	closed := l.Close(100)
	if len(closed) != 2 {
		t.Fatalf("Close returned %d windows, want 2", len(closed))
	}
	if err := l.Commit(closed[0].ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	before := l.Stats()
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewWatermarkShardLedger(ledgerConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := restored.Stats()
	if after.Shards != before.Shards || after.Events != before.Events || after.Committed != before.Committed {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	if after.Watermark != before.Watermark {
		t.Fatalf("restored watermark = %d, want %d", after.Watermark, before.Watermark)
	}

	if err := restored.Restore([]byte("no-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := restored.Stats(); stats.Events != before.Events {
		t.Fatalf("corrupt Restore changed state: %+v", stats)
	}
}
