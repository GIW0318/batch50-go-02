package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-sys2-02"
)

func uidmapLimits() impl.Limits {
	return impl.Limits{MaxTotalPerOwner: 400, MaxSegmentsPerNS: 3, MaxNamespaces: 3}
}

func newUIDNamespace(t *testing.T, a *impl.UidmapRangeAllocator, ns, owner string) {
	t.Helper()
	if err := a.CreateNamespace(ns, owner); err != nil {
		t.Fatalf("CreateNamespace(%q) failed: %v", ns, err)
	}
}

func TestReserveValidatesOwnerAndLength(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())

	if _, err := a.Reserve("  ", 16); !errors.Is(err, impl.ErrBlankOwner) {
		t.Fatalf("blank owner error = %v, want ErrBlankOwner", err)
	}
	if _, err := a.Reserve("alice", 0); !errors.Is(err, impl.ErrBadLength) {
		t.Fatalf("zero length error = %v, want ErrBadLength", err)
	}
	if _, err := a.Reserve("alice", -4); !errors.Is(err, impl.ErrBadLength) {
		t.Fatalf("negative length error = %v, want ErrBadLength", err)
	}
	r, err := a.Reserve("alice", 16)
	if err != nil {
		t.Fatalf("valid Reserve failed: %v", err)
	}
	if r.Start != impl.HostRangeBase || r.Length != 16 {
		t.Fatalf("first reservation = %+v, want base %d length 16", r, impl.HostRangeBase)
	}
}

func TestReserveFirstFitAvoidsOverlap(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())

	first, err := a.Reserve("alice", 100)
	if err != nil {
		t.Fatalf("first Reserve failed: %v", err)
	}
	second, err := a.Reserve("bob", 50)
	if err != nil {
		t.Fatalf("second Reserve failed: %v", err)
	}
	if second.Start < first.Start+first.Length {
		t.Fatalf("second range %+v overlaps first %+v", second, first)
	}
	if second.Length != 50 {
		t.Fatalf("second length = %d, want 50", second.Length)
	}
}

func TestReserveEnforcesOwnerQuota(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(impl.Limits{MaxTotalPerOwner: 120, MaxSegmentsPerNS: 3, MaxNamespaces: 3})

	if _, err := a.Reserve("alice", 100); err != nil {
		t.Fatalf("first Reserve failed: %v", err)
	}
	if _, err := a.Reserve("alice", 40); !errors.Is(err, impl.ErrOwnerQuota) {
		t.Fatalf("over-quota Reserve error = %v, want ErrOwnerQuota", err)
	}
	other, err := a.Reserve("bob", 40)
	if err != nil {
		t.Fatalf("other owner Reserve failed: %v", err)
	}
	if other.Start < impl.HostRangeBase+100 {
		t.Fatalf("other owner range = %+v, must not reuse alice reservation", other)
	}
}

func TestCreateNamespaceRejectsBlankDuplicateAndLimit(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(impl.Limits{MaxTotalPerOwner: 400, MaxSegmentsPerNS: 3, MaxNamespaces: 1})

	if err := a.CreateNamespace("  ", "alice"); !errors.Is(err, impl.ErrBlankNamespace) {
		t.Fatalf("blank namespace error = %v, want ErrBlankNamespace", err)
	}
	if err := a.CreateNamespace("ns-one", "  "); !errors.Is(err, impl.ErrBlankOwner) {
		t.Fatalf("blank owner error = %v, want ErrBlankOwner", err)
	}
	newUIDNamespace(t, a, "ns-one", "alice")
	if err := a.CreateNamespace("ns-one", "alice"); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("duplicate namespace error = %v, want ErrNamespaceExists", err)
	}
	if err := a.CreateNamespace("ns-two", "alice"); !errors.Is(err, impl.ErrNamespaceLimit) {
		t.Fatalf("over-limit namespace error = %v, want ErrNamespaceLimit", err)
	}
}

func TestMapUIDRequiresKnownNamespace(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())

	err := a.MapUID("ns-missing", impl.Range{Start: impl.HostRangeBase, Length: 8}, impl.Range{Start: 0, Length: 8})
	if !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceNotFound", err)
	}
}

func TestMapUIDRequiresReservedHostRange(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	if _, err := a.Reserve("alice", 32); err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}

	err := a.MapUID("ns-one", impl.Range{Start: impl.HostRangeBase + 4000, Length: 8}, impl.Range{Start: 0, Length: 8})
	if !errors.Is(err, impl.ErrHostNotReserved) {
		t.Fatalf("unreserved host range error = %v, want ErrHostNotReserved", err)
	}
}

func TestMapUIDStoresSegmentsAndResolves(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 100)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}

	if err := a.MapUID("ns-one", host, impl.Range{Start: 0, Length: 100}); err != nil {
		t.Fatalf("MapUID failed: %v", err)
	}
	if got, ok := a.Resolve("ns-one", 0); !ok || got != host.Start {
		t.Fatalf("Resolve(0) = %d ok=%v, want %d true", got, ok, host.Start)
	}
	if got, ok := a.Resolve("ns-one", 42); !ok || got != host.Start+42 {
		t.Fatalf("Resolve(42) = %d ok=%v, want %d true", got, ok, host.Start+42)
	}
	if _, ok := a.Resolve("ns-one", 200); ok {
		t.Fatal("Resolve(200) succeeded outside the mapped inner range")
	}
}

func TestMapUIDRejectsInnerOverlap(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 200)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapUID("ns-one", impl.Range{Start: host.Start, Length: 100}, impl.Range{Start: 0, Length: 100}); err != nil {
		t.Fatalf("first MapUID failed: %v", err)
	}

	err = a.MapUID("ns-one",
		impl.Range{Start: host.Start + 100, Length: 100},
		impl.Range{Start: 50, Length: 100})
	if !errors.Is(err, impl.ErrRangeOverlap) {
		t.Fatalf("overlapping inner range error = %v, want ErrRangeOverlap", err)
	}
}

func TestMapUIDHonoursSegmentLimit(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(impl.Limits{MaxTotalPerOwner: 400, MaxSegmentsPerNS: 2, MaxNamespaces: 3})
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 300)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	for i := 0; i < 2; i++ {
		segHost := impl.Range{Start: host.Start + uint32(i*100), Length: 100}
		segInner := impl.Range{Start: uint32(i * 100), Length: 100}
		if err := a.MapUID("ns-one", segHost, segInner); err != nil {
			t.Fatalf("MapUID %d failed: %v", i, err)
		}
	}
	err = a.MapUID("ns-one",
		impl.Range{Start: host.Start + 200, Length: 100},
		impl.Range{Start: 200, Length: 100})
	if !errors.Is(err, impl.ErrSegmentLimit) {
		t.Fatalf("segment limit error = %v, want ErrSegmentLimit", err)
	}
}

func TestFreezeRejectsFurtherWrites(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 100)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapUID("ns-one", host, impl.Range{Start: 0, Length: 100}); err != nil {
		t.Fatalf("MapUID failed: %v", err)
	}
	if err := a.Freeze("ns-one"); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	if err := a.MapGID("ns-one", host, impl.Range{Start: 0, Length: 100}, true); !errors.Is(err, impl.ErrFrozen) {
		t.Fatalf("write after Freeze error = %v, want ErrFrozen", err)
	}
	if err := a.Freeze("ns-missing"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("Freeze missing namespace error = %v, want ErrNamespaceNotFound", err)
	}
}

func TestMapGIDResolvesInnerIDs(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 64)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapGID("ns-one", host, impl.Range{Start: 10, Length: 64}, true); err != nil {
		t.Fatalf("MapGID failed: %v", err)
	}

	got, ok := a.Resolve("ns-one", 10)
	if !ok || got != host.Start {
		t.Fatalf("Resolve(10) = %d ok=%v, want %d true", got, ok, host.Start)
	}
	info, ok := a.Namespace("ns-one")
	if !ok {
		t.Fatal("Namespace(ns-one) not found after MapGID")
	}
	if len(info.GID) != 1 || info.Owner != "alice" {
		t.Fatalf("namespace info = %+v, want one gid segment owned by alice", info)
	}
}

func TestReleaseReclaimsNamespaceSegments(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 200)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapUID("ns-one", impl.Range{Start: host.Start, Length: 100}, impl.Range{Start: 0, Length: 100}); err != nil {
		t.Fatalf("first MapUID failed: %v", err)
	}
	if err := a.MapUID("ns-one", impl.Range{Start: host.Start + 100, Length: 100}, impl.Range{Start: 100, Length: 100}); err != nil {
		t.Fatalf("second MapUID failed: %v", err)
	}

	if released := a.Release("ns-one"); released != 2 {
		t.Fatalf("Release returned %d, want 2", released)
	}
	if _, ok := a.Namespace("ns-one"); ok {
		t.Fatal("released namespace is still visible")
	}
}

func TestReleaseIsIdempotent(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 100)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapUID("ns-one", host, impl.Range{Start: 0, Length: 100}); err != nil {
		t.Fatalf("MapUID failed: %v", err)
	}
	if released := a.Release("ns-one"); released != 1 {
		t.Fatalf("first Release returned %d, want 1", released)
	}
	if released := a.Release("ns-one"); released != 0 {
		t.Fatalf("second Release returned %d, want 0", released)
	}
}

func TestUsageReportsOwnerAndNamespaceTotals(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	host, err := a.Reserve("alice", 128)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.MapUID("ns-one", host, impl.Range{Start: 0, Length: 128}); err != nil {
		t.Fatalf("MapUID failed: %v", err)
	}

	usage := a.Usage("alice")
	if usage.Owner != "alice" || usage.Reserved != 128 || usage.Segments != 1 || usage.Namespaces != 1 {
		t.Fatalf("usage = %+v, want alice/128/1/1", usage)
	}
	empty := a.Usage("nobody")
	if empty.Reserved != 0 || empty.Segments != 0 || empty.Namespaces != 0 {
		t.Fatalf("unknown owner usage = %+v, want zeros", empty)
	}
}

func TestSnapshotRestoreKeepsMappingsAndRejectsCorrupt(t *testing.T) {
	a := impl.NewUidmapRangeAllocator(uidmapLimits())
	newUIDNamespace(t, a, "ns-one", "alice")
	newUIDNamespace(t, a, "ns-two", "bob")
	hostA, err := a.Reserve("alice", 80)
	if err != nil {
		t.Fatalf("Reserve alice failed: %v", err)
	}
	hostB, err := a.Reserve("bob", 40)
	if err != nil {
		t.Fatalf("Reserve bob failed: %v", err)
	}
	if err := a.MapUID("ns-one", hostA, impl.Range{Start: 0, Length: 80}); err != nil {
		t.Fatalf("MapUID alice failed: %v", err)
	}
	if err := a.MapUID("ns-two", hostB, impl.Range{Start: 0, Length: 40}); err != nil {
		t.Fatalf("MapUID bob failed: %v", err)
	}

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	b := impl.NewUidmapRangeAllocator(uidmapLimits())
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got, ok := b.Resolve("ns-one", 7); !ok || got != hostA.Start+7 {
		t.Fatalf("restored Resolve(7) = %d ok=%v, want %d true", got, ok, hostA.Start+7)
	}
	if usage := b.Usage("bob"); usage.Reserved != 40 {
		t.Fatalf("restored bob usage = %+v, want 40 reserved", usage)
	}

	if err := b.Restore([]byte("not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := b.Resolve("ns-two", 3); !ok {
		t.Fatal("corrupt Restore destroyed the valid mapping state")
	}
}
