package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt-03"
)

func queueLimits() impl.Limits {
	return impl.Limits{MaxSize: 256, MaxChain: 8, MaxBatch: 4}
}

func newQueue(t *testing.T, size int) *impl.VirtqueueRingArbiter {
	t.Helper()
	q := impl.NewVirtqueueRingArbiter(queueLimits())
	if err := q.SetSize(size); err != nil {
		t.Fatalf("SetSize(%d) failed: %v", size, err)
	}
	return q
}

func addBuffer(t *testing.T, q *impl.VirtqueueRingArbiter, addr uint64, length int) int {
	t.Helper()
	idx, err := q.AddBuffer(addr, length, 0)
	if err != nil {
		t.Fatalf("AddBuffer(addr=%#x len=%d) failed: %v", addr, length, err)
	}
	return idx
}

func TestSetSizeValidatesPowerOfTwoAndCap(t *testing.T) {
	q := impl.NewVirtqueueRingArbiter(queueLimits())

	for _, bad := range []int{0, 1, 3, 6, 12} {
		if err := q.SetSize(bad); !errors.Is(err, impl.ErrQueueSize) {
			t.Fatalf("SetSize(%d) error = %v, want ErrQueueSize", bad, err)
		}
	}
	if err := q.SetSize(512); !errors.Is(err, impl.ErrQueueSize) {
		t.Fatalf("over cap SetSize error = %v, want ErrQueueSize", err)
	}
	if err := q.SetSize(8); err != nil {
		t.Fatalf("valid SetSize failed: %v", err)
	}
	stats := q.Stats()
	if stats.Size != 8 || stats.Free != 8 {
		t.Fatalf("stats after SetSize = %+v, want size 8 with 8 free", stats)
	}
}

func TestAddBufferAllocatesLowestFreeIndex(t *testing.T) {
	q := newQueue(t, 8)

	first := addBuffer(t, q, 0x1000, 512)
	second := addBuffer(t, q, 0x2000, 256)
	if first != 0 || second != 1 {
		t.Fatalf("descriptor indexes = %d, %d, want 0 and 1", first, second)
	}
	head, err := q.Chain([]int{first, second})
	if err != nil {
		t.Fatalf("Chain failed: %v", err)
	}
	if head != first {
		t.Fatalf("chain head = %d, want the first descriptor %d", head, first)
	}
}

func TestAddBufferReturnsQueueFull(t *testing.T) {
	q := newQueue(t, 2)
	if got := addBuffer(t, q, 0x1000, 64); got != 0 {
		t.Fatalf("first descriptor = %d, want 0", got)
	}
	if got := addBuffer(t, q, 0x2000, 64); got != 1 {
		t.Fatalf("second descriptor = %d, want 1", got)
	}
	if _, err := q.AddBuffer(0x3000, 64, 0); !errors.Is(err, impl.ErrQueueFull) {
		t.Fatalf("third AddBuffer error = %v, want ErrQueueFull", err)
	}
}

func TestChainRejectsDuplicateDescriptors(t *testing.T) {
	q := newQueue(t, 8)
	addBuffer(t, q, 0x1000, 64)
	addBuffer(t, q, 0x2000, 64)

	if _, err := q.Chain([]int{0, 0}); !errors.Is(err, impl.ErrChainCycle) {
		t.Fatalf("duplicate chain error = %v, want ErrChainCycle", err)
	}
	if _, err := q.Chain([]int{1, 0, 1}); !errors.Is(err, impl.ErrChainCycle) {
		t.Fatalf("repeated middle descriptor error = %v, want ErrChainCycle", err)
	}
}

func TestChainRejectsUnknownAndOversized(t *testing.T) {
	q := newQueue(t, 16)
	addBuffer(t, q, 0x1000, 64)

	if _, err := q.Chain([]int{0, 5}); !errors.Is(err, impl.ErrBadDescriptor) {
		t.Fatalf("unknown descriptor error = %v, want ErrBadDescriptor", err)
	}
	for i := 0; i < 9; i++ {
		addBuffer(t, q, uint64(0x2000+i*0x100), 64)
	}
	long := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}
	if _, err := q.Chain(long); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("long chain error = %v, want ErrChainTooLong", err)
	}
}

func TestPublishRejectsUnallocatedHead(t *testing.T) {
	q := newQueue(t, 8)

	if err := q.Publish(0); !errors.Is(err, impl.ErrBadDescriptor) {
		t.Fatalf("publish unallocated error = %v, want ErrBadDescriptor", err)
	}
	if got := q.Available(); len(got) != 0 {
		t.Fatalf("available after rejected publish = %v, want empty", got)
	}
}

func TestPublishRequiresNonZeroLengthInChain(t *testing.T) {
	q := newQueue(t, 8)
	empty := addBuffer(t, q, 0x1000, 0)
	full := addBuffer(t, q, 0x2000, 64)
	if _, err := q.Chain([]int{full, empty}); err != nil {
		t.Fatalf("Chain failed: %v", err)
	}

	if err := q.Publish(full); !errors.Is(err, impl.ErrBadDescriptor) {
		t.Fatalf("publish zero length chain error = %v, want ErrBadDescriptor", err)
	}
	if got := q.Available(); len(got) != 0 {
		t.Fatalf("available after zero length chain = %v, want empty", got)
	}
}

func TestPublishAddsHeadAndRejectsRepublish(t *testing.T) {
	q := newQueue(t, 8)
	idx := addBuffer(t, q, 0x1000, 128)

	if err := q.Publish(idx); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	got := q.Available()
	if len(got) != 1 || got[0] != idx {
		t.Fatalf("available = %v, want [%d]", got, idx)
	}
	if err := q.Publish(idx); !errors.Is(err, impl.ErrAlreadyPublished) {
		t.Fatalf("republish error = %v, want ErrAlreadyPublished", err)
	}
}

func TestAvailablePreservesPublishOrder(t *testing.T) {
	q := newQueue(t, 8)
	first := addBuffer(t, q, 0x1000, 64)
	second := addBuffer(t, q, 0x2000, 64)
	third := addBuffer(t, q, 0x3000, 64)

	for _, head := range []int{third, first, second} {
		if err := q.Publish(head); err != nil {
			t.Fatalf("Publish(%d) failed: %v", head, err)
		}
	}
	got := q.Available()
	want := []int{third, first, second}
	if len(got) != len(want) {
		t.Fatalf("available = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("available = %v, want publish order %v", got, want)
		}
	}
}

func TestConsumeRemovesHeadAndAdvancesUsedIndex(t *testing.T) {
	q := newQueue(t, 8)
	idx := addBuffer(t, q, 0x4000, 256)
	if err := q.Publish(idx); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	before := q.Stats()
	if before.InFlight != 1 || before.Free != 7 {
		t.Fatalf("stats before consume = %+v, want one in flight and seven free", before)
	}

	if err := q.Consume([]int{idx}); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if got := q.UsedIndex(); got != 1 {
		t.Fatalf("UsedIndex = %d, want 1", got)
	}
	if got := q.Available(); len(got) != 0 {
		t.Fatalf("available after consume = %v, want empty", got)
	}
	after := q.Stats()
	if after.InFlight != 0 || after.Free != 8 {
		t.Fatalf("stats after consume = %+v, want nothing in flight", after)
	}
}

func TestConsumeRejectsUnknownHead(t *testing.T) {
	q := newQueue(t, 8)
	addBuffer(t, q, 0x1000, 64)

	if err := q.Consume([]int{3}); !errors.Is(err, impl.ErrUnknownHead) {
		t.Fatalf("unknown head error = %v, want ErrUnknownHead", err)
	}
	if got := q.UsedIndex(); got != 0 {
		t.Fatalf("UsedIndex after rejected consume = %d, want 0", got)
	}
}

func TestConsumeEnforcesBatchLimit(t *testing.T) {
	q := newQueue(t, 16)
	for i := 0; i < 6; i++ {
		idx := addBuffer(t, q, uint64(0x1000+i*0x100), 64)
		if err := q.Publish(idx); err != nil {
			t.Fatalf("Publish(%d) failed: %v", idx, err)
		}
	}

	if err := q.Consume([]int{0, 1, 2, 3, 4}); !errors.Is(err, impl.ErrBadBatch) {
		t.Fatalf("oversized batch error = %v, want ErrBadBatch", err)
	}
	if got := q.UsedIndex(); got != 0 {
		t.Fatalf("UsedIndex after rejected batch = %d, want 0", got)
	}
}

func TestNotificationSuppressesKicks(t *testing.T) {
	q := newQueue(t, 8)
	if err := q.SetNotification(false); err != nil {
		t.Fatalf("SetNotification(false) failed: %v", err)
	}
	if q.Stats().Notifications {
		t.Fatal("stats report notifications enabled after disabling")
	}
	quiet := addBuffer(t, q, 0x1000, 64)
	if err := q.Publish(quiet); err != nil {
		t.Fatalf("Publish while suppressed failed: %v", err)
	}
	if kicks := q.Stats().Kicks; kicks != 0 {
		t.Fatalf("kicks while suppressed = %d, want 0", kicks)
	}

	if err := q.SetNotification(true); err != nil {
		t.Fatalf("SetNotification(true) failed: %v", err)
	}
	loud := addBuffer(t, q, 0x2000, 64)
	if err := q.Publish(loud); err != nil {
		t.Fatalf("Publish while enabled failed: %v", err)
	}
	if kicks := q.Stats().Kicks; kicks != 1 {
		t.Fatalf("kicks while enabled = %d, want 1", kicks)
	}
}

func TestResetClearsRing(t *testing.T) {
	q := newQueue(t, 8)
	idx := addBuffer(t, q, 0x1000, 64)
	if err := q.Publish(idx); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	if err := q.Consume([]int{idx}); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}

	if err := q.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	stats := q.Stats()
	if stats.Size != 8 || stats.Free != 8 || stats.InFlight != 0 || stats.AvailIndex != 0 || stats.UsedIndex != 0 {
		t.Fatalf("stats after Reset = %+v, want a clean size 8 ring", stats)
	}
	if got := q.Available(); len(got) != 0 {
		t.Fatalf("available after Reset = %v, want empty", got)
	}
	if reused := addBuffer(t, q, 0x9000, 64); reused != 0 {
		t.Fatalf("descriptor after Reset = %d, want 0", reused)
	}
}

func TestSnapshotRestoreKeepsRing(t *testing.T) {
	q := newQueue(t, 8)
	first := addBuffer(t, q, 0x1000, 64)
	second := addBuffer(t, q, 0x2000, 128)
	for _, head := range []int{first, second} {
		if err := q.Publish(head); err != nil {
			t.Fatalf("Publish(%d) failed: %v", head, err)
		}
	}
	data, err := q.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewVirtqueueRingArbiter(queueLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	stats := restored.Stats()
	if stats.Size != 8 || stats.AvailIndex != 2 || stats.UsedIndex != 0 || stats.InFlight != 2 {
		t.Fatalf("restored stats = %+v, want size 8 with two published chains", stats)
	}
	got := restored.Available()
	if len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("restored available = %v, want [%d %d]", got, first, second)
	}

	if err := restored.Restore([]byte(`{"size":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if kept := restored.Available(); len(kept) != 2 {
		t.Fatalf("corrupt Restore damaged the ring: %v", kept)
	}
}
