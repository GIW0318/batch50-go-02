package task

import (
	"bytes"
	"errors"
	"log"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch50-go-sys-virt2-04"
)

func stripe(name string, start, length, chunk int64) impl.TargetSpec {
	return impl.TargetSpec{Name: name, StartSector: start, LengthSectors: length, Kind: "stripe", StripeSectors: chunk}
}

func TestStripeSizeRoundedUpWithWarning(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	d := newSwapper()
	if err := d.AddTarget(stripe("s1", 0, 1024, 7)); err != nil {
		t.Fatalf("AddTarget s1: %v", err)
	}
	pending := d.PendingTable()
	if pending[0].StripeSectors != 8 {
		t.Fatalf("StripeSectors = %d, want rounded 8", pending[0].StripeSectors)
	}
	if !bytes.Contains(buf.Bytes(), []byte("warning")) {
		t.Fatalf("expected rounding warning, got log %q", buf.String())
	}

	if err := d.AddTarget(stripe("s2", 1024, 1024, 16)); err != nil {
		t.Fatalf("AddTarget s2: %v", err)
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate after rounding: %v", err)
	}
}

func TestStripeLengthRoundingFeedsCoverageCheck(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(stripe("s1", 0, 1004, 8)); err != nil {
		t.Fatalf("AddTarget s1: %v", err)
	}
	got := d.PendingTable()[0]
	if got.LengthSectors != 1008 {
		t.Fatalf("LengthSectors = %d, want rounded 1008", got.LengthSectors)
	}
	if err := d.AddTarget(stripe("s2", 1008, 1040, 16)); err != nil {
		t.Fatalf("AddTarget s2: %v", err)
	}
	if got := d.PendingTable()[1]; got.LengthSectors != 1040 {
		t.Fatalf("s2 LengthSectors = %d, want 1040", got.LengthSectors)
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("coverage check must use rounded length: %v", err)
	}
}

func TestMisalignedLengthRejected(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("odd", 0, 7)); !errors.Is(err, impl.ErrMisalignedRange) {
		t.Fatalf("misaligned length: got %v, want ErrMisalignedRange", err)
	}
}

func TestRemoveTargetPreservesOrder(t *testing.T) {
	d := newSwapper()
	for _, name := range []string{"a", "b", "c"} {
		if err := d.AddTarget(linear(name, 0, 8)); err != nil {
			t.Fatalf("AddTarget %s: %v", name, err)
		}
	}
	if err := d.RemoveTarget("b"); err != nil {
		t.Fatalf("RemoveTarget b: %v", err)
	}
	names := []string{d.PendingTable()[0].Name, d.PendingTable()[1].Name}
	if !reflect.DeepEqual(names, []string{"a", "c"}) {
		t.Fatalf("order after remove = %v, want [a c]", names)
	}
	if err := d.RemoveTarget("ghost"); !errors.Is(err, impl.ErrUnknownTarget) {
		t.Fatalf("remove unknown: got %v, want ErrUnknownTarget", err)
	}
}

func TestEmptyTableSwapPausesAndCanSwapBack(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	res, err := d.Swap()
	if err != nil {
		t.Fatalf("Swap full table: %v", err)
	}
	if len(res.Applied) != 2 {
		t.Fatalf("Applied = %d, want 2", len(res.Applied))
	}

	emptyRes, err := d.Swap()
	if err != nil {
		t.Fatalf("Swap empty table: %v", err)
	}
	if len(emptyRes.Applied) != 0 || len(emptyRes.Previous) != 2 {
		t.Fatalf("empty swap result = %+v", emptyRes)
	}
	if got := d.ActiveTable(); len(got) != 0 {
		t.Fatalf("active after empty swap = %+v, want empty", got)
	}
	if err := d.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}

	if err := d.Suspend(); err != nil {
		t.Fatalf("second Suspend: %v", err)
	}
	fullTable(t, d)
	if _, err := d.Swap(); err != nil {
		t.Fatalf("swap back to non-empty table: %v", err)
	}
	if got := d.ActiveTable(); len(got) != 2 {
		t.Fatalf("active after swap back = %+v, want 2 targets", got)
	}
}

func TestFailedSwapDoesNotConsumePending(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("first Swap: %v", err)
	}
	if err := d.AddTarget(linear("broken", 1032, 1016)); err != nil {
		t.Fatalf("AddTarget broken: %v", err)
	}
	if _, err := d.Swap(); !errors.Is(err, impl.ErrTargetGap) {
		t.Fatalf("second Swap: %v", err)
	}
	if got := d.PendingTable(); len(got) != 1 || got[0].Name != "broken" {
		t.Fatalf("pending consumed by failed swap: %+v", got)
	}
}

func TestReturnedTablesAreCopies(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	pending := d.PendingTable()
	pending[0].Name = "hacked"
	if got := d.PendingTable(); got[0].Name != "a1" {
		t.Fatalf("mutating PendingTable copy changed internal state: %+v", got)
	}

	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	active := d.ActiveTable()
	active[0].Name = "hacked"
	if got := d.ActiveTable(); got[0].Name != "a1" {
		t.Fatalf("mutating ActiveTable copy changed internal state: %+v", got)
	}
}

func TestActiveTableSortedAndStable(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("hi", 1024, 1024)); err != nil {
		t.Fatalf("AddTarget hi: %v", err)
	}
	if err := d.AddTarget(linear("lo", 0, 1024)); err != nil {
		t.Fatalf("AddTarget lo: %v", err)
	}
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	first := d.ActiveTable()
	second := d.ActiveTable()
	if first[0].Name != "lo" || first[1].Name != "hi" {
		t.Fatalf("ActiveTable not sorted by start sector: %+v", first)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated ActiveTable reads unstable: %+v vs %+v", first, second)
	}
}

func TestSnapshotRestoresFullState(t *testing.T) {
	d := newSwapper()
	if err := d.Open("h1"); err != nil {
		t.Fatalf("Open h1: %v", err)
	}
	if err := d.Open("h1"); err != nil {
		t.Fatalf("Open h1 again: %v", err)
	}
	if err := d.Open("h2"); err != nil {
		t.Fatalf("Open h2: %v", err)
	}
	fullTable(t, d)
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if err := d.AddTarget(linear("queued", 0, 2048)); err != nil {
		t.Fatalf("AddTarget queued: %v", err)
	}

	snap, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	restored := newSwapper()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := restored.RefCount("h1"); got != 2 {
		t.Fatalf("h1 refcount = %d, want 2", got)
	}
	if got := restored.RefCount("h2"); got != 1 {
		t.Fatalf("h2 refcount = %d, want 1", got)
	}
	if got := restored.ActiveTable(); len(got) != 2 || got[0].Name != "a1" {
		t.Fatalf("restored active = %+v", got)
	}
	if got := restored.PendingTable(); len(got) != 1 || got[0].Name != "queued" {
		t.Fatalf("restored pending = %+v", got)
	}
	if err := restored.Resume(); err != nil {
		t.Fatalf("restored suspended flag missing, Resume: %v", err)
	}
	if err := restored.Resume(); !errors.Is(err, impl.ErrNotSuspended) {
		t.Fatalf("second Resume after restored state: got %v, want ErrNotSuspended", err)
	}
	if err := restored.Suspend(); err != nil {
		t.Fatalf("re-suspend after resume: %v", err)
	}
	if err := restored.Suspend(); !errors.Is(err, impl.ErrAlreadySuspended) {
		t.Fatalf("second Suspend: got %v, want ErrAlreadySuspended", err)
	}
}

func TestRestoreRejectsBadData(t *testing.T) {
	d := newSwapper()
	if err := d.Restore(nil); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("restore nil: got %v, want ErrInvalidSnapshot", err)
	}
	if err := d.Restore([]byte("{not json")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("restore garbage: got %v, want ErrInvalidSnapshot", err)
	}
}

func TestConcurrentSwapSerializesAndNeverExposesHalfTable(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("whole", 0, 2048)); err != nil {
		t.Fatalf("AddTarget: %v", err)
	}
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}

	var readers, swappers sync.WaitGroup
	stop := make(chan struct{})

	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					got := d.ActiveTable()
					valid := len(got) == 0 ||
						(len(got) == 1 && got[0].Name == "whole" &&
							got[0].StartSector == 0 && got[0].LengthSectors == 2048)
					if !valid {
						t.Errorf("reader observed partial table: %+v", got)
						return
					}
				}
			}
		}()
	}

	results := make(chan impl.SwapResult, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		swappers.Add(1)
		go func() {
			defer swappers.Done()
			res, err := d.Swap()
			if err != nil {
				errs <- err
				return
			}
			results <- res
		}()
	}
	swappers.Wait()
	close(errs)
	close(results)
	close(stop)
	readers.Wait()

	for err := range errs {
		t.Fatalf("concurrent Swap: %v", err)
	}

	var applied, previous int
	for res := range results {
		applied += len(res.Applied)
		previous += len(res.Previous)
	}
	if applied != 1 || previous != 1 {
		t.Fatalf("serialized swaps: applied targets=%d previous targets=%d, want 1/1", applied, previous)
	}
}

func TestConcurrentOpenCloseKeepsConsistentRefCount(t *testing.T) {
	d := newSwapper()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if err := d.Open("vm"); err != nil {
					t.Errorf("Open: %v", err)
					return
				}
				if err := d.Close("vm"); err != nil {
					t.Errorf("Close: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := d.RefCount("vm"); got != 0 {
		t.Fatalf("RefCount after balanced concurrent open/close = %d, want 0", got)
	}
	if err := d.Destroy(); err != nil {
		t.Fatalf("Destroy after refs drained: %v", err)
	}
	if err := d.Open("late"); !errors.Is(err, impl.ErrDeviceDestroyed) {
		t.Fatalf("Open after destroy: got %v, want ErrDeviceDestroyed", err)
	}
}

func TestDestroyWaitsForAllHolders(t *testing.T) {
	d := newSwapper()
	if err := d.Open("a"); err != nil {
		t.Fatalf("Open a: %v", err)
	}
	if err := d.Open("b"); err != nil {
		t.Fatalf("Open b: %v", err)
	}
	if err := d.Destroy(); !errors.Is(err, impl.ErrDeviceBusy) {
		t.Fatalf("destroy with two holders: got %v", err)
	}
	if err := d.Close("a"); err != nil {
		t.Fatalf("Close a: %v", err)
	}
	if err := d.Destroy(); !errors.Is(err, impl.ErrDeviceBusy) {
		t.Fatalf("destroy with one holder: got %v", err)
	}
	if err := d.Close("b"); err != nil {
		t.Fatalf("Close b: %v", err)
	}
	if err := d.Destroy(); err != nil {
		t.Fatalf("final destroy: %v", err)
	}
}
