package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt2-02"
)

func twoNodePool() *impl.HugepagePoolAllocator {
	return impl.NewHugepagePoolAllocator(impl.PoolConfig{
		Nodes: []impl.NodeCapacity{
			{Node: 0, Pages2MB: 4, Pages1GB: 1},
			{Node: 1, Pages2MB: 4, Pages1GB: 1},
		},
		CrossNodeFallback: true,
		OvercommitPercent: 100,
		ReservationTTL:    30,
	})
}

func TestNodeFreeReportsConfiguredPages(t *testing.T) {
	p := twoNodePool()
	if got := p.NodeFree(0, impl.Size2MB); got != 4 {
		t.Fatalf("NodeFree(0, 2MB) = %d, want 4", got)
	}
	if got := p.NodeFree(1, impl.Size1GB); got != 1 {
		t.Fatalf("NodeFree(1, 1GB) = %d, want 1", got)
	}
}

func TestReserveReducesFreePages(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if got := p.NodeFree(0, impl.Size2MB); got != 2 {
		t.Fatalf("NodeFree(0, 2MB) after reserve = %d, want 2", got)
	}
	if got := p.NodeFree(1, impl.Size2MB); got != 4 {
		t.Fatalf("NodeFree(1, 2MB) unaffected = %d, want 4", got)
	}
}

func TestReserveRejectsUnsupportedSize(t *testing.T) {
	p := twoNodePool()
	err := p.Reserve("r1", impl.HugepageSize(9), 1, 0)
	if !errors.Is(err, impl.ErrUnsupportedSize) {
		t.Fatalf("unsupported tier: got %v, want ErrUnsupportedSize", err)
	}
}

func TestReserveRejectsOvercommitCap(t *testing.T) {
	p := impl.NewHugepagePoolAllocator(impl.PoolConfig{
		Nodes:             []impl.NodeCapacity{{Node: 0, Pages2MB: 4}},
		OvercommitPercent: 100,
	})
	err := p.Reserve("r1", impl.Size2MB, 5, 0)
	if !errors.Is(err, impl.ErrOvercommitCap) {
		t.Fatalf("reserve beyond cap: got %v, want ErrOvercommitCap", err)
	}
	if got := p.NodeFree(0, impl.Size2MB); got != 4 {
		t.Fatalf("NodeFree after rejected reserve = %d, want 4", got)
	}
}

func TestAllocateRejectsUnknownReservation(t *testing.T) {
	p := twoNodePool()
	_, err := p.Allocate("missing", "a1", impl.Size2MB, 1, 0)
	if !errors.Is(err, impl.ErrUnknownReservation) {
		t.Fatalf("unknown reservation: got %v, want ErrUnknownReservation", err)
	}
}

func TestAllocateUsesReservedNode(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	res, err := p.Allocate("r1", "a1", impl.Size2MB, 2, 0)
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if res.Node != 0 || res.Pages != 2 || res.CrossNode || res.Size != impl.Size2MB {
		t.Fatalf("alloc = %+v, want node 0 pages 2 local 2MB", res)
	}
	if got := p.NodeFree(0, impl.Size2MB); got != 2 {
		t.Fatalf("NodeFree(0, 2MB) after allocate = %d, want 2", got)
	}
}

func TestAllocateOneGigabytePages(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size1GB, 1, 1); err != nil {
		t.Fatalf("Reserve 1GB: %v", err)
	}
	res, err := p.Allocate("r1", "big", impl.Size1GB, 1, 1)
	if err != nil {
		t.Fatalf("Allocate 1GB: %v", err)
	}
	if res.Size != impl.Size1GB || res.Node != 1 || res.CrossNode {
		t.Fatalf("alloc = %+v, want node 1 local 1GB", res)
	}
	if got := p.AllocStats().InUse1GB; got != 1 {
		t.Fatalf("InUse1GB = %d, want 1", got)
	}
}

func TestAllocateCrossNodeFallback(t *testing.T) {
	p := impl.NewHugepagePoolAllocator(impl.PoolConfig{
		Nodes: []impl.NodeCapacity{
			{Node: 0, Pages2MB: 1},
			{Node: 1, Pages2MB: 4},
		},
		CrossNodeFallback: true,
		OvercommitPercent: 100,
	})
	if err := p.Reserve("r2", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve across nodes: %v", err)
	}
	res, err := p.Allocate("r2", "a2", impl.Size2MB, 2, 0)
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if !res.CrossNode || res.Node != 1 || res.Pages != 2 {
		t.Fatalf("alloc = %+v, want cross node 1 with 2 pages", res)
	}
}

func TestAllocateWithoutFallbackFails(t *testing.T) {
	p := impl.NewHugepagePoolAllocator(impl.PoolConfig{
		Nodes: []impl.NodeCapacity{
			{Node: 0, Pages2MB: 1},
			{Node: 1, Pages2MB: 4},
		},
		CrossNodeFallback: false,
		OvercommitPercent: 100,
	})
	err := p.Reserve("r2", impl.Size2MB, 2, 0)
	if !errors.Is(err, impl.ErrNoFreePages) {
		t.Fatalf("reserve without fallback: got %v, want ErrNoFreePages", err)
	}
	if got := p.NodeFree(0, impl.Size2MB); got != 1 {
		t.Fatalf("NodeFree(0, 2MB) = %d, want 1", got)
	}
}

func TestReleaseReturnsToOriginNode(t *testing.T) {
	p := impl.NewHugepagePoolAllocator(impl.PoolConfig{
		Nodes: []impl.NodeCapacity{
			{Node: 0, Pages2MB: 1},
			{Node: 1, Pages2MB: 4},
		},
		CrossNodeFallback: true,
		OvercommitPercent: 100,
	})
	if err := p.Reserve("r2", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if _, err := p.Allocate("r2", "a2", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if err := p.Release("a2"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if got := p.NodeFree(1, impl.Size2MB); got != 4 {
		t.Fatalf("NodeFree(1, 2MB) after release = %d, want 4", got)
	}
}

func TestReleaseUnknownAllocID(t *testing.T) {
	p := twoNodePool()
	err := p.Release("ghost")
	if !errors.Is(err, impl.ErrUnknownReservation) {
		t.Fatalf("release unknown: got %v, want ErrUnknownReservation", err)
	}
}

func TestDoubleReleaseRejected(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size2MB, 1, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if _, err := p.Allocate("r1", "a1", impl.Size2MB, 1, 0); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if err := p.Release("a1"); err != nil {
		t.Fatalf("first release: %v", err)
	}
	if err := p.Release("a1"); !errors.Is(err, impl.ErrDoubleRelease) {
		t.Fatalf("second release: got %v, want ErrDoubleRelease", err)
	}
}

func TestSetOvercommitRejectsAboveCap(t *testing.T) {
	p := twoNodePool()
	if err := p.SetOvercommit(500); !errors.Is(err, impl.ErrOvercommitCap) {
		t.Fatalf("SetOvercommit(500): got %v, want ErrOvercommitCap", err)
	}
	if err := p.SetOvercommit(150); err != nil {
		t.Fatalf("SetOvercommit(150): %v", err)
	}
	if got := p.AllocStats().OvercommitPercent; got != 150 {
		t.Fatalf("OvercommitPercent = %d, want 150", got)
	}
}

func TestDefragKeepsInUseCount(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if _, err := p.Allocate("r1", "a1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	before := p.AllocStats().InUse2MB
	p.Defrag(0)
	if after := p.AllocStats().InUse2MB; after != before {
		t.Fatalf("InUse2MB changed by defrag: before %d after %d", before, after)
	}
}

func TestSnapshotRestorePoolStats(t *testing.T) {
	p := twoNodePool()
	if err := p.Reserve("r1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if _, err := p.Allocate("r1", "a1", impl.Size2MB, 2, 0); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := p.Release("a1"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if got := p.AllocStats().InUse2MB; got != 0 {
		t.Fatalf("InUse2MB after release = %d, want 0", got)
	}
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := p.AllocStats().InUse2MB; got != 2 {
		t.Fatalf("InUse2MB after restore = %d, want 2", got)
	}
	if got := p.NodeFree(0, impl.Size2MB); got != 2 {
		t.Fatalf("NodeFree(0, 2MB) after restore = %d, want 2", got)
	}
}
