package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt2-04"
)

func linear(name string, start, length int64) impl.TargetSpec {
	return impl.TargetSpec{Name: name, StartSector: start, LengthSectors: length, Kind: "linear"}
}

func newSwapper() *impl.DmTableSwapper {
	return impl.NewDmTableSwapper(impl.DmConfig{DeviceSectors: 2048, AlignmentSectors: 8})
}

func fullTable(t *testing.T, d *impl.DmTableSwapper) {
	t.Helper()
	if err := d.AddTarget(linear("a1", 0, 1024)); err != nil {
		t.Fatalf("AddTarget a1: %v", err)
	}
	if err := d.AddTarget(linear("a2", 1024, 1024)); err != nil {
		t.Fatalf("AddTarget a2: %v", err)
	}
}

func TestAddTargetRejectsDuplicateName(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("dup", 0, 1024)); err != nil {
		t.Fatalf("first add: %v", err)
	}
	err := d.AddTarget(linear("dup", 1024, 1024))
	if !errors.Is(err, impl.ErrDuplicateTarget) {
		t.Fatalf("duplicate target: got %v, want ErrDuplicateTarget", err)
	}
}

func TestAddTargetRejectsMisalignedRange(t *testing.T) {
	d := newSwapper()
	err := d.AddTarget(linear("odd", 3, 1024))
	if !errors.Is(err, impl.ErrMisalignedRange) {
		t.Fatalf("misaligned start: got %v, want ErrMisalignedRange", err)
	}
}

func TestPendingTableKeepsInsertionOrder(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("second", 1024, 1024)); err != nil {
		t.Fatalf("AddTarget second: %v", err)
	}
	if err := d.AddTarget(linear("first", 0, 1024)); err != nil {
		t.Fatalf("AddTarget first: %v", err)
	}
	table := d.PendingTable()
	if len(table) != 2 || table[0].Name != "second" || table[1].Name != "first" {
		t.Fatalf("PendingTable = %+v, want second then first", table)
	}
}

func TestValidateRejectsOverlap(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("lo", 0, 1024)); err != nil {
		t.Fatalf("AddTarget lo: %v", err)
	}
	if err := d.AddTarget(linear("hi", 1000, 1048)); err != nil {
		t.Fatalf("AddTarget hi: %v", err)
	}
	if err := d.Validate(); !errors.Is(err, impl.ErrTargetOverlap) {
		t.Fatalf("Validate overlap: got %v, want ErrTargetOverlap", err)
	}
}

func TestValidateRejectsGap(t *testing.T) {
	d := newSwapper()
	if err := d.AddTarget(linear("lo", 0, 1024)); err != nil {
		t.Fatalf("AddTarget lo: %v", err)
	}
	if err := d.AddTarget(linear("hi", 1032, 1016)); err != nil {
		t.Fatalf("AddTarget hi: %v", err)
	}
	if err := d.Validate(); !errors.Is(err, impl.ErrTargetGap) {
		t.Fatalf("Validate gap: got %v, want ErrTargetGap", err)
	}
}

func TestValidateAcceptsContiguousCoverage(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate contiguous: %v", err)
	}
}

func TestSwapRequiresSuspend(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	_, err := d.Swap()
	if !errors.Is(err, impl.ErrNotSuspended) {
		t.Fatalf("swap without suspend: got %v, want ErrNotSuspended", err)
	}
}

func TestSwapAppliesPendingTable(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	res, err := d.Swap()
	if err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if len(res.Applied) != 2 || len(res.Previous) != 0 {
		t.Fatalf("swap result = %+v, want 2 applied and 0 previous", res)
	}
	if got := d.ActiveTable(); len(got) != 2 || got[0].Name != "a1" {
		t.Fatalf("ActiveTable = %+v, want a1 then a2", got)
	}
	if err := d.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
}

func TestSwapKeepsActiveOnInvalidPending(t *testing.T) {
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
		t.Fatalf("second Swap: got %v, want ErrTargetGap", err)
	}
	table := d.ActiveTable()
	if len(table) != 2 || table[0].Name != "a1" {
		t.Fatalf("ActiveTable changed by failed swap: %+v", table)
	}
}

func TestSuspendTwiceRejected(t *testing.T) {
	d := newSwapper()
	if err := d.Suspend(); err != nil {
		t.Fatalf("first Suspend: %v", err)
	}
	if err := d.Suspend(); !errors.Is(err, impl.ErrAlreadySuspended) {
		t.Fatalf("second Suspend: got %v, want ErrAlreadySuspended", err)
	}
}

func TestResumeRequiresSuspend(t *testing.T) {
	d := newSwapper()
	if err := d.Resume(); !errors.Is(err, impl.ErrNotSuspended) {
		t.Fatalf("resume without suspend: got %v, want ErrNotSuspended", err)
	}
}

func TestRefCountOpenClose(t *testing.T) {
	d := newSwapper()
	if err := d.Open("vm1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := d.Open("vm1"); err != nil {
		t.Fatalf("second Open: %v", err)
	}
	if got := d.RefCount("vm1"); got != 2 {
		t.Fatalf("RefCount = %d, want 2", got)
	}
	if err := d.Close("vm1"); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if got := d.RefCount("vm1"); got != 1 {
		t.Fatalf("RefCount after close = %d, want 1", got)
	}
	if err := d.Close("vm1"); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if got := d.RefCount("vm1"); got != 0 {
		t.Fatalf("RefCount after both closes = %d, want 0", got)
	}
}

func TestCloseUnknownHolder(t *testing.T) {
	d := newSwapper()
	err := d.Close("ghost")
	if !errors.Is(err, impl.ErrUnknownHolder) {
		t.Fatalf("close unknown holder: got %v, want ErrUnknownHolder", err)
	}
}

func TestDestroyRejectsBusy(t *testing.T) {
	d := newSwapper()
	if err := d.Open("vm1"); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := d.Destroy(); !errors.Is(err, impl.ErrDeviceBusy) {
		t.Fatalf("destroy busy: got %v, want ErrDeviceBusy", err)
	}
	if err := d.Close("vm1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := d.Destroy(); err != nil {
		t.Fatalf("destroy idle: %v", err)
	}
}

func TestSnapshotRestoreActiveTable(t *testing.T) {
	d := newSwapper()
	fullTable(t, d)
	if err := d.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("first Swap: %v", err)
	}
	snap, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := d.AddTarget(linear("all", 0, 2048)); err != nil {
		t.Fatalf("AddTarget all: %v", err)
	}
	if _, err := d.Swap(); err != nil {
		t.Fatalf("second Swap: %v", err)
	}
	if got := d.ActiveTable(); len(got) != 1 || got[0].Name != "all" {
		t.Fatalf("ActiveTable after second swap = %+v, want [all]", got)
	}
	if err := d.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	table := d.ActiveTable()
	if len(table) != 2 || table[0].Name != "a1" || table[1].Name != "a2" {
		t.Fatalf("ActiveTable after restore = %+v, want a1 then a2", table)
	}
}
