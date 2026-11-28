package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other-05"
)

func allocatorConfig() impl.AllocatorConfig {
	return impl.AllocatorConfig{
		MaxExperiments: 3,
		MaxLayers:      2,
		MaxExclusions:  2,
		MaxHoldoutPct:  40,
	}
}

func newAllocator(t *testing.T) *impl.ExperimentBucketAllocator {
	t.Helper()
	a := impl.NewExperimentBucketAllocator(allocatorConfig())
	if err := a.DefineLayer("season", "salt-2026"); err != nil {
		t.Fatalf("DefineLayer: %v", err)
	}
	return a
}

func defineExperiment(t *testing.T, a *impl.ExperimentBucketAllocator, name string, ramp int) {
	t.Helper()
	if err := a.DefineExperiment(impl.Experiment{Name: name, Layer: "season", Ramp: ramp}); err != nil {
		t.Fatalf("DefineExperiment %s: %v", name, err)
	}
}

func TestDefineLayerRejectsBlankAndDuplicate(t *testing.T) {
	a := impl.NewExperimentBucketAllocator(allocatorConfig())
	if err := a.DefineLayer("  ", "salt"); !errors.Is(err, impl.ErrInvalidLayer) {
		t.Fatalf("blank layer name error = %v, want ErrInvalidLayer", err)
	}
	if err := a.DefineLayer("season", ""); !errors.Is(err, impl.ErrInvalidLayer) {
		t.Fatalf("blank layer salt error = %v, want ErrInvalidLayer", err)
	}
	if err := a.DefineLayer("season", "salt-1"); err != nil {
		t.Fatalf("first definition: %v", err)
	}
	if err := a.DefineLayer("season", "salt-2"); !errors.Is(err, impl.ErrLayerExists) {
		t.Fatalf("duplicate layer error = %v, want ErrLayerExists", err)
	}
}

func TestDefineLayerEnforcesLimit(t *testing.T) {
	a := impl.NewExperimentBucketAllocator(allocatorConfig())
	if err := a.DefineLayer("l1", "s1"); err != nil {
		t.Fatalf("define l1: %v", err)
	}
	if err := a.DefineLayer("l2", "s2"); err != nil {
		t.Fatalf("define l2: %v", err)
	}
	if err := a.DefineLayer("l3", "s3"); !errors.Is(err, impl.ErrLayerLimit) {
		t.Fatalf("third layer error = %v, want ErrLayerLimit", err)
	}
}

func TestDefineExperimentRejectsUnknownLayer(t *testing.T) {
	a := newAllocator(t)
	err := a.DefineExperiment(impl.Experiment{Name: "e1", Layer: "missing", Ramp: 10})
	if !errors.Is(err, impl.ErrLayerNotFound) {
		t.Fatalf("unknown layer error = %v, want ErrLayerNotFound", err)
	}
}

func TestDefineExperimentRejectsDuplicateAndInvalidRamp(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 10)
	if err := a.DefineExperiment(impl.Experiment{Name: "e1", Layer: "season", Ramp: 20}); !errors.Is(err, impl.ErrExperimentExists) {
		t.Fatalf("duplicate experiment error = %v, want ErrExperimentExists", err)
	}
	if err := a.DefineExperiment(impl.Experiment{Name: "e2", Layer: "season", Ramp: 101}); !errors.Is(err, impl.ErrInvalidRamp) {
		t.Fatalf("over ramp error = %v, want ErrInvalidRamp", err)
	}
	if err := a.DefineExperiment(impl.Experiment{Name: "e3", Layer: "season", Ramp: -1}); !errors.Is(err, impl.ErrInvalidRamp) {
		t.Fatalf("negative ramp error = %v, want ErrInvalidRamp", err)
	}
	defineExperiment(t, a, "e2", 0)
	defineExperiment(t, a, "e3", 0)
	if err := a.DefineExperiment(impl.Experiment{Name: "e4", Layer: "season", Ramp: 0}); !errors.Is(err, impl.ErrExperimentLimit) {
		t.Fatalf("fourth experiment error = %v, want ErrExperimentLimit", err)
	}
}

func TestSetRampRejectsOutOfRange(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 50)
	if err := a.SetRamp("e1", -1); !errors.Is(err, impl.ErrInvalidRamp) {
		t.Fatalf("negative ramp error = %v, want ErrInvalidRamp", err)
	}
	if err := a.SetRamp("e1", 101); !errors.Is(err, impl.ErrInvalidRamp) {
		t.Fatalf("over ramp error = %v, want ErrInvalidRamp", err)
	}
	if err := a.SetRamp("missing", 10); !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("missing experiment error = %v, want ErrExperimentNotFound", err)
	}
}

func TestAssignRejectsUnknownLayerAndBlankUnit(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 50)
	if _, err := a.Assign("u1", "missing"); !errors.Is(err, impl.ErrLayerNotFound) {
		t.Fatalf("unknown layer error = %v, want ErrLayerNotFound", err)
	}
	if _, err := a.Assign("   ", "season"); !errors.Is(err, impl.ErrInvalidUnit) {
		t.Fatalf("blank unit error = %v, want ErrInvalidUnit", err)
	}
}

func TestAssignIsStickyForSameUnitAndLayer(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	first, err := a.Assign("player-1", "season")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if first.Experiment != "e1" || first.Unit != "player-1" {
		t.Fatalf("first bucket = %+v, want experiment e1 for player-1", first)
	}
	if first.Group != impl.GroupControl && first.Group != impl.GroupTreatment {
		t.Fatalf("first group = %q, want control or treatment", first.Group)
	}
	if first.Number < 0 || first.Number >= 100 {
		t.Fatalf("bucket number = %d, want 0..99", first.Number)
	}
	second, err := a.Assign("player-1", "season")
	if err != nil {
		t.Fatalf("second Assign: %v", err)
	}
	if second != first {
		t.Fatalf("second bucket = %+v, want identical to %+v", second, first)
	}
}

func TestAssignWithZeroRampDoesNotEnroll(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 0)
	bucket, err := a.Assign("player-2", "season")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if bucket.Group != impl.GroupNone {
		t.Fatalf("group = %q, want empty group", bucket.Group)
	}
	stats, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if stats.Total != 0 {
		t.Fatalf("total = %d, want 0", stats.Total)
	}
}

func TestAssignWithFullRampEnrollsAll(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	for _, unit := range []string{"u1", "u2", "u3"} {
		bucket, err := a.Assign(unit, "season")
		if err != nil {
			t.Fatalf("Assign %s: %v", unit, err)
		}
		if bucket.Group != impl.GroupControl && bucket.Group != impl.GroupTreatment {
			t.Fatalf("group for %s = %q, want control or treatment", unit, bucket.Group)
		}
	}
	stats, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if stats.Total != 3 || stats.Control+stats.Treatment != 3 {
		t.Fatalf("stats = %+v, want total 3 with control+treatment 3", stats)
	}
}

func TestAssignRespectsExclusionList(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	if err := a.Exclude("e1", "player-3"); err != nil {
		t.Fatalf("Exclude: %v", err)
	}
	bucket, err := a.Assign("player-3", "season")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if bucket.Group != impl.GroupExcluded || bucket.Experiment != "e1" {
		t.Fatalf("excluded bucket = %+v, want excluded from e1", bucket)
	}
	stats, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if stats.Excluded != 1 {
		t.Fatalf("excluded count = %d, want 1", stats.Excluded)
	}
}

func TestExclusionLimitEnforced(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	if err := a.Exclude("e1", "u1"); err != nil {
		t.Fatalf("exclude u1: %v", err)
	}
	if err := a.Exclude("e1", "u2"); err != nil {
		t.Fatalf("exclude u2: %v", err)
	}
	if err := a.Exclude("e1", "u3"); !errors.Is(err, impl.ErrExclusionLimit) {
		t.Fatalf("third exclusion error = %v, want ErrExclusionLimit", err)
	}
}

func TestMutuallyExclusiveAssignmentsWithinLayer(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	defineExperiment(t, a, "e2", 100)
	bucket, err := a.Assign("player-4", "season")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if bucket.Experiment != "e1" && bucket.Experiment != "e2" {
		t.Fatalf("bucket experiment = %q, want e1 or e2", bucket.Experiment)
	}
	first, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report e1: %v", err)
	}
	second, err := a.Report("e2")
	if err != nil {
		t.Fatalf("Report e2: %v", err)
	}
	if first.Total+second.Total != 1 {
		t.Fatalf("layer total = %d, want exactly one owner", first.Total+second.Total)
	}
}

func TestReportCountsAssignedGroupsAndRejectsUnknown(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	for _, unit := range []string{"a1", "a2", "a3"} {
		if _, err := a.Assign(unit, "season"); err != nil {
			t.Fatalf("Assign %s: %v", unit, err)
		}
	}
	stats, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if stats.Total != 3 || stats.Control+stats.Treatment+stats.Holdout != 3 {
		t.Fatalf("stats = %+v, want total 3 split across groups", stats)
	}
	if _, err := a.Report("missing"); !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("unknown experiment error = %v, want ErrExperimentNotFound", err)
	}
}

func TestFinishStopsNewEnrollmentAndKeepsReport(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	if _, err := a.Assign("player-5", "season"); err != nil {
		t.Fatalf("Assign before finish: %v", err)
	}
	if err := a.Finish("e1"); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	closed, err := a.Assign("player-6", "season")
	if err != nil {
		t.Fatalf("Assign after finish: %v", err)
	}
	if closed.Group != impl.GroupNone {
		t.Fatalf("group after finish = %q, want empty group", closed.Group)
	}
	stats, err := a.Report("e1")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if stats.Total != 1 {
		t.Fatalf("total after finish = %d, want 1", stats.Total)
	}
	if err := a.Finish("e1"); err != nil {
		t.Fatalf("repeated Finish: %v", err)
	}
	if err := a.Finish("missing"); !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("finish unknown error = %v, want ErrExperimentNotFound", err)
	}
}

func TestSnapshotRestoreKeepsAssignmentsAndRejectsCorrupt(t *testing.T) {
	a := newAllocator(t)
	defineExperiment(t, a, "e1", 100)
	original, err := a.Assign("player-7", "season")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	raw, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	fresh := impl.NewExperimentBucketAllocator(allocatorConfig())
	if err := fresh.Restore(raw); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restored, err := fresh.Assign("player-7", "season")
	if err != nil {
		t.Fatalf("Assign after restore: %v", err)
	}
	if restored != original {
		t.Fatalf("restored bucket = %+v, want %+v", restored, original)
	}
	stats, err := fresh.Report("e1")
	if err != nil {
		t.Fatalf("Report after restore: %v", err)
	}
	if stats.Total != 1 {
		t.Fatalf("restored total = %d, want 1", stats.Total)
	}
	if err := fresh.Restore([]byte("@@broken@@")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}
