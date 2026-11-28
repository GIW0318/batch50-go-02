package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-av2-05"
)

func snapConfig() impl.SnapConfig {
	return impl.SnapConfig{
		GridMs:         100,
		TolerancePx:    4,
		BaseMsPerPixel: 10,
	}
}

func mustResolver(t *testing.T, cfg impl.SnapConfig) *impl.TimelineSnapResolver {
	t.Helper()
	r, err := impl.NewTimelineSnapResolver(cfg)
	if err != nil {
		t.Fatalf("NewTimelineSnapResolver error = %v, want nil", err)
	}
	if r == nil {
		t.Fatal("NewTimelineSnapResolver returned nil resolver")
	}
	return r
}

func addMarker(t *testing.T, r *impl.TimelineSnapResolver, id string, atMs int64, kind string, priority int) {
	t.Helper()
	if err := r.AddMarker(id, atMs, kind, priority); err != nil {
		t.Fatalf("AddMarker(%s) error = %v", id, err)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	cases := []impl.SnapConfig{
		{GridMs: 0, TolerancePx: 4, BaseMsPerPixel: 10},
		{GridMs: 100, TolerancePx: 0, BaseMsPerPixel: 10},
		{GridMs: 100, TolerancePx: 4, BaseMsPerPixel: 0},
	}
	for i, cfg := range cases {
		if _, err := impl.NewTimelineSnapResolver(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
}

func TestSetGridRejectsNonPositive(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.SetGrid(0); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("SetGrid(0) error = %v, want ErrInvalidGrid", err)
	}
	if err := r.SetGrid(-25); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("SetGrid(-25) error = %v, want ErrInvalidGrid", err)
	}
}

func TestSetToleranceRejectsNonPositive(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.SetTolerance(0); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("SetTolerance(0) error = %v, want ErrInvalidTolerance", err)
	}
	if err := r.SetTolerance(-1.5); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("SetTolerance(-1.5) error = %v, want ErrInvalidTolerance", err)
	}
}

func TestSetZoomRejectsNonPositive(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.SetZoom(0); !errors.Is(err, impl.ErrInvalidZoom) {
		t.Fatalf("SetZoom(0) error = %v, want ErrInvalidZoom", err)
	}
	if err := r.SetZoom(-2); !errors.Is(err, impl.ErrInvalidZoom) {
		t.Fatalf("SetZoom(-2) error = %v, want ErrInvalidZoom", err)
	}
}

func TestAddMarkerRejectsInvalidFields(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.AddMarker("  ", 100, impl.KindMarker, 1); !errors.Is(err, impl.ErrInvalidMarker) {
		t.Fatalf("blank marker id error = %v, want ErrInvalidMarker", err)
	}
	if err := r.AddMarker("beat", 100, "beat", 1); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidKind", err)
	}
	if err := r.AddMarker("neg", -1, impl.KindMarker, 1); !errors.Is(err, impl.ErrNegativeTime) {
		t.Fatalf("negative position error = %v, want ErrNegativeTime", err)
	}
	addMarker(t, r, "dup", 100, impl.KindMarker, 1)
	if err := r.AddMarker("dup", 200, impl.KindEdge, 1); !errors.Is(err, impl.ErrDuplicateMarker) {
		t.Fatalf("duplicate marker error = %v, want ErrDuplicateMarker", err)
	}
}

func TestRemoveMarkerRejectsUnknown(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.RemoveMarker("ghost"); !errors.Is(err, impl.ErrMarkerNotFound) {
		t.Fatalf("unknown RemoveMarker error = %v, want ErrMarkerNotFound", err)
	}
	addMarker(t, r, "cut", 100, impl.KindEdge, 5)
	if err := r.RemoveMarker("cut"); err != nil {
		t.Fatalf("RemoveMarker error = %v", err)
	}
	result, err := r.Snap(103)
	if err != nil {
		t.Fatalf("Snap after removal error = %v", err)
	}
	if result.Kind != impl.KindGrid || result.TargetID != "grid" {
		t.Fatalf("snap after removal = %+v, want grid target", result)
	}
}

func TestSnapPrefersHigherPriority(t *testing.T) {
	r := mustResolver(t, snapConfig())
	addMarker(t, r, "high", 130, impl.KindMarker, 3)

	result, err := r.Snap(103)
	if err != nil {
		t.Fatalf("Snap error = %v", err)
	}
	if !result.Snapped {
		t.Fatal("Snapped = false, want true")
	}
	if result.TargetID != "high" || result.Kind != impl.KindMarker {
		t.Fatalf("target = %s/%s, want high/marker", result.TargetID, result.Kind)
	}
	if result.AtMs != 130 || result.DeltaMs != 27 {
		t.Fatalf("target position = %d delta = %d, want 130/27", result.AtMs, result.DeltaMs)
	}

	second := mustResolver(t, snapConfig())
	addMarker(t, second, "near", 100, impl.KindMarker, 1)
	addMarker(t, second, "far", 140, impl.KindMarker, 1)
	closest, err := second.Snap(110)
	if err != nil {
		t.Fatalf("Snap same priority error = %v", err)
	}
	if closest.TargetID != "near" || closest.AtMs != 100 {
		t.Fatalf("same priority target = %+v, want near at 100", closest)
	}
}

func TestSnapFallsBackToGrid(t *testing.T) {
	cfg := snapConfig()
	cfg.GridMs = 50
	r := mustResolver(t, cfg)

	result, err := r.Snap(61)
	if err != nil {
		t.Fatalf("Snap error = %v", err)
	}
	if !result.Snapped {
		t.Fatal("Snapped = false, want grid snap")
	}
	if result.Kind != impl.KindGrid || result.TargetID != "grid" {
		t.Fatalf("target = %s/%s, want grid/grid", result.Kind, result.TargetID)
	}
	if result.AtMs != 50 || result.DeltaMs != -11 {
		t.Fatalf("grid position = %d delta = %d, want 50/-11", result.AtMs, result.DeltaMs)
	}
}

func TestSnapNotSnappedWhenFar(t *testing.T) {
	r := mustResolver(t, snapConfig())

	result, err := r.Snap(45)
	if err != nil {
		t.Fatalf("Snap error = %v", err)
	}
	if result.Snapped {
		t.Fatalf("Snapped = true at %d, want false outside tolerance", result.AtMs)
	}
	if result.AtMs != 45 {
		t.Fatalf("unsnapped position = %d, want the reference 45", result.AtMs)
	}
}

func TestSetZoomShrinksTolerance(t *testing.T) {
	r := mustResolver(t, snapConfig())

	wide, err := r.Snap(120)
	if err != nil {
		t.Fatalf("Snap at zoom one error = %v", err)
	}
	if !wide.Snapped || wide.AtMs != 100 {
		t.Fatalf("wide tolerance snap = %+v, want snapped to 100", wide)
	}

	if err := r.SetZoom(4); err != nil {
		t.Fatalf("SetZoom(4) error = %v", err)
	}
	narrow, err := r.Snap(120)
	if err != nil {
		t.Fatalf("Snap at zoom four error = %v", err)
	}
	if narrow.Snapped {
		t.Fatalf("narrow tolerance snap = %+v, want unsnapped", narrow)
	}
}

func TestMoveIsIdempotent(t *testing.T) {
	cfg := snapConfig()
	cfg.GridMs = 50
	r := mustResolver(t, cfg)

	first, err := r.Move("clip-a", 97)
	if err != nil {
		t.Fatalf("Move error = %v", err)
	}
	if !first.Snapped || first.AtMs != 100 {
		t.Fatalf("move result = %+v, want snapped to 100", first)
	}
	second, err := r.Move("clip-a", 97)
	if err != nil {
		t.Fatalf("repeat Move error = %v", err)
	}
	if second.AtMs != first.AtMs || second.DeltaMs != first.DeltaMs {
		t.Fatalf("repeat move = %+v, want same as %+v", second, first)
	}
	position, ok := r.Position("clip-a")
	if !ok {
		t.Fatal("Position(clip-a) not found after Move")
	}
	if position != 100 {
		t.Fatalf("position = %d, want 100", position)
	}
}

func TestAddToGroupKeepsOffsets(t *testing.T) {
	cfg := snapConfig()
	cfg.GridMs = 50
	r := mustResolver(t, cfg)

	if err := r.AddToGroup("g1", "clip-a", 0); err != nil {
		t.Fatalf("AddToGroup(clip-a) error = %v", err)
	}
	if err := r.AddToGroup("g1", "clip-b", 100); err != nil {
		t.Fatalf("AddToGroup(clip-b) error = %v", err)
	}
	members := r.GroupClips("g1")
	if len(members) != 2 || members[0] != "clip-a" || members[1] != "clip-b" {
		t.Fatalf("group members = %v, want [clip-a clip-b]", members)
	}

	if _, err := r.Move("clip-a", 97); err != nil {
		t.Fatalf("Move group error = %v", err)
	}
	lead, ok := r.Position("clip-a")
	if !ok || lead != 100 {
		t.Fatalf("group lead position = %d ok=%v, want 100", lead, ok)
	}
	tail, ok := r.Position("clip-b")
	if !ok || tail != 200 {
		t.Fatalf("group tail position = %d ok=%v, want 200", tail, ok)
	}
}

func TestAddToGroupRejectsDuplicateMember(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.AddToGroup("g1", "clip-a", 0); err != nil {
		t.Fatalf("first AddToGroup error = %v", err)
	}
	if err := r.AddToGroup("g1", "clip-a", 0); !errors.Is(err, impl.ErrDuplicateMember) {
		t.Fatalf("same group duplicate error = %v, want ErrDuplicateMember", err)
	}
	if err := r.AddToGroup("g2", "clip-a", 0); !errors.Is(err, impl.ErrDuplicateMember) {
		t.Fatalf("cross group duplicate error = %v, want ErrDuplicateMember", err)
	}
}

func TestSetGridChangesSnapSpacing(t *testing.T) {
	r := mustResolver(t, snapConfig())

	if err := r.SetGrid(25); err != nil {
		t.Fatalf("SetGrid(25) error = %v", err)
	}
	result, err := r.Snap(37)
	if err != nil {
		t.Fatalf("Snap error = %v", err)
	}
	if !result.Snapped || result.AtMs != 25 {
		t.Fatalf("snap after regrid = %+v, want snapped to 25", result)
	}
	if result.DeltaMs != -12 {
		t.Fatalf("delta = %d, want -12", result.DeltaMs)
	}
}

func TestSnapshotRestoreKeepsMarkersAndGroups(t *testing.T) {
	r := mustResolver(t, snapConfig())
	addMarker(t, r, "hook", 130, impl.KindMarker, 3)
	if err := r.AddToGroup("g1", "clip-a", 0); err != nil {
		t.Fatalf("AddToGroup error = %v", err)
	}

	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := mustResolver(t, snapConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore(valid) error = %v", err)
	}
	result, err := restored.Snap(103)
	if err != nil {
		t.Fatalf("restored Snap error = %v", err)
	}
	if result.TargetID != "hook" || result.AtMs != 130 {
		t.Fatalf("restored snap = %+v, want hook at 130", result)
	}
	members := restored.GroupClips("g1")
	if len(members) != 1 || members[0] != "clip-a" {
		t.Fatalf("restored group = %v, want [clip-a]", members)
	}

	if err := restored.Restore([]byte(`[]`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
	if again, err := restored.Snap(103); err != nil || again.TargetID != "hook" {
		t.Fatalf("snap after corrupt restore = %+v err=%v, want hook target", again, err)
	}
}
