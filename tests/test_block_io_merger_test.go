package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt2-05"
)

func request(id, op string, start, sectors, at int64) impl.IORequest {
	return impl.IORequest{
		ID:          id,
		Device:      "nvme0",
		Op:          op,
		StartSector: start,
		Sectors:     sectors,
		Segments:    1,
		ArrivedAt:   at,
	}
}

func merger() *impl.BlockIOMerger {
	return impl.NewBlockIOMerger(impl.MergerConfig{MaxSegments: 3, MaxQueueDepth: 4, AgeThreshold: 50})
}

func TestSubmitRejectsInvalidOp(t *testing.T) {
	m := merger()
	err := m.Submit(request("r1", "flush", 0, 8, 10))
	if !errors.Is(err, impl.ErrInvalidOp) {
		t.Fatalf("invalid op: got %v, want ErrInvalidOp", err)
	}
}

func TestSubmitRejectsZeroSectors(t *testing.T) {
	m := merger()
	err := m.Submit(request("r1", "read", 0, 0, 10))
	if !errors.Is(err, impl.ErrInvalidSectors) {
		t.Fatalf("zero sectors: got %v, want ErrInvalidSectors", err)
	}
}

func TestSubmitRejectsEmptyDevice(t *testing.T) {
	m := merger()
	r := request("r1", "read", 0, 8, 10)
	r.Device = ""
	if err := m.Submit(r); !errors.Is(err, impl.ErrInvalidOp) {
		t.Fatalf("empty device: got %v, want ErrInvalidOp", err)
	}
}

func TestQueueDepthTracksPending(t *testing.T) {
	m := merger()
	if err := m.Submit(request("r1", "read", 0, 8, 10)); err != nil {
		t.Fatalf("Submit r1: %v", err)
	}
	if err := m.Submit(request("r2", "read", 4096, 8, 20)); err != nil {
		t.Fatalf("Submit r2: %v", err)
	}
	if got := m.QueueDepth("nvme0"); got != 2 {
		t.Fatalf("QueueDepth = %d, want 2", got)
	}
	if got := m.QueueDepth("other"); got != 0 {
		t.Fatalf("QueueDepth of idle device = %d, want 0", got)
	}
}

func TestSubmitRejectsWhenFull(t *testing.T) {
	m := impl.NewBlockIOMerger(impl.MergerConfig{MaxSegments: 3, MaxQueueDepth: 2, AgeThreshold: 50})
	if err := m.Submit(request("r1", "read", 0, 8, 10)); err != nil {
		t.Fatalf("Submit r1: %v", err)
	}
	if err := m.Submit(request("r2", "read", 4096, 8, 20)); err != nil {
		t.Fatalf("Submit r2: %v", err)
	}
	if err := m.Submit(request("r3", "read", 8192, 8, 30)); !errors.Is(err, impl.ErrQueueFull) {
		t.Fatalf("third submit: got %v, want ErrQueueFull", err)
	}
	if got := m.QueueDepth("nvme0"); got != 2 {
		t.Fatalf("QueueDepth after rejected submit = %d, want 2", got)
	}
}

func TestMergeAdjacentSameOp(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 8, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	if err := m.Submit(request("w2", "write", 8, 8, 20)); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if got := m.Merge("nvme0"); got != 1 {
		t.Fatalf("Merge count = %d, want 1", got)
	}
	pending := m.Pending("nvme0")
	if len(pending) != 1 {
		t.Fatalf("pending after merge = %d requests, want 1", len(pending))
	}
	if pending[0].Sectors != 16 || pending[0].Segments != 2 || pending[0].StartSector != 0 {
		t.Fatalf("merged request = %+v, want start 0 sectors 16 segments 2", pending[0])
	}
}

func TestMergeOverlappingSameOp(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 16, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	if err := m.Submit(request("w2", "write", 8, 8, 20)); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if got := m.Merge("nvme0"); got != 1 {
		t.Fatalf("Merge count = %d, want 1", got)
	}
	pending := m.Pending("nvme0")
	if len(pending) != 1 || pending[0].Sectors != 16 {
		t.Fatalf("pending after overlap merge = %+v, want one 16 sector request", pending)
	}
}

func TestMergeNonAdjacentKept(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 8, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	if err := m.Submit(request("w2", "write", 16, 8, 20)); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if got := m.Merge("nvme0"); got != 0 {
		t.Fatalf("Merge count = %d, want 0", got)
	}
	if got := len(m.Pending("nvme0")); got != 2 {
		t.Fatalf("pending = %d requests, want 2", got)
	}
}

func TestDispatchRemovesDispatched(t *testing.T) {
	m := merger()
	if err := m.Submit(request("r1", "read", 0, 8, 10)); err != nil {
		t.Fatalf("Submit r1: %v", err)
	}
	if err := m.Submit(request("r2", "read", 4096, 8, 20)); err != nil {
		t.Fatalf("Submit r2: %v", err)
	}
	batch, err := m.Dispatch("nvme0")
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("Dispatch returned %d requests, want 2", len(batch))
	}
	if got := m.QueueDepth("nvme0"); got != 0 {
		t.Fatalf("QueueDepth after dispatch = %d, want 0", got)
	}
}

func TestDispatchOldestFirst(t *testing.T) {
	m := merger()
	if err := m.Submit(request("r30", "read", 0, 8, 30)); err != nil {
		t.Fatalf("Submit r30: %v", err)
	}
	if err := m.Submit(request("r10", "read", 4096, 8, 10)); err != nil {
		t.Fatalf("Submit r10: %v", err)
	}
	if err := m.Submit(request("r20", "read", 8192, 8, 20)); err != nil {
		t.Fatalf("Submit r20: %v", err)
	}
	batch, err := m.Dispatch("nvme0")
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("Dispatch returned %d requests, want 3", len(batch))
	}
	want := []string{"r10", "r20", "r30"}
	for i, id := range want {
		if batch[i].ID != id {
			t.Fatalf("dispatch order = %s, %s, %s; want %v", batch[0].ID, batch[1].ID, batch[2].ID, want)
		}
	}
}

func TestBarrierPreventsMergeAcross(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 8, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	w2 := request("w2", "write", 8, 8, 20)
	w2.Barrier = true
	if err := m.Submit(w2); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if err := m.Submit(request("w3", "write", 16, 8, 30)); err != nil {
		t.Fatalf("Submit w3: %v", err)
	}
	if got := m.Merge("nvme0"); got != 0 {
		t.Fatalf("Merge across barrier = %d, want 0", got)
	}
	if got := len(m.Pending("nvme0")); got != 3 {
		t.Fatalf("pending = %d requests, want 3", got)
	}
}

func TestBarrierPreservesDispatchOrder(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 8, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	w2 := request("w2", "write", 4096, 8, 40)
	w2.Barrier = true
	if err := m.Submit(w2); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if err := m.Submit(request("w3", "write", 8192, 8, 20)); err != nil {
		t.Fatalf("Submit w3: %v", err)
	}
	batch, err := m.Dispatch("nvme0")
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("Dispatch returned %d requests, want 3", len(batch))
	}
	want := []string{"w1", "w2", "w3"}
	for i, id := range want {
		if batch[i].ID != id {
			t.Fatalf("dispatch order = %s, %s, %s; want %v", batch[0].ID, batch[1].ID, batch[2].ID, want)
		}
	}
}

func TestOldestAgeReportsWait(t *testing.T) {
	m := merger()
	if err := m.Submit(request("r1", "read", 0, 8, 100)); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	age, err := m.OldestAge("nvme0", 175)
	if err != nil {
		t.Fatalf("OldestAge: %v", err)
	}
	if age != 75 {
		t.Fatalf("OldestAge = %d, want 75", age)
	}
}

func TestStatsCountMerge(t *testing.T) {
	m := merger()
	if err := m.Submit(request("w1", "write", 0, 8, 10)); err != nil {
		t.Fatalf("Submit w1: %v", err)
	}
	if err := m.Submit(request("w2", "write", 8, 8, 20)); err != nil {
		t.Fatalf("Submit w2: %v", err)
	}
	if got := m.Merge("nvme0"); got != 1 {
		t.Fatalf("Merge count = %d, want 1", got)
	}
	stats := m.Stats()
	if stats.Submitted != 2 || stats.Merged != 1 || stats.QueueDepth != 1 {
		t.Fatalf("stats = %+v, want submitted 2 merged 1 queued 1", stats)
	}
}

func TestSnapshotRestoreQueue(t *testing.T) {
	m := merger()
	if err := m.Submit(request("r1", "read", 0, 8, 10)); err != nil {
		t.Fatalf("Submit r1: %v", err)
	}
	if err := m.Submit(request("r2", "read", 4096, 8, 20)); err != nil {
		t.Fatalf("Submit r2: %v", err)
	}
	snap, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	batch, err := m.Dispatch("nvme0")
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("Dispatch returned %d requests, want 2", len(batch))
	}
	if err := m.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := m.QueueDepth("nvme0"); got != 2 {
		t.Fatalf("QueueDepth after restore = %d, want 2", got)
	}
}
