package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-av-02"
)

func ledgerAt(t *testing.T, capacity int) *impl.DpbSlotLedger {
	t.Helper()
	l := impl.NewDpbSlotLedger()
	if err := l.SetCapacity(capacity); err != nil {
		t.Fatalf("SetCapacity(%d) = %v, want nil", capacity, err)
	}
	if err := l.SetReorderDepth(0); err != nil {
		t.Fatalf("SetReorderDepth(0) = %v, want nil", err)
	}
	return l
}

func decodeAt(t *testing.T, l *impl.DpbSlotLedger, frame int, pts int64) impl.Slot {
	t.Helper()
	s, err := l.Decode(impl.Picture{FrameNum: frame, PTS: pts, Data: []byte{byte(frame)}})
	if err != nil {
		t.Fatalf("Decode(frame=%d) = %v, want nil", frame, err)
	}
	return s
}

func TestSetCapacityRejectsInvalid(t *testing.T) {
	l := impl.NewDpbSlotLedger()
	for _, bad := range []int{-1, 0, 17, 64} {
		if err := l.SetCapacity(bad); !errors.Is(err, impl.ErrInvalidCapacity) {
			t.Fatalf("SetCapacity(%d) = %v, want ErrInvalidCapacity", bad, err)
		}
	}
	if err := l.SetCapacity(4); err != nil {
		t.Fatalf("SetCapacity(4) = %v, want nil", err)
	}
	if got := l.Stats().Capacity; got != 4 {
		t.Fatalf("Stats().Capacity = %d, want 4", got)
	}
}

func TestDecodeAssignsLowestFreeSlot(t *testing.T) {
	l := ledgerAt(t, 4)
	first := decodeAt(t, l, 0, 100)
	if first.Index != 0 || first.FrameNum != 0 || first.PTS != 100 {
		t.Fatalf("first slot = %+v, want index 0 frame 0 pts 100", first)
	}
	second := decodeAt(t, l, 1, 200)
	if second.Index != 1 || second.FrameNum != 1 {
		t.Fatalf("second slot = %+v, want index 1 frame 1", second)
	}
	if got := l.Stats().Used; got != 2 {
		t.Fatalf("Stats().Used = %d, want 2", got)
	}
}

func TestDecodeRejectsDuplicateFrameNumber(t *testing.T) {
	l := ledgerAt(t, 4)
	decodeAt(t, l, 0, 100)
	if _, err := l.Decode(impl.Picture{FrameNum: 0, PTS: 150}); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatalf("duplicate Decode = %v, want ErrDuplicateFrame", err)
	}
	if got := l.Stats().Used; got != 1 {
		t.Fatalf("Stats().Used = %d, want 1 after duplicate", got)
	}
}

func TestDecodeCountsGapPlaceholders(t *testing.T) {
	l := ledgerAt(t, 6)
	decodeAt(t, l, 0, 100)
	decodeAt(t, l, 4, 200)
	if got := l.Stats().Placeholders; got != 3 {
		t.Fatalf("Stats().Placeholders = %d, want 3", got)
	}
}

func TestDecodeRejectsWhenNoEvictableSlot(t *testing.T) {
	l := ledgerAt(t, 1)
	decodeAt(t, l, 0, 100)
	if err := l.MarkReference(0, true, 42); err != nil {
		t.Fatalf("MarkReference(0, long-term) = %v, want nil", err)
	}
	if _, err := l.Decode(impl.Picture{FrameNum: 1, PTS: 200}); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("Decode with no evictable slot = %v, want ErrCapacityExceeded", err)
	}
	if got := l.Stats().Used; got != 1 {
		t.Fatalf("Stats().Used = %d, want 1 after rejection", got)
	}
}

func TestDecodeEvictsOldestShortTermReference(t *testing.T) {
	l := ledgerAt(t, 2)
	decodeAt(t, l, 0, 100)
	decodeAt(t, l, 1, 200)
	for slot := 0; slot < 2; slot++ {
		if err := l.MarkReference(slot, false, slot+1); err != nil {
			t.Fatalf("MarkReference(%d, short-term) = %v, want nil", slot, err)
		}
	}
	s := decodeAt(t, l, 2, 300)
	if s.Index != 0 || s.FrameNum != 2 {
		t.Fatalf("evicted slot = %+v, want index 0 reused for frame 2", s)
	}
}

func TestMarkReferenceEnforcesLongTermQuota(t *testing.T) {
	l := ledgerAt(t, 4)
	for frame := 0; frame < 3; frame++ {
		decodeAt(t, l, frame, int64(100*(frame+1)))
	}
	if err := l.MarkReference(0, true, 11); err != nil {
		t.Fatalf("first long-term = %v, want nil", err)
	}
	if err := l.MarkReference(1, true, 12); err != nil {
		t.Fatalf("second long-term = %v, want nil", err)
	}
	if err := l.MarkReference(2, true, 13); !errors.Is(err, impl.ErrLongTermLimit) {
		t.Fatalf("third long-term = %v, want ErrLongTermLimit", err)
	}
	if err := l.MarkReference(9, false, 14); !errors.Is(err, impl.ErrSlotNotFound) {
		t.Fatalf("unknown slot = %v, want ErrSlotNotFound", err)
	}
	if got := l.Stats().LongTerm; got != 2 {
		t.Fatalf("Stats().LongTerm = %d, want 2", got)
	}
}

func TestUnmarkReferenceFreesSlot(t *testing.T) {
	l := ledgerAt(t, 4)
	decodeAt(t, l, 0, 100)
	if err := l.MarkReference(0, false, 7); err != nil {
		t.Fatalf("MarkReference = %v, want nil", err)
	}
	if err := l.UnmarkReference(0); err != nil {
		t.Fatalf("UnmarkReference = %v, want nil", err)
	}
	if got := l.Stats().Used; got != 0 {
		t.Fatalf("Stats().Used = %d, want 0 after unmark", got)
	}
	s := decodeAt(t, l, 1, 200)
	if s.Index != 0 {
		t.Fatalf("reused slot index = %d, want 0", s.Index)
	}
}

func TestBumpOutputsInDisplayOrder(t *testing.T) {
	l := ledgerAt(t, 4)
	decodeAt(t, l, 0, 300)
	decodeAt(t, l, 1, 100)
	decodeAt(t, l, 2, 200)
	out, err := l.Bump()
	if err != nil {
		t.Fatalf("Bump() = %v, want nil", err)
	}
	if len(out) != 3 {
		t.Fatalf("Bump() returned %d slots, want 3", len(out))
	}
	for i, want := range []int64{100, 200, 300} {
		if out[i].PTS != want {
			t.Fatalf("Bump()[%d].PTS = %d, want %d", i, out[i].PTS, want)
		}
	}
}

func TestBumpRespectsReorderDepth(t *testing.T) {
	l := ledgerAt(t, 4)
	if err := l.SetReorderDepth(2); err != nil {
		t.Fatalf("SetReorderDepth(2) = %v, want nil", err)
	}
	decodeAt(t, l, 0, 100)
	decodeAt(t, l, 1, 200)
	decodeAt(t, l, 2, 300)
	out, err := l.Bump()
	if err != nil {
		t.Fatalf("Bump() = %v, want nil", err)
	}
	if len(out) != 1 {
		t.Fatalf("Bump() returned %d slots, want 1", len(out))
	}
	if out[0].PTS != 100 {
		t.Fatalf("Bump()[0].PTS = %d, want 100", out[0].PTS)
	}
	if got := l.Stats().OutputPending; got != 2 {
		t.Fatalf("Stats().OutputPending = %d, want 2", got)
	}
}

func TestFlushDrainsAllPictures(t *testing.T) {
	l := ledgerAt(t, 4)
	decodeAt(t, l, 0, 300)
	decodeAt(t, l, 1, 100)
	decodeAt(t, l, 2, 200)
	out := l.Flush()
	if len(out) != 3 {
		t.Fatalf("Flush() returned %d pictures, want 3", len(out))
	}
	for i, want := range []int64{100, 200, 300} {
		if out[i].PTS != want {
			t.Fatalf("Flush()[%d].PTS = %d, want %d", i, out[i].PTS, want)
		}
	}
	stats := l.Stats()
	if stats.Used != 0 || stats.OutputPending != 0 {
		t.Fatalf("after Flush Used=%d OutputPending=%d, want 0 and 0", stats.Used, stats.OutputPending)
	}
}

func TestIDRClearsAllSlots(t *testing.T) {
	l := ledgerAt(t, 4)
	decodeAt(t, l, 0, 100)
	if err := l.MarkReference(0, true, 5); err != nil {
		t.Fatalf("MarkReference = %v, want nil", err)
	}
	decodeAt(t, l, 1, 200)
	s := decodeAt(t, l, 2, 300)
	if s.Index != 0 || s.FrameNum != 2 {
		t.Fatalf("IDR slot = %+v, want index 0 frame 2", s)
	}
	stats := l.Stats()
	if stats.Used != 1 {
		t.Fatalf("Stats().Used = %d, want 1 after IDR", stats.Used)
	}
	if stats.LongTerm != 0 {
		t.Fatalf("Stats().LongTerm = %d, want 0 after IDR", stats.LongTerm)
	}
}

func TestSetReorderDepthRejectsOutOfRange(t *testing.T) {
	l := impl.NewDpbSlotLedger()
	for _, bad := range []int{-1, 9, 32} {
		if err := l.SetReorderDepth(bad); !errors.Is(err, impl.ErrInvalidReorderDepth) {
			t.Fatalf("SetReorderDepth(%d) = %v, want ErrInvalidReorderDepth", bad, err)
		}
	}
	if err := l.SetReorderDepth(8); err != nil {
		t.Fatalf("SetReorderDepth(8) = %v, want nil", err)
	}
}

func TestSnapshotRestoreKeepsSlots(t *testing.T) {
	l := ledgerAt(t, 4)
	if err := l.SetReorderDepth(2); err != nil {
		t.Fatalf("SetReorderDepth(2) = %v, want nil", err)
	}
	decodeAt(t, l, 0, 100)
	decodeAt(t, l, 1, 200)
	if err := l.MarkReference(0, true, 9); err != nil {
		t.Fatalf("MarkReference = %v, want nil", err)
	}
	snap, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v, want nil", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot() returned no bytes")
	}
	restored := impl.NewDpbSlotLedger()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore() = %v, want nil", err)
	}
	stats := restored.Stats()
	if stats.Capacity != 4 || stats.Used != 2 || stats.LongTerm != 1 || stats.OutputPending != 2 {
		t.Fatalf("restored stats = %+v, want capacity 4 used 2 longterm 1 pending 2", stats)
	}
}

func TestConcurrentReadsSeeCompleteState(t *testing.T) {
	l := ledgerAt(t, 8)
	if err := l.SetReorderDepth(8); err != nil {
		t.Fatalf("SetReorderDepth(8) = %v, want nil", err)
	}
	decodeAt(t, l, 0, 100)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				stats := l.Stats()
				if stats.Capacity != 8 || stats.ReorderDepth != 8 {
					t.Errorf("torn stats read: %+v", stats)
					return
				}
				if len(l.OutputReady()) == 0 {
					t.Errorf("OutputReady() dropped the decoded picture")
					return
				}
			}
		}()
	}
	for frame := 1; frame < 6; frame++ {
		decodeAt(t, l, frame, int64(100*(frame+1)))
	}
	wg.Wait()
	if got := l.Stats().Used; got != 6 {
		t.Fatalf("Stats().Used = %d, want 6", got)
	}
}
