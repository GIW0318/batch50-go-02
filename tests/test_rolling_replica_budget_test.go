package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-cloud-01"
)

var rollingNow = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func rollingSpec() impl.Spec {
	return impl.Spec{
		Revision:               "rev-42",
		Desired:                4,
		MaxSurge:               2,
		MaxUnavailable:         1,
		StableWindow:           1,
		RevisionLimit:          4,
		MaxReplicasPerRevision: 6,
		StepsPerMinute:         30,
		ProgressDeadline:       10 * time.Minute,
	}
}

func newRolling(t *testing.T, spec impl.Spec) *impl.RollingReplicaBudget {
	t.Helper()
	budget := impl.NewRollingReplicaBudget(spec)
	budget.SetClock(rollingNow)
	if err := budget.SetSpec(spec); err != nil {
		t.Fatalf("SetSpec(%+v) failed: %v", spec, err)
	}
	return budget
}

func mustObserve(t *testing.T, budget *impl.RollingReplicaBudget, rev string, ready, total int) {
	t.Helper()
	if err := budget.Observe(rev, ready, total); err != nil {
		t.Fatalf("Observe(%q, %d, %d) failed: %v", rev, ready, total, err)
	}
}

func TestSetSpecRejectsInvalidBudgets(t *testing.T) {
	base := rollingSpec()
	budget := impl.NewRollingReplicaBudget(impl.Spec{})

	cases := []impl.Spec{}
	blank := base
	blank.Revision = "  "
	cases = append(cases, blank)
	zero := base
	zero.Desired = 0
	cases = append(cases, zero)
	frozen := base
	frozen.MaxSurge = 0
	frozen.MaxUnavailable = 0
	cases = append(cases, frozen)
	noWindow := base
	noWindow.StableWindow = 0
	cases = append(cases, noWindow)
	noHistory := base
	noHistory.RevisionLimit = 0
	cases = append(cases, noHistory)
	noRate := base
	noRate.StepsPerMinute = 0
	cases = append(cases, noRate)
	noDeadline := base
	noDeadline.ProgressDeadline = 0
	cases = append(cases, noDeadline)

	for i, spec := range cases {
		if err := budget.SetSpec(spec); !errors.Is(err, impl.ErrInvalidSpec) {
			t.Fatalf("case %d: SetSpec error = %v, want ErrInvalidSpec", i, err)
		}
	}

	if err := budget.SetSpec(base); err != nil {
		t.Fatalf("SetSpec(valid) failed: %v", err)
	}
	if got := budget.Status().TargetRevision; got != base.Revision {
		t.Fatalf("target revision = %q, want %q", got, base.Revision)
	}
}

func TestObserveRejectsInvalidCounts(t *testing.T) {
	budget := newRolling(t, rollingSpec())

	if err := budget.Observe("", 1, 1); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("blank revision error = %v, want ErrInvalidObservation", err)
	}
	if err := budget.Observe("rev-42", -1, 2); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("negative ready error = %v, want ErrInvalidObservation", err)
	}
	if err := budget.Observe("rev-42", 3, 2); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("ready above total error = %v, want ErrInvalidObservation", err)
	}
	if err := budget.Observe("rev-42", 7, 8); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("observation above per-revision cap error = %v, want ErrInvalidObservation", err)
	}
}

func TestStepSurgesTargetRevisionFirst(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 4, 4)

	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if action.Kind != impl.ActionSurge {
		t.Fatalf("first action kind = %q, want %q", action.Kind, impl.ActionSurge)
	}
	if action.Revision != "rev-42" {
		t.Fatalf("action revision = %q, want rev-42", action.Revision)
	}
	if action.Delta != 1 {
		t.Fatalf("action delta = %d, want 1", action.Delta)
	}
	if got := budget.Status().TargetTotal; got != 1 {
		t.Fatalf("target total after one step = %d, want 1", got)
	}
}

func TestStepNeverExceedsMaxSurge(t *testing.T) {
	spec := rollingSpec()
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", spec.Desired, spec.Desired)

	limit := spec.Desired + spec.MaxSurge
	for i := 0; i < 10; i++ {
		action, err := budget.Step()
		if err != nil {
			t.Fatalf("step %d failed: %v", i, err)
		}
		switch action.Kind {
		case impl.ActionSurge, impl.ActionScaleDown, impl.ActionWait:
		default:
			t.Fatalf("step %d returned unknown action %q", i, action.Kind)
		}
		status := budget.Status()
		if total := status.TargetTotal + status.StableTotal; total > limit {
			t.Fatalf("step %d: total replicas %d exceed desired plus surge %d", i, total, limit)
		}
		mustObserve(t, budget, spec.Revision, status.TargetTotal, status.TargetTotal)
	}

	status := budget.Status()
	if total := status.TargetTotal + status.StableTotal; total > limit {
		t.Fatalf("final total replicas %d exceed desired plus surge %d", total, limit)
	}
}

func TestStepHoldsWhenUnavailableBudgetSpent(t *testing.T) {
	spec := rollingSpec()
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", 1, 2)
	mustObserve(t, budget, spec.Revision, 2, 4)

	if got := budget.Status().Available; got != 3 {
		t.Fatalf("available replicas = %d, want 3", got)
	}
	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if action.Kind != impl.ActionWait {
		t.Fatalf("action kind = %q, want %q while unavailable budget is spent", action.Kind, impl.ActionWait)
	}
}

func TestPromoteRejectsBeforeReadinessWindow(t *testing.T) {
	spec := rollingSpec()
	spec.StableWindow = 2
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", spec.Desired, spec.Desired)
	mustObserve(t, budget, spec.Revision, spec.Desired, spec.Desired)

	if err := budget.Promote(spec.Revision); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("promote before window error = %v, want ErrNotReady", err)
	}
	if err := budget.Promote("rev-40"); !errors.Is(err, impl.ErrRevisionUnknown) {
		t.Fatalf("promote unknown revision error = %v, want ErrRevisionUnknown", err)
	}
	if err := budget.Promote("rev-41"); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("promote non-target revision error = %v, want ErrNotReady", err)
	}
}

func TestPromoteMarksRevisionStableAfterWindow(t *testing.T) {
	spec := rollingSpec()
	spec.StableWindow = 2
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", spec.Desired, spec.Desired)
	mustObserve(t, budget, spec.Revision, spec.Desired, spec.Desired)
	mustObserve(t, budget, spec.Revision, spec.Desired, spec.Desired)

	if err := budget.Promote(spec.Revision); err != nil {
		t.Fatalf("Promote after stable window failed: %v", err)
	}
	status := budget.Status()
	if status.StableRevision != spec.Revision {
		t.Fatalf("stable revision = %q, want %q", status.StableRevision, spec.Revision)
	}
	if status.Phase != impl.PhaseComplete {
		t.Fatalf("phase = %q, want %q", status.Phase, impl.PhaseComplete)
	}
	if status.ReadyStreak < spec.StableWindow {
		t.Fatalf("ready streak = %d, want at least %d", status.ReadyStreak, spec.StableWindow)
	}
}

func TestScaleDownOldOnlyAfterTargetReady(t *testing.T) {
	spec := rollingSpec()
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", 4, 4)
	mustObserve(t, budget, spec.Revision, 1, 2)

	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if action.Kind == impl.ActionScaleDown {
		t.Fatalf("old revision scaled down while target had only 1 of 2 ready")
	}

	mustObserve(t, budget, spec.Revision, 2, 2)
	action, err = budget.Step()
	if err != nil {
		t.Fatalf("second Step failed: %v", err)
	}
	if action.Kind != impl.ActionScaleDown {
		t.Fatalf("action kind = %q, want %q after target became ready", action.Kind, impl.ActionScaleDown)
	}
	if action.Revision != "rev-41" {
		t.Fatalf("scaled revision = %q, want rev-41", action.Revision)
	}
	if action.Delta != -1 {
		t.Fatalf("scale down delta = %d, want -1", action.Delta)
	}
}

func TestPauseFreezesStepAndRequiresReason(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 4, 4)

	if err := budget.Pause("  "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank pause reason error = %v, want ErrBlankReason", err)
	}
	if err := budget.Pause("probe flapping"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if got := budget.Status().Phase; got != impl.PhasePaused {
		t.Fatalf("phase = %q, want %q", got, impl.PhasePaused)
	}
	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step while paused failed: %v", err)
	}
	if action.Kind != impl.ActionWait {
		t.Fatalf("action kind = %q, want %q while paused", action.Kind, impl.ActionWait)
	}
	if action.Reason != "probe flapping" {
		t.Fatalf("action reason = %q, want probe flapping", action.Reason)
	}
}

func TestResumeAllowsStepAgain(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 4, 4)

	if err := budget.Resume(); !errors.Is(err, impl.ErrNotPaused) {
		t.Fatalf("resume while running error = %v, want ErrNotPaused", err)
	}
	if err := budget.Pause("maintenance"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if err := budget.Resume(); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step after resume failed: %v", err)
	}
	if action.Kind != impl.ActionSurge {
		t.Fatalf("action kind = %q, want %q after resume", action.Kind, impl.ActionSurge)
	}
	if got := budget.Status().Phase; got != impl.PhaseProgressing {
		t.Fatalf("phase = %q, want %q", got, impl.PhaseProgressing)
	}
}

func TestDeadlineFreezesOverdueProgress(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 4, 4)

	if err := budget.Deadline(rollingNow.Add(5 * time.Minute)); err != nil {
		t.Fatalf("Deadline inside progress budget failed: %v", err)
	}
	if err := budget.Deadline(rollingNow.Add(11 * time.Minute)); !errors.Is(err, impl.ErrProgressTimeout) {
		t.Fatalf("overdue Deadline error = %v, want ErrProgressTimeout", err)
	}
	if got := budget.Status().Phase; got != impl.PhaseFrozen {
		t.Fatalf("phase = %q, want %q after overdue deadline", got, impl.PhaseFrozen)
	}
	action, err := budget.Step()
	if err != nil {
		t.Fatalf("Step while frozen failed: %v", err)
	}
	if action.Kind != impl.ActionWait {
		t.Fatalf("action kind = %q, want %q while frozen", action.Kind, impl.ActionWait)
	}
}

func TestRollbackSwitchesTargetToPreviousStable(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 4, 4)
	mustObserve(t, budget, "rev-42", 4, 4)
	if err := budget.Promote("rev-42"); err != nil {
		t.Fatalf("Promote failed: %v", err)
	}

	if err := budget.Rollback("rev-43"); !errors.Is(err, impl.ErrRevisionUnknown) {
		t.Fatalf("rollback unknown revision error = %v, want ErrRevisionUnknown", err)
	}
	if err := budget.Rollback("rev-42"); !errors.Is(err, impl.ErrCurrentRevision) {
		t.Fatalf("rollback to current target error = %v, want ErrCurrentRevision", err)
	}
	if err := budget.Rollback("rev-41"); err != nil {
		t.Fatalf("Rollback to previous stable revision failed: %v", err)
	}
	status := budget.Status()
	if status.TargetRevision != "rev-41" {
		t.Fatalf("target revision after rollback = %q, want rev-41", status.TargetRevision)
	}
	if status.Phase != impl.PhaseProgressing {
		t.Fatalf("phase after rollback = %q, want %q", status.Phase, impl.PhaseProgressing)
	}
}

func TestRevisionHistoryLimitRejectsNewTarget(t *testing.T) {
	spec := rollingSpec()
	spec.RevisionLimit = 2
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", 4, 4)

	second := spec
	second.Revision = "rev-43"
	if err := budget.SetSpec(second); err != nil {
		t.Fatalf("second SetSpec failed: %v", err)
	}
	third := spec
	third.Revision = "rev-44"
	if err := budget.SetSpec(third); !errors.Is(err, impl.ErrRevisionLimit) {
		t.Fatalf("third SetSpec error = %v, want ErrRevisionLimit", err)
	}
	mustObserve(t, budget, "rev-43", 4, 4)
	if got := len(budget.Revisions()); got != 2 {
		t.Fatalf("revision history length = %d, want 2", got)
	}
}

func TestSnapshotRestorePreservesStatusAndRejectsCorrupt(t *testing.T) {
	budget := newRolling(t, rollingSpec())
	mustObserve(t, budget, "rev-41", 3, 4)
	mustObserve(t, budget, "rev-42", 1, 2)

	blob, err := budget.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(blob) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewRollingReplicaBudget(impl.Spec{})
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	status := restored.Status()
	if status.TargetRevision != "rev-42" || status.TargetReady != 1 || status.StableReady != 3 {
		t.Fatalf("restored status = %+v, want target rev-42 with 1 ready and stable 3 ready", status)
	}

	if err := restored.Restore([]byte(`{"target":"rev-9"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Status().TargetRevision; got != "rev-42" {
		t.Fatalf("target revision after corrupt restore = %q, want rev-42", got)
	}
}

func TestConcurrentStepAppliesOnce(t *testing.T) {
	spec := rollingSpec()
	budget := newRolling(t, spec)
	mustObserve(t, budget, "rev-41", spec.Desired, spec.Desired)

	const workers = 8
	kinds := make([]string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			action, err := budget.Step()
			if err != nil {
				kinds[idx] = "error: " + err.Error()
				return
			}
			kinds[idx] = action.Kind
		}(i)
	}
	wg.Wait()

	surges := 0
	for _, kind := range kinds {
		switch kind {
		case impl.ActionSurge:
			surges++
		case impl.ActionWait:
		default:
			t.Fatalf("concurrent Step returned %q, want surge or wait", kind)
		}
	}
	if surges != 1 {
		t.Fatalf("concurrent Step applied %d surges, want exactly 1", surges)
	}
	if got := budget.Status().TargetTotal; got != 1 {
		t.Fatalf("target total = %d, want 1 after one effective step", got)
	}
}
