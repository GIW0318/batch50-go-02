package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other-01"
)

func newAnonGuard() *impl.KAnonymityGuard {
	return impl.NewKAnonymityGuard(impl.GuardConfig{
		K:                  2,
		MaxQuasiColumns:    4,
		MaxHierarchyLevels: 2,
		MaxClasses:         8,
		MaxSuppressRatio:   1,
	})
}

func ageZipHierarchies(t *testing.T, g *impl.KAnonymityGuard) {
	t.Helper()
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{
		{"35": "30-39", "41": "30-39", "50": "50-59", "60": "60-69"},
	}}); err != nil {
		t.Fatalf("SetHierarchy(age) failed: %v", err)
	}
	if err := g.SetHierarchy("zip", impl.Hierarchy{Levels: []map[string]string{
		{"10001": "1000x", "10002": "1000x", "20001": "2000x"},
	}}); err != nil {
		t.Fatalf("SetHierarchy(zip) failed: %v", err)
	}
}

func TestSetKRejectsOutOfRange(t *testing.T) {
	g := newAnonGuard()

	if err := g.SetK(1); !errors.Is(err, impl.ErrInvalidK) {
		t.Fatalf("SetK(1) error = %v, want ErrInvalidK", err)
	}
	if err := g.SetK(0); !errors.Is(err, impl.ErrInvalidK) {
		t.Fatalf("SetK(0) error = %v, want ErrInvalidK", err)
	}
	if err := g.SetK(4); err != nil {
		t.Fatalf("SetK(4) failed: %v", err)
	}
	if got := g.Stats().K; got != 4 {
		t.Fatalf("Stats().K = %d, want 4", got)
	}
}

func TestDefineQuasiRejectsBlankAndDuplicate(t *testing.T) {
	g := newAnonGuard()

	if err := g.DefineQuasi([]string{" "}); !errors.Is(err, impl.ErrBlankColumn) {
		t.Fatalf("blank quasi column error = %v, want ErrBlankColumn", err)
	}
	if err := g.DefineQuasi([]string{"age", "age"}); !errors.Is(err, impl.ErrDuplicateColumn) {
		t.Fatalf("duplicate quasi column error = %v, want ErrDuplicateColumn", err)
	}
	if err := g.DefineQuasi([]string{"age", "zip"}); err != nil {
		t.Fatalf("DefineQuasi(age,zip) failed: %v", err)
	}
	if err := g.DefineQuasi([]string{"zip"}); !errors.Is(err, impl.ErrDuplicateColumn) {
		t.Fatalf("second DefineQuasi(zip) error = %v, want ErrDuplicateColumn", err)
	}
}

func TestDefineQuasiHonoursColumnCap(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 2, MaxQuasiColumns: 2, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 1})

	if err := g.DefineQuasi([]string{"a", "b", "c"}); !errors.Is(err, impl.ErrColumnLimit) {
		t.Fatalf("three quasi columns error = %v, want ErrColumnLimit", err)
	}
	if err := g.DefineQuasi([]string{"a", "b"}); err != nil {
		t.Fatalf("two quasi columns failed: %v", err)
	}
	if err := g.DefineQuasi([]string{"c"}); !errors.Is(err, impl.ErrColumnLimit) {
		t.Fatalf("third quasi column error = %v, want ErrColumnLimit", err)
	}
}

func TestDefineSensitiveRejectsQuasiOverlap(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi(age) failed: %v", err)
	}

	if err := g.DefineSensitive([]string{"age"}); !errors.Is(err, impl.ErrColumnConflict) {
		t.Fatalf("overlap sensitive column error = %v, want ErrColumnConflict", err)
	}
	if err := g.DefineSensitive([]string{"diag"}); err != nil {
		t.Fatalf("DefineSensitive(diag) failed: %v", err)
	}
	if err := g.DefineQuasi([]string{"diag"}); !errors.Is(err, impl.ErrColumnConflict) {
		t.Fatalf("sensitive column as quasi error = %v, want ErrColumnConflict", err)
	}
}

func TestSetHierarchyValidatesColumnAndLevels(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 2, MaxQuasiColumns: 4, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 1})

	valid := impl.Hierarchy{Levels: []map[string]string{{"35": "30-39"}}}
	if err := g.SetHierarchy("age", valid); !errors.Is(err, impl.ErrUnknownColumn) {
		t.Fatalf("hierarchy before DefineQuasi error = %v, want ErrUnknownColumn", err)
	}
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi(age) failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{}); !errors.Is(err, impl.ErrBadHierarchy) {
		t.Fatalf("empty hierarchy error = %v, want ErrBadHierarchy", err)
	}
	tooDeep := impl.Hierarchy{Levels: []map[string]string{{"35": "30-39"}, {"30-39": "30-49"}, {"30-49": "*"}}}
	if err := g.SetHierarchy("age", tooDeep); !errors.Is(err, impl.ErrBadHierarchy) {
		t.Fatalf("three level hierarchy error = %v, want ErrBadHierarchy", err)
	}
	if err := g.SetHierarchy("age", valid); err != nil {
		t.Fatalf("valid hierarchy failed: %v", err)
	}
}

func TestConcurrentPublishIsExclusive(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 2, MaxQuasiColumns: 2, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 1})
	if err := g.DefineQuasi([]string{"age", "zip"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	ageZipHierarchies(t, g)
	rows := []impl.Row{
		{"age": "35", "zip": "10001"},
		{"age": "41", "zip": "10002"},
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, existed, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Publish("ds-concurrent", rows)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrDatasetExists):
				existed++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if ok != 1 || existed != workers-1 || other != 0 {
		t.Fatalf("publish results ok=%d existed=%d other=%d, want 1/%d/0", ok, existed, other, workers-1)
	}
	if got := g.Stats().PublishedBatches; got != 1 {
		t.Fatalf("PublishedBatches = %d, want 1", got)
	}
}

func TestGeneralizeAppliesLowestLevelOnly(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age", "zip"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	ageZipHierarchies(t, g)
	row := impl.Row{"age": "35", "zip": "10001", "name": "alice"}

	got, err := g.Generalize(row)
	if err != nil {
		t.Fatalf("Generalize failed: %v", err)
	}
	if got["age"] != "30-39" || got["zip"] != "1000x" {
		t.Fatalf("generalized quasi values = age %q zip %q, want 30-39/1000x", got["age"], got["zip"])
	}
	if got["name"] != "alice" {
		t.Fatalf("non quasi value = %q, want alice", got["name"])
	}
	if row["age"] != "35" || row["zip"] != "10001" {
		t.Fatalf("Generalize mutated the input row: %+v", row)
	}
}

func TestGeneralizeRejectsMissingQuasiValue(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age", "zip"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	ageZipHierarchies(t, g)

	_, err := g.Generalize(impl.Row{"age": "35"})
	if !errors.Is(err, impl.ErrMissingColumn) {
		t.Fatalf("missing zip error = %v, want ErrMissingColumn", err)
	}
}

func TestPartitionRequiresHierarchyForEveryQuasi(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age", "zip"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{{"35": "30-39"}}}); err != nil {
		t.Fatalf("SetHierarchy(age) failed: %v", err)
	}
	if _, err := g.Partition([]impl.Row{{"age": "35", "zip": "10001"}}); !errors.Is(err, impl.ErrMissingHierarchy) {
		t.Fatalf("Partition without zip hierarchy error = %v, want ErrMissingHierarchy", err)
	}
}

func TestPartitionGroupsRowsByGeneralizedKey(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"zip", "age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	ageZipHierarchies(t, g)
	rows := []impl.Row{
		{"age": "35", "zip": "10001", "id": "r1"},
		{"age": "41", "zip": "10002", "id": "r2"},
		{"age": "50", "zip": "20001", "id": "r3"},
	}

	classes, err := g.Partition(rows)
	if err != nil {
		t.Fatalf("Partition failed: %v", err)
	}
	if len(classes) != 2 {
		t.Fatalf("class count = %d, want 2", len(classes))
	}
	if classes[0].Key != "30-39|1000x" || classes[0].Size != 2 || !classes[0].Released {
		t.Fatalf("first class = %+v, want key 30-39|1000x size 2 released", classes[0])
	}
	if classes[1].Key != "50-59|2000x" || classes[1].Size != 1 || classes[1].Released {
		t.Fatalf("second class = %+v, want key 50-59|2000x size 1 suppressed", classes[1])
	}
	if classes[0].Level != impl.DefaultGeneralizationLevel {
		t.Fatalf("class level = %d, want %d", classes[0].Level, impl.DefaultGeneralizationLevel)
	}
}

func TestPartitionMarksClassBelowKAsSuppressed(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 3, MaxQuasiColumns: 2, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 1})
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{{"35": "30-39", "41": "30-39"}}}); err != nil {
		t.Fatalf("SetHierarchy failed: %v", err)
	}

	classes, err := g.Partition([]impl.Row{{"age": "35"}, {"age": "41"}})
	if err != nil {
		t.Fatalf("Partition failed: %v", err)
	}
	if len(classes) != 1 || classes[0].Size != 2 {
		t.Fatalf("classes = %+v, want one class of size 2", classes)
	}
	if classes[0].Released {
		t.Fatalf("class of size 2 below k=3 must not be released")
	}
}

func TestSuppressDropsSmallClassesAndCounts(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{
		{"35": "30-39", "41": "30-39", "50": "30-39", "60": "60-69"},
	}}); err != nil {
		t.Fatalf("SetHierarchy failed: %v", err)
	}
	rows := []impl.Row{{"age": "35"}, {"age": "41"}, {"age": "50"}, {"age": "60"}}

	res, err := g.Suppress(rows)
	if err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	if res.ClassCount != 1 || len(res.Classes) != 1 {
		t.Fatalf("released class count = %d/%d, want 1/1", res.ClassCount, len(res.Classes))
	}
	if res.ReleasedRows != 3 || res.SuppressedRows != 1 {
		t.Fatalf("rows released=%d suppressed=%d, want 3/1", res.ReleasedRows, res.SuppressedRows)
	}
	if res.Classes[0].Key != "30-39" || res.Classes[0].Size != 3 {
		t.Fatalf("released class = %+v, want key 30-39 size 3", res.Classes[0])
	}
}

func TestSuppressRejectsExcessiveSuppressionRatio(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 2, MaxQuasiColumns: 2, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 0.2})
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{
		{"35": "30-39", "41": "30-39", "50": "30-39", "60": "60-69"},
	}}); err != nil {
		t.Fatalf("SetHierarchy failed: %v", err)
	}

	_, err := g.Suppress([]impl.Row{{"age": "35"}, {"age": "41"}, {"age": "50"}, {"age": "60"}})
	if !errors.Is(err, impl.ErrSuppressRatioExceeded) {
		t.Fatalf("suppression ratio error = %v, want ErrSuppressRatioExceeded", err)
	}
}

func TestCheckReportsViolations(t *testing.T) {
	g := impl.NewKAnonymityGuard(impl.GuardConfig{K: 3, MaxQuasiColumns: 2, MaxHierarchyLevels: 2, MaxClasses: 8, MaxSuppressRatio: 1})
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{
		{"35": "30-39", "41": "30-39", "50": "30-39", "60": "60-69"},
	}}); err != nil {
		t.Fatalf("SetHierarchy failed: %v", err)
	}
	rows := []impl.Row{{"age": "35"}, {"age": "41"}, {"age": "50"}, {"age": "60"}}

	report, err := g.Check(rows)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if report.Passed {
		t.Fatal("Check passed a data set with a class below k")
	}
	if report.SuppressedRows != 1 || report.MinClassSize != 1 {
		t.Fatalf("report suppressed=%d min=%d, want 1/1", report.SuppressedRows, report.MinClassSize)
	}
	if len(report.Violations) != 1 || report.Violations[0] != "60-69" {
		t.Fatalf("violations = %v, want [60-69]", report.Violations)
	}

	if err := g.SetK(2); err != nil {
		t.Fatalf("SetK(2) failed: %v", err)
	}
	passed, err := g.Check(rows)
	if err != nil {
		t.Fatalf("Check after SetK failed: %v", err)
	}
	if !passed.Passed || passed.SuppressedRows != 0 {
		t.Fatalf("check after k=2 = %+v, want passed with no suppression", passed)
	}
}

func TestPublishThenSnapshotRestore(t *testing.T) {
	g := newAnonGuard()
	if err := g.DefineQuasi([]string{"age"}); err != nil {
		t.Fatalf("DefineQuasi failed: %v", err)
	}
	if err := g.SetHierarchy("age", impl.Hierarchy{Levels: []map[string]string{{"35": "30-39", "41": "30-39"}}}); err != nil {
		t.Fatalf("SetHierarchy failed: %v", err)
	}
	res, err := g.Publish("dataset-a", []impl.Row{{"age": "35"}, {"age": "41"}})
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	if res.ClassCount != 1 || res.ReleasedRows != 2 {
		t.Fatalf("publish result = %+v, want one released class of two rows", res)
	}
	cls, ok := g.PublishedClass("dataset-a", "30-39")
	if !ok || cls.Size != 2 {
		t.Fatalf("PublishedClass = %+v ok=%v, want size 2", cls, ok)
	}
	if got := g.Stats().PublishedBatches; got != 1 {
		t.Fatalf("PublishedBatches = %d, want 1", got)
	}

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := newAnonGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cls, ok = restored.PublishedClass("dataset-a", "30-39")
	if !ok || cls.Size != 2 {
		t.Fatalf("restored PublishedClass = %+v ok=%v, want size 2", cls, ok)
	}
	if got := restored.Stats().PublishedBatches; got != 1 {
		t.Fatalf("restored PublishedBatches = %d, want 1", got)
	}
	if err := restored.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.PublishedClass("dataset-a", "30-39"); !ok {
		t.Fatal("corrupt Restore discarded the last valid state")
	}
}
