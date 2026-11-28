package task

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	impl "gsb/batch50-go-data-analysis2-01"
)

func plannerLimits() impl.SortLimits {
	return impl.SortLimits{MemoryBytes: 60, MaxFanIn: 3, MaxRuns: 10, TempBytesLimit: 1000}
}

func sortRecord(key string, seq int64) impl.Record {
	return impl.Record{Key: key, Seq: seq, Payload: "payload-" + key, Bytes: 30}
}

func twelveRecords() []impl.Record {
	keys := []string{"k05", "k02", "k09", "k01", "k12", "k04", "k08", "k03", "k11", "k06", "k10", "k07"}
	records := make([]impl.Record, 0, len(keys))
	for i, key := range keys {
		records = append(records, sortRecord(key, int64(i)))
	}
	return records
}

func mustPlan(t *testing.T, p *impl.ExternalSortPlanner, records []impl.Record) impl.SortPlan {
	t.Helper()
	plan, err := p.Plan(records)
	if err != nil {
		t.Fatalf("plan records: %v", err)
	}
	return plan
}

func TestPlanRejectsBlankKey(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	_, err := p.Plan([]impl.Record{sortRecord("", 0)})
	if !errors.Is(err, impl.ErrEmptyKey) {
		t.Fatalf("want ErrEmptyKey, got %v", err)
	}
}

func TestPlanRejectsInvalidMemoryBudget(t *testing.T) {
	limits := plannerLimits()
	limits.MemoryBytes = 0
	p := impl.NewExternalSortPlanner(limits)
	_, err := p.Plan([]impl.Record{sortRecord("a", 0)})
	if !errors.Is(err, impl.ErrMemoryBudget) {
		t.Fatalf("want ErrMemoryBudget, got %v", err)
	}
}

func TestPlanCutsRunsByMemoryBudget(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	plan := mustPlan(t, p, twelveRecords())
	if len(plan.Runs) != 6 {
		t.Fatalf("want 6 runs, got %d", len(plan.Runs))
	}
	for i, run := range plan.Runs {
		if run.ID != i+1 {
			t.Fatalf("run %d: want id %d, got %d", i, i+1, run.ID)
		}
		if run.Count != 2 {
			t.Fatalf("run %d: want 2 records, got %d", run.ID, run.Count)
		}
		if run.Bytes != 60 {
			t.Fatalf("run %d: want 60 bytes, got %d", run.ID, run.Bytes)
		}
	}
	if plan.TotalBytes != 360 {
		t.Fatalf("want total 360 bytes, got %d", plan.TotalBytes)
	}
	if plan.Records != 12 {
		t.Fatalf("want 12 records, got %d", plan.Records)
	}
}

func TestPlanRunBoundsComeFromKeys(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	records := []impl.Record{
		sortRecord("d", 0),
		sortRecord("b", 1),
		sortRecord("a", 2),
		sortRecord("c", 3),
	}
	plan := mustPlan(t, p, records)
	if len(plan.Runs) != 2 {
		t.Fatalf("want 2 runs, got %d", len(plan.Runs))
	}
	if plan.Runs[0].StartKey != "b" || plan.Runs[0].EndKey != "d" {
		t.Fatalf("run 1 bounds: want b..d, got %s..%s", plan.Runs[0].StartKey, plan.Runs[0].EndKey)
	}
	if plan.Runs[1].StartKey != "a" || plan.Runs[1].EndKey != "c" {
		t.Fatalf("run 2 bounds: want a..c, got %s..%s", plan.Runs[1].StartKey, plan.Runs[1].EndKey)
	}
}

func TestPlanEnforcesTempBudget(t *testing.T) {
	limits := plannerLimits()
	limits.TempBytesLimit = 300
	p := impl.NewExternalSortPlanner(limits)
	_, err := p.Plan(twelveRecords())
	if !errors.Is(err, impl.ErrTempBudget) {
		t.Fatalf("want ErrTempBudget, got %v", err)
	}
	if len(p.Runs()) != 0 {
		t.Fatalf("failed plan must not keep runs, got %d", len(p.Runs()))
	}
}

func TestPlanEnforcesRunLimit(t *testing.T) {
	limits := plannerLimits()
	limits.MaxRuns = 5
	p := impl.NewExternalSortPlanner(limits)
	_, err := p.Plan(twelveRecords())
	if !errors.Is(err, impl.ErrRunLimit) {
		t.Fatalf("want ErrRunLimit, got %v", err)
	}
}

func TestMergePassesFollowsFanIn(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	plan := mustPlan(t, p, twelveRecords())
	if plan.MergePasses != 2 {
		t.Fatalf("want 2 merge passes, got %d", plan.MergePasses)
	}
	if p.MergePasses() != 2 {
		t.Fatalf("want MergePasses 2, got %d", p.MergePasses())
	}
}

func TestMergeLevelGroupsRuns(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	groups, err := p.MergeLevel(0)
	if err != nil {
		t.Fatalf("merge level 0: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("want 2 groups, got %d", len(groups))
	}
	if strings.TrimSpace(strings.Join(intStrings(groups[0]), ",")) != "1,2,3" {
		t.Fatalf("group 0: want 1,2,3, got %v", groups[0])
	}
	if strings.TrimSpace(strings.Join(intStrings(groups[1]), ",")) != "4,5,6" {
		t.Fatalf("group 1: want 4,5,6, got %v", groups[1])
	}
}

func TestMergeBatchRejectsFanInOverflow(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	if _, err := p.MergeBatch([]int{1, 2, 3, 4}); !errors.Is(err, impl.ErrFanInExceeded) {
		t.Fatalf("want ErrFanInExceeded, got %v", err)
	}
}

func TestMergeBatchRejectsUnknownRun(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	if _, err := p.MergeBatch([]int{1, 99}); !errors.Is(err, impl.ErrUnknownRun) {
		t.Fatalf("want ErrUnknownRun, got %v", err)
	}
}

func TestMergeBatchMergesRunsInKeyOrder(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	merged, err := p.MergeBatch([]int{1, 2})
	if err != nil {
		t.Fatalf("merge batch: %v", err)
	}
	if len(merged) != 4 {
		t.Fatalf("want 4 records, got %d", len(merged))
	}
	keys := make([]string, 0, len(merged))
	for _, record := range merged {
		keys = append(keys, record.Key)
	}
	if got := strings.Join(keys, ","); got != "k01,k02,k03,k04" {
		t.Fatalf("want k01,k02,k03,k04, got %s", got)
	}
}

func TestSortedKeysCoverAllRecords(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	want := "k01,k02,k03,k04,k05,k06,k07,k08,k09,k10,k11,k12"
	if got := strings.Join(p.SortedKeys(), ","); got != want {
		t.Fatalf("want %s, got %s", want, got)
	}
}

func TestRunForMapsSeqToRun(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	mustPlan(t, p, twelveRecords())
	run, ok := p.RunFor(5)
	if !ok {
		t.Fatal("want run for seq 5")
	}
	if run.ID != 3 {
		t.Fatalf("want run 3, got %d", run.ID)
	}
	if run.Count != 2 {
		t.Fatalf("want run count 2, got %d", run.Count)
	}
	if _, ok := p.RunFor(99); ok {
		t.Fatal("seq 99 must not map to a run")
	}
}

func TestSnapshotRestoreKeepsRunBoundaries(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	plan := mustPlan(t, p, twelveRecords())
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewExternalSortPlanner(plannerLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	runs := restored.Runs()
	if len(runs) != len(plan.Runs) {
		t.Fatalf("want %d runs after restore, got %d", len(plan.Runs), len(runs))
	}
	for i := range plan.Runs {
		if runs[i] != plan.Runs[i] {
			t.Fatalf("run %d mismatch: want %+v, got %+v", i, plan.Runs[i], runs[i])
		}
	}
	if restored.TempBytes() != plan.TotalBytes {
		t.Fatalf("want temp bytes %d, got %d", plan.TotalBytes, restored.TempBytes())
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	p := impl.NewExternalSortPlanner(plannerLimits())
	if err := p.Restore([]byte("not a plan")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
}

func intStrings(values []int) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strconv.Itoa(value))
	}
	return out
}
