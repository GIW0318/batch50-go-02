package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other-05"
)

func newErasureLedger() *impl.ErasureRequestLedger {
	l := impl.NewErasureRequestLedger(impl.LedgerConfig{
		MaxDatasetsPerRequest: 2,
		MaxScopesPerRequest:   2,
		MaxAttempts:           3,
		MaxHolds:              2,
	})
	l.SetNow(100)
	return l
}

func erasureRequest() impl.Request {
	return impl.Request{
		Subject:  "subject-1",
		Datasets: []string{"crm"},
		Reason:   "subject erasure",
		Scopes:   []string{"profile", "events"},
	}
}

func submitErasure(t *testing.T, l *impl.ErasureRequestLedger, req impl.Request) impl.ID {
	t.Helper()
	id, err := l.Submit(req)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if id == "" {
		t.Fatal("Submit returned an empty id")
	}
	return id
}

func TestSubmitRejectsBlankFields(t *testing.T) {
	l := newErasureLedger()

	blankSubject := erasureRequest()
	blankSubject.Subject = " "
	if _, err := l.Submit(blankSubject); !errors.Is(err, impl.ErrBlankSubject) {
		t.Fatalf("blank subject error = %v, want ErrBlankSubject", err)
	}
	blankReason := erasureRequest()
	blankReason.Reason = " "
	if _, err := l.Submit(blankReason); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank reason error = %v, want ErrBlankReason", err)
	}
	noDatasets := erasureRequest()
	noDatasets.Datasets = nil
	if _, err := l.Submit(noDatasets); !errors.Is(err, impl.ErrEmptyDatasets) {
		t.Fatalf("empty datasets error = %v, want ErrEmptyDatasets", err)
	}
}

func TestSubmitRejectsDuplicateDataset(t *testing.T) {
	l := newErasureLedger()

	req := erasureRequest()
	req.Datasets = []string{"crm", "crm"}
	if _, err := l.Submit(req); !errors.Is(err, impl.ErrDuplicateDataset) {
		t.Fatalf("duplicate dataset error = %v, want ErrDuplicateDataset", err)
	}
}

func TestSubmitHonoursRequestLimits(t *testing.T) {
	l := newErasureLedger()

	tooManyDatasets := erasureRequest()
	tooManyDatasets.Datasets = []string{"crm", "billing", "logs"}
	if _, err := l.Submit(tooManyDatasets); !errors.Is(err, impl.ErrDatasetLimit) {
		t.Fatalf("three datasets error = %v, want ErrDatasetLimit", err)
	}
	tooManyScopes := erasureRequest()
	tooManyScopes.Scopes = []string{"profile", "events", "billing"}
	if _, err := l.Submit(tooManyScopes); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("three scopes error = %v, want ErrScopeLimit", err)
	}
}

func TestSubmitIsIdempotentByFingerprint(t *testing.T) {
	l := newErasureLedger()

	first := impl.Request{
		Subject:  "subject-2",
		Datasets: []string{"crm", "billing"},
		Reason:   "first reason",
		Scopes:   []string{"profile"},
	}
	second := impl.Request{
		Subject:  "subject-2",
		Datasets: []string{"billing", "crm"},
		Reason:   "second reason",
		Scopes:   []string{"events"},
	}
	firstID := submitErasure(t, l, first)
	secondID := submitErasure(t, l, second)
	if secondID != firstID {
		t.Fatalf("second submit = %q, want %q", secondID, firstID)
	}
	if got := l.Stats().Requests; got != 1 {
		t.Fatalf("request count = %d, want 1", got)
	}
}

func TestPlanRejectsUnknownRequest(t *testing.T) {
	l := newErasureLedger()

	if _, err := l.Plan("request-missing"); !errors.Is(err, impl.ErrUnknownRequest) {
		t.Fatalf("Plan unknown request error = %v, want ErrUnknownRequest", err)
	}
}

func TestPlanExpandsStepsDeterministically(t *testing.T) {
	l := newErasureLedger()
	req := impl.Request{
		Subject:  "subject-3",
		Datasets: []string{"crm", "billing"},
		Reason:   "subject erasure",
		Scopes:   []string{"profile", "events"},
	}
	id := submitErasure(t, l, req)

	steps, err := l.Plan(id)
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	want := []string{"billing/events", "billing/profile", "crm/events", "crm/profile"}
	if len(steps) != len(want) {
		t.Fatalf("step count = %d, want %d", len(steps), len(want))
	}
	for i, step := range steps {
		if step.Name != want[i] {
			t.Fatalf("step %d name = %q, want %q", i, step.Name, want[i])
		}
		if step.State != impl.StepPending {
			t.Fatalf("step %q state = %q, want pending", step.Name, step.State)
		}
	}
	again, err := l.Plan(id)
	if err != nil {
		t.Fatalf("second Plan failed: %v", err)
	}
	for i, step := range again {
		if step.Name != want[i] {
			t.Fatalf("second plan step %d name = %q, want %q", i, step.Name, want[i])
		}
	}
}

func TestApplyRejectsUnknownStepAndRequest(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	if _, err := l.Apply(id, "nope/scope"); !errors.Is(err, impl.ErrUnknownStep) {
		t.Fatalf("unknown step error = %v, want ErrUnknownStep", err)
	}
	if _, err := l.Apply("request-missing", "crm/profile"); !errors.Is(err, impl.ErrUnknownRequest) {
		t.Fatalf("unknown request error = %v, want ErrUnknownRequest", err)
	}
}

func TestApplyMarksStepDone(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	step, err := l.Apply(id, "crm/profile")
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if step.Name != "crm/profile" || step.State != impl.StepDone || step.Attempts != 1 {
		t.Fatalf("applied step = %+v, want done crm/profile with one attempt", step)
	}
	status, err := l.Status(id)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Done != 1 || status.Total != 2 || status.State != impl.RequestPartial {
		t.Fatalf("status after one apply = %+v, want done 1 total 2 partial", status)
	}
}

func TestHoldRejectsUnknownScopeAndPastWindow(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	if err := l.Hold(id, "unknown", 200); !errors.Is(err, impl.ErrUnknownScope) {
		t.Fatalf("unknown scope hold error = %v, want ErrUnknownScope", err)
	}
	if err := l.Hold(id, "profile", 100); !errors.Is(err, impl.ErrHoldWindow) {
		t.Fatalf("hold at now error = %v, want ErrHoldWindow", err)
	}
	if err := l.Hold(id, "profile", 50); !errors.Is(err, impl.ErrHoldWindow) {
		t.Fatalf("hold in the past error = %v, want ErrHoldWindow", err)
	}
	if err := l.Hold(id, "profile", 200); err != nil {
		t.Fatalf("valid Hold failed: %v", err)
	}
	if err := l.Hold(id, "profile", 300); !errors.Is(err, impl.ErrHoldExists) {
		t.Fatalf("duplicate hold error = %v, want ErrHoldExists", err)
	}
}

func TestHoldHonoursHoldCap(t *testing.T) {
	l := impl.NewErasureRequestLedger(impl.LedgerConfig{MaxDatasetsPerRequest: 2, MaxScopesPerRequest: 2, MaxAttempts: 3, MaxHolds: 1})
	l.SetNow(100)
	id := submitErasure(t, l, erasureRequest())

	if err := l.Hold(id, "profile", 200); err != nil {
		t.Fatalf("first Hold failed: %v", err)
	}
	if err := l.Hold(id, "events", 200); !errors.Is(err, impl.ErrHoldLimit) {
		t.Fatalf("second Hold error = %v, want ErrHoldLimit", err)
	}
}

func TestReleaseClearsHold(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	if err := l.Release(id, "profile"); !errors.Is(err, impl.ErrNoHold) {
		t.Fatalf("release without hold error = %v, want ErrNoHold", err)
	}
	if err := l.Hold(id, "profile", 200); err != nil {
		t.Fatalf("Hold failed: %v", err)
	}
	if err := l.Release(id, "profile"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if err := l.Release(id, "profile"); !errors.Is(err, impl.ErrNoHold) {
		t.Fatalf("second release error = %v, want ErrNoHold", err)
	}
}

func TestStatusReportsCounts(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	status, err := l.Status(id)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.ID != id || status.Total != 2 || status.Done != 0 || status.State != impl.RequestPending {
		t.Fatalf("initial status = %+v, want pending request with two steps", status)
	}
	if _, err := l.Apply(id, "crm/events"); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	partial, err := l.Status(id)
	if err != nil {
		t.Fatalf("Status after apply failed: %v", err)
	}
	if partial.Done != 1 || partial.Total != 2 || partial.State != impl.RequestPartial || partial.Attempts != 1 {
		t.Fatalf("partial status = %+v, want done 1 total 2 partial attempts 1", partial)
	}
}

func TestVerifyIncompleteThenComplete(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	pending, err := l.Verify(id)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if pending.Complete || pending.Total != 2 || pending.Done != 0 {
		t.Fatalf("pending report = %+v, want incomplete with two steps", pending)
	}
	for _, name := range []string{"crm/events", "crm/profile"} {
		if _, err := l.Apply(id, name); err != nil {
			t.Fatalf("Apply(%s) failed: %v", name, err)
		}
	}
	done, err := l.Verify(id)
	if err != nil {
		t.Fatalf("Verify after apply failed: %v", err)
	}
	if !done.Complete || done.Done != 2 || done.Failed != 0 || done.Held != 0 {
		t.Fatalf("completed report = %+v, want complete with two done steps", done)
	}
}

func TestConcurrentApplyIsExclusive(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, done, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.Apply(id, "crm/profile")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrStepDone):
				done++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if ok != 1 || done != workers-1 || other != 0 {
		t.Fatalf("apply results ok=%d done=%d other=%d, want 1/%d/0", ok, done, other, workers-1)
	}
	status, err := l.Status(id)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Done != 1 || status.Attempts != 1 {
		t.Fatalf("status after concurrent apply = %+v, want one done step and one attempt", status)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	l := newErasureLedger()
	id := submitErasure(t, l, erasureRequest())
	if _, err := l.Apply(id, "crm/profile"); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := newErasureLedger()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	status, err := restored.Status(id)
	if err != nil {
		t.Fatalf("restored Status failed: %v", err)
	}
	if status.Done != 1 || status.Total != 2 || status.State != impl.RequestPartial {
		t.Fatalf("restored status = %+v, want done 1 total 2 partial", status)
	}

	if err := restored.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	after, err := restored.Status(id)
	if err != nil {
		t.Fatalf("Status after corrupt restore failed: %v", err)
	}
	if after.Done != 1 {
		t.Fatalf("corrupt restore changed done count to %d, want 1", after.Done)
	}
}
