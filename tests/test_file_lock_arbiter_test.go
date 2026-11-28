package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-sys-04"
)

const (
	dbPath  = "/data/db/index.log"
	walPath = "/data/db/wal.log"
)

func newArbiter() *impl.FileLockArbiter {
	return impl.NewFileLockArbiter(impl.LockConfig{MaxRangesPerFile: 16, MaxWaitQueue: 8})
}

func mustOpen(t *testing.T, a *impl.FileLockArbiter, owner, path string) impl.Handle {
	t.Helper()
	h, err := a.Open(owner, path)
	if err != nil {
		t.Fatalf("open %s %s: %v", owner, path, err)
	}
	if h == "" {
		t.Fatalf("open %s %s returned empty handle", owner, path)
	}
	return h
}

func mustAcquire(t *testing.T, a *impl.FileLockArbiter, h impl.Handle, start, length int64, mode impl.Mode) impl.Lease {
	t.Helper()
	lease, err := a.Acquire(h, start, length, mode)
	if err != nil {
		t.Fatalf("acquire [%d,%d) mode %d: %v", start, length, mode, err)
	}
	if lease.ID == "" {
		t.Fatalf("acquire returned empty lease id")
	}
	return lease
}

func TestOpenRejectsEmptyOwner(t *testing.T) {
	a := newArbiter()
	if _, err := a.Open("", dbPath); !errors.Is(err, impl.ErrBadOwner) {
		t.Fatalf("want ErrBadOwner, got %v", err)
	}
}

func TestAcquireReturnsSharedLease(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	lease := mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	if lease.Owner != "alice" || lease.Path != dbPath {
		t.Fatalf("unexpected lease identity: %+v", lease)
	}
	if lease.Start != 0 || lease.Length != 10 {
		t.Fatalf("unexpected lease range: %+v", lease)
	}
	if lease.Mode != impl.ModeShared {
		t.Fatalf("want shared mode, got %d", lease.Mode)
	}
}

func TestAcquireRejectsNegativeStart(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	if _, err := a.Acquire(h, -1, 10, impl.ModeShared); !errors.Is(err, impl.ErrBadRange) {
		t.Fatalf("want ErrBadRange, got %v", err)
	}
}

func TestAcquireExclusiveConflictsWithShared(t *testing.T) {
	a := newArbiter()
	first := mustOpen(t, a, "alice", dbPath)
	second := mustOpen(t, a, "bob", dbPath)
	mustAcquire(t, a, first, 0, 10, impl.ModeShared)
	if _, err := a.Acquire(second, 5, 5, impl.ModeExclusive); !errors.Is(err, impl.ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
}

func TestAcquireIsIdempotentForSameOwner(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	first := mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	second, err := a.Acquire(h, 0, 10, impl.ModeShared)
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("want same lease id %s, got %s", first.ID, second.ID)
	}
	if got := len(a.Leases("alice")); got != 1 {
		t.Fatalf("want 1 lease, got %d", got)
	}
}

func TestReleaseFreesRange(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	lease := mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	if err := a.Release(lease.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if got := len(a.Query(dbPath)); got != 0 {
		t.Fatalf("want 0 ranges after release, got %d", got)
	}
}

func TestReleaseUnknownLeaseRejected(t *testing.T) {
	a := newArbiter()
	if err := a.Release("missing-lease"); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("want ErrUnknownLease, got %v", err)
	}
}

func TestUpgradeConflictsWithOtherHolder(t *testing.T) {
	a := newArbiter()
	first := mustOpen(t, a, "alice", dbPath)
	second := mustOpen(t, a, "bob", dbPath)
	lease := mustAcquire(t, a, first, 0, 10, impl.ModeShared)
	mustAcquire(t, a, second, 0, 10, impl.ModeShared)
	if _, err := a.Upgrade(lease.ID); !errors.Is(err, impl.ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
}

func TestUpgradeSucceedsForSoleHolder(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	lease := mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	upgraded, err := a.Upgrade(lease.ID)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if upgraded.Mode != impl.ModeExclusive {
		t.Fatalf("want exclusive mode, got %d", upgraded.Mode)
	}
	ranges := a.Query(dbPath)
	if len(ranges) != 1 || ranges[0].Mode != impl.ModeExclusive {
		t.Fatalf("unexpected ranges after upgrade: %+v", ranges)
	}
}

func TestDowngradeReturnsSharedLease(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	lease := mustAcquire(t, a, h, 0, 10, impl.ModeExclusive)
	downgraded, err := a.Downgrade(lease.ID)
	if err != nil {
		t.Fatalf("downgrade: %v", err)
	}
	if downgraded.Mode != impl.ModeShared {
		t.Fatalf("want shared mode, got %d", downgraded.Mode)
	}
	ranges := a.Query(dbPath)
	if len(ranges) != 1 || ranges[0].Mode != impl.ModeShared {
		t.Fatalf("unexpected ranges after downgrade: %+v", ranges)
	}
}

func TestWaitForBuildsCycle(t *testing.T) {
	a := newArbiter()
	first := mustOpen(t, a, "alice", dbPath)
	second := mustOpen(t, a, "bob", dbPath)
	leaseA := mustAcquire(t, a, first, 0, 10, impl.ModeShared)
	leaseB := mustAcquire(t, a, second, 0, 10, impl.ModeShared)
	if err := a.WaitFor(leaseA.ID, leaseB.ID); err != nil {
		t.Fatalf("wait A on B: %v", err)
	}
	if err := a.WaitFor(leaseB.ID, leaseA.ID); err != nil {
		t.Fatalf("wait B on A: %v", err)
	}
	cycles := a.DetectDeadlock()
	if len(cycles) != 1 {
		t.Fatalf("want 1 cycle, got %d: %v", len(cycles), cycles)
	}
	found := map[string]bool{}
	for _, id := range cycles[0] {
		found[id] = true
	}
	if !found[leaseA.ID] || !found[leaseB.ID] {
		t.Fatalf("cycle %v does not contain both leases", cycles[0])
	}
}

func TestReapReleasesOwnerLeases(t *testing.T) {
	a := newArbiter()
	first := mustOpen(t, a, "alice", dbPath)
	second := mustOpen(t, a, "alice", walPath)
	mustAcquire(t, a, first, 0, 10, impl.ModeShared)
	mustAcquire(t, a, second, 0, 10, impl.ModeShared)
	if got := a.Reap("alice"); got != 2 {
		t.Fatalf("want 2 reaped leases, got %d", got)
	}
	if got := len(a.Query(dbPath)); got != 0 {
		t.Fatalf("want 0 ranges after reap, got %d", got)
	}
	if got := len(a.Leases("alice")); got != 0 {
		t.Fatalf("want 0 leases after reap, got %d", got)
	}
}

func TestQueryMergesAdjacentRanges(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	mustAcquire(t, a, h, 10, 10, impl.ModeShared)
	ranges := a.Query(dbPath)
	if len(ranges) != 1 {
		t.Fatalf("want 1 merged range, got %+v", ranges)
	}
	if ranges[0].Start != 0 || ranges[0].End != 20 {
		t.Fatalf("unexpected merged range: %+v", ranges[0])
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	lease := mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	leases := restored.Leases("alice")
	if len(leases) != 1 {
		t.Fatalf("want 1 restored lease, got %d", len(leases))
	}
	if leases[0].ID != lease.ID {
		t.Fatalf("want restored id %s, got %s", lease.ID, leases[0].ID)
	}
	if got := len(restored.Query(dbPath)); got != 1 {
		t.Fatalf("want 1 restored range, got %d", got)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	a := newArbiter()
	h := mustOpen(t, a, "alice", dbPath)
	mustAcquire(t, a, h, 0, 10, impl.ModeShared)
	if err := a.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if got := len(a.Leases("alice")); got != 1 {
		t.Fatalf("want lease preserved, got %d", got)
	}
}
