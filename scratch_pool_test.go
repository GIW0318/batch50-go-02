package task

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func scratchPool(overcommit int, fallback bool) *HugepagePoolAllocator {
	return NewHugepagePoolAllocator(PoolConfig{
		Nodes: []NodeCapacity{
			{Node: 0, Pages2MB: 10, Pages1GB: 0},
			{Node: 1, Pages2MB: 10, Pages1GB: 1},
		},
		CrossNodeFallback: fallback,
		OvercommitPercent: overcommit,
		ReservationTTL:    5,
	})
}

func TestScratchConcurrentReserveHonoursCapacity(t *testing.T) {
	p := scratchPool(100, true)
	var ok atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := p.Reserve(fmt.Sprintf("r-%d", i), Size2MB, 1, 0); err == nil {
				ok.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if ok.Load() != 20 {
		t.Fatalf("successes=%d, want 20", ok.Load())
	}
	if got := p.NodeFree(0, Size2MB) + p.NodeFree(1, Size2MB); got != 0 {
		t.Fatalf("total free=%d, want 0", got)
	}
}

func TestScratchTimeoutReclaimsOnlyReservations(t *testing.T) {
	p := scratchPool(100, true)
	p.SetNow(100)
	if err := p.Reserve("r1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Allocate("r1", "a1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.Reserve("r2", Size2MB, 3, 0); err != nil {
		t.Fatal(err)
	}
	p.SetNow(106)
	if got := p.NodeFree(0, Size2MB); got != 8 {
		t.Fatalf("free=%d, want 8", got)
	}
	if got := p.AllocStats(); got.Reserved2MB != 0 || got.InUse2MB != 2 {
		t.Fatalf("stats=%+v", got)
	}
}

func TestScratchSnapshotRoundTripAndCorruption(t *testing.T) {
	p := scratchPool(100, true)
	if err := p.Reserve("r1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Allocate("r1", "a1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.Reserve("r2", Size2MB, 3, 1); err != nil {
		t.Fatal(err)
	}
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	before := p.AllocStats()
	free0, free1 := p.NodeFree(0, Size2MB), p.NodeFree(1, Size2MB)
	p2 := scratchPool(100, true)
	if err := p2.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if got := p2.AllocStats(); got != before {
		t.Fatalf("stats=%+v, want %+v", got, before)
	}
	if p2.NodeFree(0, Size2MB) != free0 || p2.NodeFree(1, Size2MB) != free1 {
		t.Fatal("free mismatch after restore")
	}
	if err := p2.Reserve("r3", Size2MB, 1, 0); err != nil {
		t.Fatalf("continue after restore: %v", err)
	}
	bad := append([]byte(nil), snap...)
	bad[len(bad)/2] ^= 0xff
	if err := p2.Restore(bad); !errors.Is(err, ErrBadSnapshot) {
		t.Fatalf("bad restore error=%v", err)
	}
	if p2.NodeFree(0, Size2MB) != free0-1 {
		t.Fatal("failed restore changed state")
	}
}

func TestScratchOneGigabyteNeverUsesTwoMegabytePages(t *testing.T) {
	p := NewHugepagePoolAllocator(PoolConfig{
		Nodes: []NodeCapacity{
			{Node: 0, Pages2MB: 100, Pages1GB: 0},
			{Node: 1, Pages2MB: 0, Pages1GB: 1},
		},
		CrossNodeFallback: true,
		OvercommitPercent: 100,
	})
	if err := p.Reserve("r1", Size1GB, 1, 0); err != nil {
		t.Fatalf("reserve 1GB: %v", err)
	}
	res, err := p.Allocate("r1", "a1", Size1GB, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.CrossNode || res.Node != 1 || res.Size != Size1GB {
		t.Fatalf("result=%+v", res)
	}
	if p.NodeFree(0, Size2MB) != 100 || p.NodeFree(1, Size2MB) != 0 {
		t.Fatal("2MB pool was consumed for 1GB allocation")
	}
}

func TestScratchOvercommitCapAndCancellation(t *testing.T) {
	p := NewHugepagePoolAllocator(PoolConfig{
		Nodes:             []NodeCapacity{{Node: 0, Pages2MB: 4}},
		OvercommitPercent: 150,
	})
	if err := p.Reserve("r1", Size2MB, 5, 0); err != nil {
		t.Fatalf("overcommit reserve: %v", err)
	}
	if got := p.NodeFree(0, Size2MB); got != -1 {
		t.Fatalf("free=%d, want -1", got)
	}
	if err := p.Reserve("r2", Size2MB, 2, 0); !errors.Is(err, ErrOvercommitCap) {
		t.Fatalf("cap error=%v", err)
	}
	if err := p.CancelReservation("r1"); err != nil {
		t.Fatal(err)
	}
	if got := p.NodeFree(0, Size2MB); got != 4 {
		t.Fatalf("free after cancel=%d", got)
	}
	if err := p.SetOvercommit(401); !errors.Is(err, ErrOvercommitCap) {
		t.Fatal(err)
	}
	if err := p.SetOvercommit(99); !errors.Is(err, ErrOvercommitCap) {
		t.Fatal(err)
	}
}

func TestScratchNoFallbackIsAtomic(t *testing.T) {
	p := NewHugepagePoolAllocator(PoolConfig{
		Nodes: []NodeCapacity{
			{Node: 0, Pages2MB: 1},
			{Node: 1, Pages2MB: 4},
		},
		OvercommitPercent: 100,
	})
	err := p.Reserve("r1", Size2MB, 2, 0)
	if !errors.Is(err, ErrNoFreePages) {
		t.Fatalf("error=%v", err)
	}
	if p.NodeFree(0, Size2MB) != 1 || p.NodeFree(1, Size2MB) != 4 || p.AllocStats().Reserved2MB != 0 {
		t.Fatal("failed reserve changed state")
	}
}

func TestScratchOneGigabyteFailsWithoutFallback(t *testing.T) {
	p := NewHugepagePoolAllocator(PoolConfig{
		Nodes: []NodeCapacity{
			{Node: 0, Pages2MB: 100, Pages1GB: 0},
			{Node: 1, Pages2MB: 0, Pages1GB: 1},
		},
		OvercommitPercent: 100,
	})
	if err := p.Reserve("r1", Size1GB, 1, 0); !errors.Is(err, ErrNoFreePages) {
		t.Fatalf("error=%v", err)
	}
	if p.NodeFree(0, Size2MB) != 100 || p.NodeFree(1, Size1GB) != 1 {
		t.Fatal("1GB failure changed another tier")
	}
}

func TestScratchSnapshotConcurrentUseIsRaceFree(t *testing.T) {
	p := scratchPool(100, true)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("r-%d", i)
			if err := p.Reserve(id, Size2MB, 1, 0); err != nil {
				return
			}
			if _, err := p.Allocate(id, "a-"+id, Size2MB, 1, 0); err != nil {
				return
			}
			if err := p.Release("a-" + id); err != nil {
				return
			}
			_, _ = p.Snapshot()
		}(i)
	}
	wg.Wait()
}

func TestScratchAllocateArgumentsMustMatchReservation(t *testing.T) {
	p := scratchPool(100, true)
	if err := p.Reserve("r1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Allocate("r1", "a1", Size2MB, 1, 0); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("mismatch error=%v", err)
	}
	if _, err := p.Allocate("r1", "a1", Size2MB, 2, 0); err != nil {
		t.Fatal(err)
	}
}

func TestScratchZeroAndUnknownInputs(t *testing.T) {
	p := scratchPool(100, true)
	if err := p.Reserve("r1", Size2MB, 0, 0); err == nil {
		t.Fatal("zero pages accepted")
	}
	if err := p.Reserve("r1", HugepageSize(9), 1, 0); !errors.Is(err, ErrUnsupportedSize) {
		t.Fatal("unsupported size accepted")
	}
	if _, err := p.Allocate("missing", "a1", Size2MB, 1, 0); !errors.Is(err, ErrUnknownReservation) {
		t.Fatal("unknown reservation accepted")
	}
}
