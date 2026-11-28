package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-net-04"
)

var fenceStart = time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)

func fenceConfig() impl.ReassemblyLimits {
	return impl.ReassemblyLimits{
		MaxDatagrams:  8,
		MaxTotalBytes: 256,
		MaxFragments:  16,
		Timeout:       time.Minute,
	}
}

func newFence() *impl.FragmentOverlapFence {
	return impl.NewFragmentOverlapFence(fenceConfig())
}

func payload(n int, fill byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = fill
	}
	return out
}

func TestBeginRejectsBlankDuplicateAndSetsExpiry(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("  ", fenceStart); !errors.Is(err, impl.ErrBlankDatagram) {
		t.Fatalf("blank datagram error = %v, want ErrBlankDatagram", err)
	}
	group, err := fence.Begin("dg-1", fenceStart)
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if group.ID != "dg-1" {
		t.Fatalf("Begin id = %q, want dg-1", group.ID)
	}
	if !group.StartedAt.Equal(fenceStart) {
		t.Fatalf("StartedAt = %v, want %v", group.StartedAt, fenceStart)
	}
	if want := fenceStart.Add(time.Minute); !group.ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt = %v, want %v", group.ExpiresAt, want)
	}
	if _, err := fence.Begin("dg-1", fenceStart); !errors.Is(err, impl.ErrDatagramExists) {
		t.Fatalf("duplicate Begin error = %v, want ErrDatagramExists", err)
	}
}

func TestAddRejectsUnalignedOffset(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	for _, offset := range []int{-8, 4, 15} {
		if _, err := fence.Add("dg-1", offset, true, payload(8, 'a')); !errors.Is(err, impl.ErrOffsetUnaligned) {
			t.Fatalf("offset %d error = %v, want ErrOffsetUnaligned", offset, err)
		}
	}
}

func TestAddRejectsNonFinalLengthNotMultipleOfEight(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	for _, size := range []int{0, 5, 12} {
		if _, err := fence.Add("dg-1", 0, true, payload(size, 'b')); !errors.Is(err, impl.ErrBadFragmentLength) {
			t.Fatalf("size %d error = %v, want ErrBadFragmentLength", size, err)
		}
	}
}

func TestAddRejectsOverlapUnderRejectPolicy(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 8, true, payload(8, 'b')); err != nil {
		t.Fatalf("second fragment failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 4, true, payload(8, 'c')); !errors.Is(err, impl.ErrFragmentOverlap) {
		t.Fatalf("overlap error = %v, want ErrFragmentOverlap", err)
	}
	state, err := fence.Status("dg-1")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if state.Bytes != 16 || state.NextOffset != 16 {
		t.Fatalf("state after overlap = %+v, want bytes=16 next=16", state)
	}
	if stats := fence.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected count = %d, want 1", stats.Rejected)
	}
}

func TestAddFirstWinsCountsUnionBytes(t *testing.T) {
	fence := newFence()
	if err := fence.SetPolicy(impl.OverlapFirstWins); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	if got := fence.Policy(); got != impl.OverlapFirstWins {
		t.Fatalf("Policy = %q, want %q", got, impl.OverlapFirstWins)
	}
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 8, true, payload(8, 'b')); err != nil {
		t.Fatalf("second fragment failed: %v", err)
	}
	state, err := fence.Add("dg-1", 8, true, payload(16, 'c'))
	if err != nil {
		t.Fatalf("overlapping fragment rejected under first wins: %v", err)
	}
	if state.Bytes != 24 || state.NextOffset != 24 || state.Fragments != 3 {
		t.Fatalf("state = %+v, want bytes=24 next=24 fragments=3", state)
	}
}

func TestAddCopiesPayload(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := fence.DeclareTotal("dg-1", 8); err != nil {
		t.Fatalf("DeclareTotal failed: %v", err)
	}
	data := payload(8, 'x')
	if _, err := fence.Add("dg-1", 0, false, data); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	for i := range data {
		data[i] = 'z'
	}
	got, err := fence.Finish("dg-1")
	if err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if !bytes.Equal(got, payload(8, 'x')) {
		t.Fatalf("delivered bytes = %q, want original payload", got)
	}
}

func TestBeginEnforcesDatagramLimit(t *testing.T) {
	fence := impl.NewFragmentOverlapFence(impl.ReassemblyLimits{
		MaxDatagrams:  1,
		MaxTotalBytes: 64,
		MaxFragments:  4,
		Timeout:       time.Minute,
	})
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := fence.Begin("dg-2", fenceStart); !errors.Is(err, impl.ErrDatagramLimit) {
		t.Fatalf("second datagram error = %v, want ErrDatagramLimit", err)
	}
}

func TestAddEnforcesByteAndFragmentLimits(t *testing.T) {
	bytesFence := impl.NewFragmentOverlapFence(impl.ReassemblyLimits{
		MaxDatagrams:  2,
		MaxTotalBytes: 16,
		MaxFragments:  8,
		Timeout:       time.Minute,
	})
	if _, err := bytesFence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := bytesFence.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := bytesFence.Add("dg-1", 8, true, payload(8, 'b')); err != nil {
		t.Fatalf("second fragment failed: %v", err)
	}
	if _, err := bytesFence.Add("dg-1", 16, true, payload(8, 'c')); !errors.Is(err, impl.ErrByteBudget) {
		t.Fatalf("over budget error = %v, want ErrByteBudget", err)
	}
	if stats := bytesFence.Stats(); stats.Bytes != 16 {
		t.Fatalf("bytes after budget rejection = %d, want 16", stats.Bytes)
	}

	fragFence := impl.NewFragmentOverlapFence(impl.ReassemblyLimits{
		MaxDatagrams:  2,
		MaxTotalBytes: 128,
		MaxFragments:  2,
		Timeout:       time.Minute,
	})
	if _, err := fragFence.Begin("dg-2", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := fragFence.Add("dg-2", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := fragFence.Add("dg-2", 8, true, payload(8, 'b')); err != nil {
		t.Fatalf("second fragment failed: %v", err)
	}
	if _, err := fragFence.Add("dg-2", 16, true, payload(8, 'c')); !errors.Is(err, impl.ErrFragmentLimit) {
		t.Fatalf("over fragment limit error = %v, want ErrFragmentLimit", err)
	}
}

func TestFinishRequiresFirstFragment(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 8, false, payload(8, 'a')); err != nil {
		t.Fatalf("tail fragment failed: %v", err)
	}
	if _, err := fence.Finish("dg-1"); !errors.Is(err, impl.ErrFirstFragmentMissing) {
		t.Fatalf("finish without first fragment error = %v, want ErrFirstFragmentMissing", err)
	}
}

func TestFinishRejectsGap(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := fence.DeclareTotal("dg-1", 24); err != nil {
		t.Fatalf("DeclareTotal failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 16, false, payload(8, 'c')); err != nil {
		t.Fatalf("last fragment failed: %v", err)
	}
	if _, err := fence.Finish("dg-1"); !errors.Is(err, impl.ErrIncomplete) {
		t.Fatalf("finish with gap error = %v, want ErrIncomplete", err)
	}
	if _, err := fence.Status("dg-1"); err != nil {
		t.Fatalf("group dropped after gap: %v", err)
	}
}

func TestFinishReturnsPayloadAndRemovesGroup(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := fence.DeclareTotal("dg-1", 16); err != nil {
		t.Fatalf("DeclareTotal failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	if _, err := fence.Add("dg-1", 8, false, payload(8, 'b')); err != nil {
		t.Fatalf("last fragment failed: %v", err)
	}
	got, err := fence.Finish("dg-1")
	if err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	want := append(payload(8, 'a'), payload(8, 'b')...)
	if !bytes.Equal(got, want) {
		t.Fatalf("delivered bytes = %q, want %q", got, want)
	}
	if stats := fence.Stats(); stats.Completed != 1 {
		t.Fatalf("completed count = %d, want 1", stats.Completed)
	}
	if _, err := fence.Finish("dg-1"); !errors.Is(err, impl.ErrUnknownDatagram) {
		t.Fatalf("finish after delivery error = %v, want ErrUnknownDatagram", err)
	}
}

func TestAbortRemovesGroup(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := fence.Abort("dg-1"); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	if _, err := fence.Status("dg-1"); !errors.Is(err, impl.ErrUnknownDatagram) {
		t.Fatalf("status after abort error = %v, want ErrUnknownDatagram", err)
	}
	if stats := fence.Stats(); stats.Dropped != 1 {
		t.Fatalf("dropped count = %d, want 1", stats.Dropped)
	}
	if err := fence.Abort("dg-1"); !errors.Is(err, impl.ErrUnknownDatagram) {
		t.Fatalf("second abort error = %v, want ErrUnknownDatagram", err)
	}
}

func TestSweepExpiresOldestGroups(t *testing.T) {
	fence := newFence()
	if _, err := fence.Begin("dg-old", fenceStart); err != nil {
		t.Fatalf("Begin dg-old failed: %v", err)
	}
	if _, err := fence.Begin("dg-new", fenceStart.Add(30*time.Second)); err != nil {
		t.Fatalf("Begin dg-new failed: %v", err)
	}
	if got := fence.Sweep(fenceStart.Add(61 * time.Second)); got != 1 {
		t.Fatalf("Sweep expired %d groups, want 1", got)
	}
	if _, err := fence.Status("dg-old"); !errors.Is(err, impl.ErrUnknownDatagram) {
		t.Fatalf("expired group still present: %v", err)
	}
	if _, err := fence.Status("dg-new"); err != nil {
		t.Fatalf("unexpired group removed: %v", err)
	}
	if got := fence.Sweep(fenceStart.Add(95 * time.Second)); got != 1 {
		t.Fatalf("second Sweep expired %d groups, want 1", got)
	}
}

func TestConcurrentAddsStayWithinByteBudget(t *testing.T) {
	fence := impl.NewFragmentOverlapFence(impl.ReassemblyLimits{
		MaxDatagrams:  4,
		MaxTotalBytes: 32,
		MaxFragments:  100,
		Timeout:       time.Minute,
	})
	if _, err := fence.Begin("dg-hot", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		accepted int
		overBgt  int
		other    int
	)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := fence.Add("dg-hot", i*8, true, payload(8, 'a'))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, impl.ErrByteBudget):
				overBgt++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if other != 0 {
		t.Fatalf("unexpected add errors: %d", other)
	}
	if accepted != 4 || overBgt != 6 {
		t.Fatalf("accepted=%d overBudget=%d, want accepted=4 overBudget=6", accepted, overBgt)
	}
	if stats := fence.Stats(); stats.Bytes != 32 {
		t.Fatalf("bytes after concurrent adds = %d, want 32", stats.Bytes)
	}
}

func TestSnapshotRestoreAndBadSnapshot(t *testing.T) {
	source := newFence()
	if _, err := source.Begin("dg-1", fenceStart); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := source.DeclareTotal("dg-1", 16); err != nil {
		t.Fatalf("DeclareTotal failed: %v", err)
	}
	if _, err := source.Add("dg-1", 0, true, payload(8, 'a')); err != nil {
		t.Fatalf("first fragment failed: %v", err)
	}
	data, err := source.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	target := impl.NewFragmentOverlapFence(impl.ReassemblyLimits{
		MaxDatagrams:  2,
		MaxTotalBytes: 64,
		MaxFragments:  4,
		Timeout:       2 * time.Minute,
	})
	if err := target.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := target.Status("dg-1")
	if err != nil {
		t.Fatalf("restored Status failed: %v", err)
	}
	if state.Bytes != 8 || state.Fragments != 1 {
		t.Fatalf("restored state = %+v, want bytes=8 fragments=1", state)
	}
	if err := target.Restore([]byte("broken-fragment-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if _, err := target.Status("dg-1"); err != nil {
		t.Fatalf("state destroyed by failed restore: %v", err)
	}

	if _, err := target.Add("dg-1", 8, false, payload(8, 'b')); err != nil {
		t.Fatalf("restored Add failed: %v", err)
	}
	got, err := target.Finish("dg-1")
	if err != nil {
		t.Fatalf("restored Finish failed: %v", err)
	}
	want := append(payload(8, 'a'), payload(8, 'b')...)
	if !bytes.Equal(got, want) {
		t.Fatalf("delivered bytes = %q, want %q", got, want)
	}
}
