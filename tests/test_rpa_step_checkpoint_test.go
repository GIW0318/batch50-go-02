package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl2-04"
)

func rpaSteps(names ...string) []impl.StepSpec {
	steps := make([]impl.StepSpec, 0, len(names))
	for _, name := range names {
		steps = append(steps, impl.StepSpec{Name: name, EffectKey: "effect-" + name})
	}
	return steps
}

func startRpaFlow(t *testing.T, r *impl.RpaStepCheckpoint, flowID string, names ...string) {
	t.Helper()
	if err := r.StartFlow(flowID, rpaSteps(names...)); err != nil {
		t.Fatalf("start flow %s failed: %v", flowID, err)
	}
}

func runRpaStep(t *testing.T, r *impl.RpaStepCheckpoint, flowID, step string) {
	t.Helper()
	if _, err := r.Begin(flowID, step, "digest-"+step); err != nil {
		t.Fatalf("begin %s failed: %v", step, err)
	}
	if err := r.Complete(flowID, step); err != nil {
		t.Fatalf("complete %s failed: %v", step, err)
	}
}

func TestStartFlowRejectsBlankAndEmpty(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()

	if err := r.StartFlow("   ", rpaSteps("fetch", "transform")); !errors.Is(err, impl.ErrInvalidFlow) {
		t.Fatalf("blank flow error = %v, want ErrInvalidFlow", err)
	}
	if err := r.StartFlow("flow-1", nil); !errors.Is(err, impl.ErrInvalidStep) {
		t.Fatalf("empty steps error = %v, want ErrInvalidStep", err)
	}
	if err := r.StartFlow("flow-1", []impl.StepSpec{{Name: "  ", EffectKey: "e"}}); !errors.Is(err, impl.ErrInvalidStep) {
		t.Fatalf("blank step name error = %v, want ErrInvalidStep", err)
	}
}

func TestStartFlowRejectsDuplicateStepNames(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()

	err := r.StartFlow("flow-1", rpaSteps("open", "open"))
	if !errors.Is(err, impl.ErrDuplicateStep) {
		t.Fatalf("duplicate step error = %v, want ErrDuplicateStep", err)
	}
	if _, err := r.Cursor("flow-1"); !errors.Is(err, impl.ErrUnknownFlow) {
		t.Fatalf("rejected flow cursor error = %v, want ErrUnknownFlow", err)
	}
}

func TestStartFlowRejectsDuplicateFlow(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "submit")

	if err := r.StartFlow("flow-1", rpaSteps("other")); !errors.Is(err, impl.ErrFlowExists) {
		t.Fatalf("duplicate flow error = %v, want ErrFlowExists", err)
	}
}

func TestStepStatusUnknownFlowOrStep(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()

	if _, err := r.StepStatus("ghost", "open"); !errors.Is(err, impl.ErrUnknownFlow) {
		t.Fatalf("unknown flow error = %v, want ErrUnknownFlow", err)
	}
	startRpaFlow(t, r, "flow-1", "open")
	if _, err := r.StepStatus("flow-1", "missing"); !errors.Is(err, impl.ErrUnknownStep) {
		t.Fatalf("unknown step error = %v, want ErrUnknownStep", err)
	}
}

func TestBeginAndCompleteMarksDone(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "submit")

	view, err := r.Begin("flow-1", "open", "digest-open")
	if err != nil {
		t.Fatalf("begin failed: %v", err)
	}
	if view.State != impl.StepRunning {
		t.Fatalf("state after begin = %q, want %q", view.State, impl.StepRunning)
	}
	if view.Attempts != 1 {
		t.Fatalf("attempts after begin = %d, want 1", view.Attempts)
	}
	if view.InputDigest != "digest-open" {
		t.Fatalf("input digest = %q, want digest-open", view.InputDigest)
	}
	if err := r.Complete("flow-1", "open"); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	done, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if done.State != impl.StepDone {
		t.Fatalf("state after complete = %q, want %q", done.State, impl.StepDone)
	}
	cursor, err := r.Cursor("flow-1")
	if err != nil {
		t.Fatalf("cursor failed: %v", err)
	}
	if cursor != 1 {
		t.Fatalf("cursor = %d, want 1", cursor)
	}
}

func TestCompleteWithoutBeginRejected(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open")

	if err := r.Complete("flow-1", "open"); !errors.Is(err, impl.ErrStepNotRunning) {
		t.Fatalf("complete without begin error = %v, want ErrStepNotRunning", err)
	}
	view, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if view.State != impl.StepPending {
		t.Fatalf("state = %q, want %q", view.State, impl.StepPending)
	}
}

func TestBeginTwiceRejected(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open")
	if _, err := r.Begin("flow-1", "open", "digest-1"); err != nil {
		t.Fatalf("first begin failed: %v", err)
	}

	if _, err := r.Begin("flow-1", "open", "digest-2"); !errors.Is(err, impl.ErrStepRunning) {
		t.Fatalf("second begin error = %v, want ErrStepRunning", err)
	}
	view, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if view.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", view.Attempts)
	}
	if view.InputDigest != "digest-1" {
		t.Fatalf("input digest = %q, want digest-1", view.InputDigest)
	}
}

func TestFailMarksFailedAndKeepsDigest(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "submit")
	if _, err := r.Begin("flow-1", "open", "digest-open"); err != nil {
		t.Fatalf("begin failed: %v", err)
	}
	if err := r.Fail("flow-1", "open", "target timeout"); err != nil {
		t.Fatalf("fail failed: %v", err)
	}

	view, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if view.State != impl.StepFailed {
		t.Fatalf("state after fail = %q, want %q", view.State, impl.StepFailed)
	}
	if view.Attempts != 1 {
		t.Fatalf("attempts after fail = %d, want 1", view.Attempts)
	}
	if view.InputDigest != "digest-open" {
		t.Fatalf("input digest after fail = %q, want digest-open", view.InputDigest)
	}
	report, err := r.Resume("flow-1")
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if report.Cursor != 0 {
		t.Fatalf("cursor = %d, want 0", report.Cursor)
	}
	if len(report.Executed) != 2 || report.Executed[0] != "open" || report.Executed[1] != "submit" {
		t.Fatalf("executed = %v, want [open submit]", report.Executed)
	}
}

func TestResumeSkipsDoneSteps(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "fill", "submit", "verify")
	runRpaStep(t, r, "flow-1", "open")
	runRpaStep(t, r, "flow-1", "fill")

	report, err := r.Resume("flow-1")
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if report.FlowID != "flow-1" {
		t.Fatalf("flow id = %q, want flow-1", report.FlowID)
	}
	if report.Cursor != 2 {
		t.Fatalf("cursor = %d, want 2", report.Cursor)
	}
	if len(report.Executed) != 2 || report.Executed[0] != "submit" || report.Executed[1] != "verify" {
		t.Fatalf("executed = %v, want [submit verify]", report.Executed)
	}
	if len(report.Skipped) != 2 || report.Skipped[0] != "open" || report.Skipped[1] != "fill" {
		t.Fatalf("skipped = %v, want [open fill]", report.Skipped)
	}
}

func TestInspectReturnsDeclarationOrder(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "fill", "submit")
	runRpaStep(t, r, "flow-1", "open")

	views, err := r.Inspect("flow-1")
	if err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
	if len(views) != 3 {
		t.Fatalf("views = %d, want 3", len(views))
	}
	wantNames := []string{"open", "fill", "submit"}
	wantStates := []string{impl.StepDone, impl.StepPending, impl.StepPending}
	for i, view := range views {
		if view.Name != wantNames[i] {
			t.Fatalf("view %d name = %q, want %q", i, view.Name, wantNames[i])
		}
		if view.State != wantStates[i] {
			t.Fatalf("view %d state = %q, want %q", i, view.State, wantStates[i])
		}
	}
}

func TestCompensateReversesCompletionOrder(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "fill", "submit")
	runRpaStep(t, r, "flow-1", "open")
	runRpaStep(t, r, "flow-1", "fill")
	runRpaStep(t, r, "flow-1", "submit")

	names, err := r.Compensate("flow-1")
	if err != nil {
		t.Fatalf("compensate failed: %v", err)
	}
	if len(names) != 3 || names[0] != "submit" || names[1] != "fill" || names[2] != "open" {
		t.Fatalf("compensation order = %v, want [submit fill open]", names)
	}
	view, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if view.State != impl.StepCompensated {
		t.Fatalf("state after compensation = %q, want %q", view.State, impl.StepCompensated)
	}
}

func TestCompensateIsIdempotent(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "submit")
	runRpaStep(t, r, "flow-1", "open")
	runRpaStep(t, r, "flow-1", "submit")

	if names, err := r.Compensate("flow-1"); err != nil || len(names) != 2 {
		t.Fatalf("first compensation = %v err=%v, want two names", names, err)
	}
	names, err := r.Compensate("flow-1")
	if err != nil {
		t.Fatalf("second compensation failed: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("second compensation = %v, want empty", names)
	}
}

func TestResumeAllDoneReportsEmptyExecuted(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "submit")
	runRpaStep(t, r, "flow-1", "open")
	runRpaStep(t, r, "flow-1", "submit")

	report, err := r.Resume("flow-1")
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if report.Cursor != 2 {
		t.Fatalf("cursor = %d, want 2", report.Cursor)
	}
	if len(report.Executed) != 0 {
		t.Fatalf("executed = %v, want empty", report.Executed)
	}
	if len(report.Skipped) != 2 || report.Skipped[0] != "open" || report.Skipped[1] != "submit" {
		t.Fatalf("skipped = %v, want [open submit]", report.Skipped)
	}
}

func TestFailThenBeginRetriesStep(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open")
	if _, err := r.Begin("flow-1", "open", "digest-1"); err != nil {
		t.Fatalf("first begin failed: %v", err)
	}
	if err := r.Fail("flow-1", "open", "selector broken"); err != nil {
		t.Fatalf("fail failed: %v", err)
	}
	view, err := r.Begin("flow-1", "open", "digest-2")
	if err != nil {
		t.Fatalf("retry begin failed: %v", err)
	}
	if view.Attempts != 2 {
		t.Fatalf("attempts on retry = %d, want 2", view.Attempts)
	}
	if view.State != impl.StepRunning {
		t.Fatalf("state on retry = %q, want %q", view.State, impl.StepRunning)
	}
	if err := r.Complete("flow-1", "open"); err != nil {
		t.Fatalf("complete on retry failed: %v", err)
	}
	done, err := r.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("step status failed: %v", err)
	}
	if done.State != impl.StepDone || done.Attempts != 2 {
		t.Fatalf("final state = %q attempts %d, want done with 2 attempts", done.State, done.Attempts)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := impl.NewRpaStepCheckpoint()
	startRpaFlow(t, r, "flow-1", "open", "fill", "submit")
	runRpaStep(t, r, "flow-1", "open")

	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewRpaStepCheckpoint()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	cursor, err := restored.Cursor("flow-1")
	if err != nil {
		t.Fatalf("restored cursor failed: %v", err)
	}
	if cursor != 1 {
		t.Fatalf("restored cursor = %d, want 1", cursor)
	}
	view, err := restored.StepStatus("flow-1", "open")
	if err != nil {
		t.Fatalf("restored step status failed: %v", err)
	}
	if view.State != impl.StepDone || view.Attempts != 1 {
		t.Fatalf("restored step = state %q attempts %d, want done with 1 attempt", view.State, view.Attempts)
	}
	report, err := restored.Resume("flow-1")
	if err != nil {
		t.Fatalf("restored resume failed: %v", err)
	}
	if len(report.Executed) != 2 || report.Executed[0] != "fill" || report.Executed[1] != "submit" {
		t.Fatalf("restored executed = %v, want [fill submit]", report.Executed)
	}

	if err := restored.Restore([]byte("not-a-checkpoint-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if cursor, err := restored.Cursor("flow-1"); err != nil || cursor != 1 {
		t.Fatalf("cursor after corrupt restore = %d err=%v, want 1", cursor, err)
	}
}
