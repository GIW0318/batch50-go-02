package task

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-render-01"
)

func flatTriangle(x, z float64) (impl.Vec3, impl.Vec3, impl.Vec3) {
	return impl.Vec3{X: x - 1, Y: -1, Z: z},
		impl.Vec3{X: x + 1, Y: -1, Z: z},
		impl.Vec3{X: x, Y: 1, Z: z}
}

func addFlat(t *testing.T, s *impl.BvhBuildScheduler, id string, x, z float64) {
	t.Helper()
	v0, v1, v2 := flatTriangle(x, z)
	if err := s.AddTriangle(id, v0, v1, v2); err != nil {
		t.Fatalf("AddTriangle(%q) failed: %v", id, err)
	}
}

func twoTriFixture(t *testing.T) *impl.BvhBuildScheduler {
	t.Helper()
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 64, MaxTriangles: 100})
	addFlat(t, s, "near", 0, 0)
	addFlat(t, s, "far", 0, -3)
	if _, err := s.Build(); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	return s
}

func TestAddTriangleValidatesInputAndLimit(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 32, MaxTriangles: 2})
	v0, v1, v2 := flatTriangle(0, 0)

	if err := s.AddTriangle("  ", v0, v1, v2); !errors.Is(err, impl.ErrBlankTriangleID) {
		t.Fatalf("blank id error = %v, want ErrBlankTriangleID", err)
	}
	bad := impl.Vec3{X: math.NaN(), Y: 0, Z: 0}
	if err := s.AddTriangle("nan", bad, v1, v2); !errors.Is(err, impl.ErrInvalidGeometry) {
		t.Fatalf("nan geometry error = %v, want ErrInvalidGeometry", err)
	}
	if err := s.AddTriangle("a", v0, v1, v2); err != nil {
		t.Fatalf("first AddTriangle failed: %v", err)
	}
	if err := s.AddTriangle("a", v0, v1, v2); !errors.Is(err, impl.ErrDuplicateTriangle) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateTriangle", err)
	}
	if err := s.AddTriangle("b", v0, v1, v2); err != nil {
		t.Fatalf("second AddTriangle failed: %v", err)
	}
	if err := s.AddTriangle("c", v0, v1, v2); !errors.Is(err, impl.ErrTriangleLimit) {
		t.Fatalf("over limit error = %v, want ErrTriangleLimit", err)
	}
	if _, err := s.Build(); err != nil {
		t.Fatalf("Build after limit rejection failed: %v", err)
	}
	if got := s.Stats().Triangles; got != 2 {
		t.Fatalf("triangle count = %d, want 2", got)
	}
}

func TestBuildRejectsEmptyScene(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 4, NodeBudget: 16, MaxTriangles: 10})
	if _, err := s.Build(); !errors.Is(err, impl.ErrEmptyScene) {
		t.Fatalf("empty Build error = %v, want ErrEmptyScene", err)
	}
	if got := s.Stats().Nodes; got != 0 {
		t.Fatalf("nodes after failed build = %d, want 0", got)
	}
}

func TestSetLeafSizeValidatesRange(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 64, MaxTriangles: 10})
	if err := s.SetLeafSize(0); !errors.Is(err, impl.ErrInvalidLeafSize) {
		t.Fatalf("zero leaf size error = %v, want ErrInvalidLeafSize", err)
	}
	if err := s.SetLeafSize(65); !errors.Is(err, impl.ErrInvalidLeafSize) {
		t.Fatalf("oversize leaf size error = %v, want ErrInvalidLeafSize", err)
	}
	if err := s.SetLeafSize(4); err != nil {
		t.Fatalf("valid SetLeafSize failed: %v", err)
	}
	addFlat(t, s, "one", 0, 0)
	addFlat(t, s, "two", 4, 0)
	stats, err := s.Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.LeafCapacity != 4 {
		t.Fatalf("leaf capacity = %d, want 4", stats.LeafCapacity)
	}
}

func TestBuildReportsLeafCapacityAndStats(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 8, NodeBudget: 4096, MaxTriangles: 400})
	for i := 0; i < 300; i++ {
		addFlat(t, s, "tri-"+ith(i), float64(i%20)*3, float64(i/20)*3)
	}
	stats, err := s.Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if stats.Triangles != 300 {
		t.Fatalf("triangles = %d, want 300", stats.Triangles)
	}
	if stats.Leaves <= 0 || stats.Nodes < stats.Leaves {
		t.Fatalf("node accounting = %+v, want nodes >= leaves > 0", stats)
	}
	if stats.MaxLeafTriangles > 8 {
		t.Fatalf("max leaf triangles = %d, want <= 8", stats.MaxLeafTriangles)
	}
	if stats.MaxDepth < 1 {
		t.Fatalf("max depth = %d, want >= 1", stats.MaxDepth)
	}
}

func TestQueryRayReturnsHitsSortedByDistance(t *testing.T) {
	s := twoTriFixture(t)
	hits := s.QueryRay(impl.Vec3{X: 0, Y: 0, Z: 1}, impl.Vec3{X: 0, Y: 0, Z: -1}, 10)
	if len(hits) != 2 {
		t.Fatalf("hit count = %d, want 2 (%+v)", len(hits), hits)
	}
	if hits[0].ID != "near" || hits[1].ID != "far" {
		t.Fatalf("hit order = %q,%q, want near,far", hits[0].ID, hits[1].ID)
	}
	if math.Abs(hits[0].T-1) > 1e-9 || math.Abs(hits[1].T-4) > 1e-9 {
		t.Fatalf("hit distances = %v,%v, want 1,4", hits[0].T, hits[1].T)
	}
}

func TestQueryRayHonoursMaxT(t *testing.T) {
	s := twoTriFixture(t)
	hits := s.QueryRay(impl.Vec3{X: 0, Y: 0, Z: 1}, impl.Vec3{X: 0, Y: 0, Z: -1}, 2)
	if len(hits) != 1 || hits[0].ID != "near" {
		t.Fatalf("maxT=2 hits = %+v, want only near", hits)
	}
	empty := s.QueryRay(impl.Vec3{X: 0, Y: 0, Z: 1}, impl.Vec3{X: 0, Y: 0, Z: -1}, 0.5)
	if len(empty) != 0 {
		t.Fatalf("maxT=0.5 hits = %+v, want none", empty)
	}
}

func TestQueryBoxReturnsSortedIDs(t *testing.T) {
	s := twoTriFixture(t)
	all := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -10, Y: -10, Z: -10}, Max: impl.Vec3{X: 10, Y: 10, Z: 10}})
	if !reflect.DeepEqual(all, []string{"far", "near"}) {
		t.Fatalf("box ids = %v, want [far near]", all)
	}
	narrow := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -2, Y: -2, Z: -4}, Max: impl.Vec3{X: 2, Y: 2, Z: -2}})
	if len(narrow) != 1 || narrow[0] != "far" {
		t.Fatalf("narrow box ids = %v, want [far]", narrow)
	}
	miss := s.QueryBox(impl.AABB{Min: impl.Vec3{X: 100, Y: 100, Z: 100}, Max: impl.Vec3{X: 101, Y: 101, Z: 101}})
	if len(miss) != 0 {
		t.Fatalf("offset box ids = %v, want none", miss)
	}
}

func TestInvalidateHidesTriangleFromQueries(t *testing.T) {
	s := twoTriFixture(t)
	if err := s.Invalidate("far"); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	all := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -10, Y: -10, Z: -10}, Max: impl.Vec3{X: 10, Y: 10, Z: 10}})
	if !reflect.DeepEqual(all, []string{"near"}) {
		t.Fatalf("box ids after invalidate = %v, want [near]", all)
	}
	hits := s.QueryRay(impl.Vec3{X: 0, Y: 0, Z: 1}, impl.Vec3{X: 0, Y: 0, Z: -1}, 10)
	if len(hits) != 1 || hits[0].ID != "near" {
		t.Fatalf("hits after invalidate = %+v, want only near", hits)
	}
	if err := s.Invalidate("far"); err != nil {
		t.Fatalf("repeated Invalidate must be idempotent, got %v", err)
	}
	if err := s.Invalidate("ghost"); !errors.Is(err, impl.ErrUnknownTriangle) {
		t.Fatalf("unknown invalidate error = %v, want ErrUnknownTriangle", err)
	}
}

func TestRefitUpdatesMovedTriangle(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 64, MaxTriangles: 10})
	addFlat(t, s, "mover", 0, 0)
	v0, v1, v2 := flatTriangle(40, 0)
	if err := s.AddTriangle("anchor", v0, v1, v2); err != nil {
		t.Fatalf("AddTriangle(anchor) failed: %v", err)
	}
	if _, err := s.Build(); err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	nv0, nv1, nv2 := flatTriangle(50, 0)
	if err := s.UpdateTriangle("mover", nv0, nv1, nv2); err != nil {
		t.Fatalf("UpdateTriangle failed: %v", err)
	}
	if err := s.Refit([]string{"mover"}); err != nil {
		t.Fatalf("Refit failed: %v", err)
	}
	near := s.QueryBox(impl.AABB{Min: impl.Vec3{X: 48, Y: -3, Z: -2}, Max: impl.Vec3{X: 52, Y: 3, Z: 2}})
	if len(near) != 1 || near[0] != "mover" {
		t.Fatalf("refit box at new position = %v, want [mover]", near)
	}
	old := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -2, Y: -3, Z: -2}, Max: impl.Vec3{X: 2, Y: 3, Z: 2}})
	if len(old) != 0 {
		t.Fatalf("refit box at old position = %v, want none", old)
	}
	if err := s.Refit([]string{"ghost"}); !errors.Is(err, impl.ErrUnknownTriangle) {
		t.Fatalf("refit unknown error = %v, want ErrUnknownTriangle", err)
	}
}

func TestNodeBudgetRaisesLeafCapacity(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 1, NodeBudget: 3, MaxTriangles: 300})
	for i := 0; i < 120; i++ {
		addFlat(t, s, "dense-"+ith(i), float64(i%12)*4, float64(i/12)*4)
	}
	stats, err := s.Build()
	if err != nil {
		t.Fatalf("Build under tight budget failed: %v", err)
	}
	if stats.Nodes > 3 {
		t.Fatalf("nodes = %d, want <= 3 node budget", stats.Nodes)
	}
	all := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -100, Y: -100, Z: -100}, Max: impl.Vec3{X: 100, Y: 100, Z: 100}})
	if len(all) != 120 {
		t.Fatalf("box result size = %d, want 120", len(all))
	}
}

func TestNodeOrderDeterministicAcrossInsertionOrder(t *testing.T) {
	forward := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 128, MaxTriangles: 64})
	reverse := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 128, MaxTriangles: 64})
	ids := make([]string, 0, 16)
	for i := 0; i < 16; i++ {
		ids = append(ids, "stable-"+ith(i))
	}
	for i := 0; i < 16; i++ {
		addFlat(t, forward, ids[i], float64(i%4)*5, float64(i/4)*5)
	}
	for i := 15; i >= 0; i-- {
		addFlat(t, reverse, ids[i], float64(i%4)*5, float64(i/4)*5)
	}
	if _, err := forward.Build(); err != nil {
		t.Fatalf("forward Build failed: %v", err)
	}
	if _, err := reverse.Build(); err != nil {
		t.Fatalf("reverse Build failed: %v", err)
	}
	first := forward.NodeOrder()
	second := reverse.NodeOrder()
	if len(first) == 0 {
		t.Fatal("NodeOrder returned no entries")
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("node order differs: %v vs %v", first, second)
	}
	box := impl.AABB{Min: impl.Vec3{X: -50, Y: -50, Z: -50}, Max: impl.Vec3{X: 50, Y: 50, Z: 50}}
	if !reflect.DeepEqual(forward.QueryBox(box), reverse.QueryBox(box)) {
		t.Fatal("query results depend on insertion order")
	}
}

func TestConcurrentAddTriangleKeepsAllGeometry(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 4, NodeBudget: 1024, MaxTriangles: 128})
	const workers = 64
	var mu sync.Mutex
	errs := make([]error, 0, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v0, v1, v2 := flatTriangle(float64(i%8)*3, float64(i/8)*3)
			if err := s.AddTriangle("worker-"+ith(i), v0, v1, v2); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent AddTriangle errors = %v", errs)
	}
	if _, err := s.Build(); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	all := s.QueryBox(impl.AABB{Min: impl.Vec3{X: -100, Y: -100, Z: -100}, Max: impl.Vec3{X: 100, Y: 100, Z: 100}})
	if len(all) != workers {
		t.Fatalf("box result size = %d, want %d", len(all), workers)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := twoTriFixture(t)
	if err := s.Invalidate("far"); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 64, MaxTriangles: 100})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(s.NodeOrder(), restored.NodeOrder()) {
		t.Fatalf("node order changed after restore: %v vs %v", s.NodeOrder(), restored.NodeOrder())
	}
	box := impl.AABB{Min: impl.Vec3{X: -10, Y: -10, Z: -10}, Max: impl.Vec3{X: 10, Y: 10, Z: 10}}
	if !reflect.DeepEqual(s.QueryBox(box), restored.QueryBox(box)) {
		t.Fatalf("query changed after restore")
	}
	if s.Stats() != restored.Stats() {
		t.Fatalf("stats changed after restore: %+v vs %+v", s.Stats(), restored.Stats())
	}
}

func TestRestoreRejectsCorruptPayload(t *testing.T) {
	s := twoTriFixture(t)
	if err := s.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	hits := s.QueryRay(impl.Vec3{X: 0, Y: 0, Z: 1}, impl.Vec3{X: 0, Y: 0, Z: -1}, 10)
	if len(hits) != 2 {
		t.Fatalf("state after corrupt Restore lost: hits = %+v", hits)
	}
}

func TestStatsReflectsInvalidatedCount(t *testing.T) {
	s := impl.NewBvhBuildScheduler(impl.SchedulerConfig{LeafSize: 2, NodeBudget: 64, MaxTriangles: 10})
	addFlat(t, s, "keep", 0, 0)
	addFlat(t, s, "drop-a", 6, 0)
	addFlat(t, s, "drop-b", 12, 0)
	if _, err := s.Build(); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if err := s.Invalidate("drop-a"); err != nil {
		t.Fatalf("Invalidate(drop-a) failed: %v", err)
	}
	if err := s.Invalidate("drop-b"); err != nil {
		t.Fatalf("Invalidate(drop-b) failed: %v", err)
	}
	stats := s.Stats()
	if stats.Triangles != 3 || stats.Invalidated != 2 {
		t.Fatalf("stats = %+v, want 3 triangles and 2 invalidated", stats)
	}
	box := impl.AABB{Min: impl.Vec3{X: -20, Y: -20, Z: -20}, Max: impl.Vec3{X: 20, Y: 20, Z: 20}}
	ids := s.QueryBox(box)
	if !reflect.DeepEqual(ids, []string{"keep"}) {
		t.Fatalf("box ids = %v, want [keep]", ids)
	}
}

func ith(i int) string {
	return fmt.Sprintf("%d", i)
}
