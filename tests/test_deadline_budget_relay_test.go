package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server-05"
)

var relayBase = time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC)

func relayConfig() impl.RelayConfig {
	return impl.RelayConfig{
		MaxSpans:     8,
		MaxChildren:  4,
		MaxReasonLen: 64,
		MaxBudget:    time.Hour,
	}
}

func newRelay(t *testing.T) *impl.DeadlineBudgetRelay {
	t.Helper()
	r := impl.NewDeadlineBudgetRelay(relayConfig())
	if err := r.SetClock(func() time.Time { return relayBase }); err != nil {
		t.Fatalf("SetClock: %v", err)
	}
	return r
}

func mustStartRoot(t *testing.T, r *impl.DeadlineBudgetRelay, budget time.Duration) impl.Span {
	t.Helper()
	s, err := r.Start(impl.Context{Tenant: "acme", Request: "req-1"}, budget)
	if err != nil {
		t.Fatalf("Start(%v): %v", budget, err)
	}
	return s
}

func mustChild(t *testing.T, r *impl.DeadlineBudgetRelay, parent impl.Span, reserve time.Duration) impl.Span {
	t.Helper()
	s, err := r.Child(parent, reserve)
	if err != nil {
		t.Fatalf("Child(%v): %v", reserve, err)
	}
	return s
}

func TestStartRejectsBlankRequest(t *testing.T) {
	r := impl.NewDeadlineBudgetRelay(relayConfig())
	if _, err := r.Start(impl.Context{Tenant: "acme"}, time.Minute); !errors.Is(err, impl.ErrBadContext) {
		t.Fatalf("blank request error = %v, want ErrBadContext", err)
	}
	if _, err := r.Start(impl.Context{Tenant: "acme", Request: "   "}, time.Minute); !errors.Is(err, impl.ErrBadContext) {
		t.Fatalf("spaces only request error = %v, want ErrBadContext", err)
	}
}

func TestStartRejectsNonPositiveBudget(t *testing.T) {
	r := impl.NewDeadlineBudgetRelay(relayConfig())
	if _, err := r.Start(impl.Context{Request: "req-1"}, 0); !errors.Is(err, impl.ErrBadBudget) {
		t.Fatalf("zero budget error = %v, want ErrBadBudget", err)
	}
	if _, err := r.Start(impl.Context{Request: "req-1"}, -time.Second); !errors.Is(err, impl.ErrBadBudget) {
		t.Fatalf("negative budget error = %v, want ErrBadBudget", err)
	}
}

func TestStartRejectsBudgetOverLimit(t *testing.T) {
	r := impl.NewDeadlineBudgetRelay(impl.RelayConfig{
		MaxSpans:     8,
		MaxChildren:  4,
		MaxReasonLen: 64,
		MaxBudget:    time.Hour,
	})
	if _, err := r.Start(impl.Context{Request: "req-1"}, 2*time.Hour); !errors.Is(err, impl.ErrBadBudget) {
		t.Fatalf("budget over the cap = %v, want ErrBadBudget", err)
	}
}

func TestStartReturnsActiveRootSpan(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 90*time.Second)
	if root.ID == "" || root.Parent != "" || root.Depth != 0 {
		t.Fatalf("root span = %+v, want a top level span with an id", root)
	}
	if root.State != impl.SpanActive {
		t.Fatalf("root state = %q, want %q", root.State, impl.SpanActive)
	}
	if root.Budget != 90*time.Second || root.Reserved != 0 {
		t.Fatalf("root budget = %v reserved = %v, want 90s and 0", root.Budget, root.Reserved)
	}
	if !root.Deadline.Equal(relayBase.Add(90 * time.Second)) {
		t.Fatalf("root deadline = %v, want %v", root.Deadline, relayBase.Add(90*time.Second))
	}
	if _, ok := r.Span(root.ID); !ok {
		t.Fatal("started span is not queryable by id")
	}
}

func TestChildSubtractsReserveFromDeadline(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	child := mustChild(t, r, root, 25*time.Second)
	if child.Parent != root.ID || child.Depth != 1 {
		t.Fatalf("child = %+v, want parent %q at depth 1", child, root.ID)
	}
	if child.State != impl.SpanActive {
		t.Fatalf("child state = %q, want %q", child.State, impl.SpanActive)
	}
	want := root.Deadline.Add(-25 * time.Second)
	if !child.Deadline.Equal(want) {
		t.Fatalf("child deadline = %v, want %v", child.Deadline, want)
	}
}

func TestChildRejectsReserveBeyondRemaining(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	if _, err := r.Child(root, 120*time.Second); !errors.Is(err, impl.ErrReserveExceeds) {
		t.Fatalf("reserve beyond remaining = %v, want ErrReserveExceeds", err)
	}
	if _, err := r.Child(root, 0); !errors.Is(err, impl.ErrBadDuration) {
		t.Fatalf("zero reserve = %v, want ErrBadDuration", err)
	}
	if got := len(r.Children(root)); got != 0 {
		t.Fatalf("rejected derivations left %d children behind", got)
	}
}

func TestRemainingClampsAtZeroAfterDeadline(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	remaining, err := r.Remaining(root, relayBase.Add(40*time.Second))
	if err != nil {
		t.Fatalf("Remaining before deadline: %v", err)
	}
	if remaining != 60*time.Second {
		t.Fatalf("remaining = %v, want 60s", remaining)
	}
	remaining, err = r.Remaining(root, relayBase.Add(150*time.Second))
	if err != nil {
		t.Fatalf("Remaining after deadline: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining past the deadline = %v, want 0", remaining)
	}
}

func TestRemainingIgnoresClockRollback(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	first, err := r.Remaining(root, relayBase.Add(40*time.Second))
	if err != nil || first != 60*time.Second {
		t.Fatalf("first Remaining = %v err=%v, want 60s", first, err)
	}
	rolled, err := r.Remaining(root, relayBase.Add(10*time.Second))
	if err != nil {
		t.Fatalf("Remaining after rollback: %v", err)
	}
	if rolled != 60*time.Second {
		t.Fatalf("remaining after a clock rollback = %v, want the monotonic 60s", rolled)
	}
	later, err := r.Remaining(root, relayBase.Add(70*time.Second))
	if err != nil || later != 30*time.Second {
		t.Fatalf("Remaining after progress = %v err=%v, want 30s", later, err)
	}
}

func TestReserveRejectsNonPositiveDuration(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	if err := r.Reserve(root, 0); !errors.Is(err, impl.ErrBadDuration) {
		t.Fatalf("zero reserve = %v, want ErrBadDuration", err)
	}
	if err := r.Reserve(root, -5*time.Second); !errors.Is(err, impl.ErrBadDuration) {
		t.Fatalf("negative reserve = %v, want ErrBadDuration", err)
	}
}

func TestReserveRejectsOverdraft(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	if err := r.Reserve(root, 80*time.Second); err != nil {
		t.Fatalf("Reserve(80s): %v", err)
	}
	if err := r.Reserve(root, 30*time.Second); !errors.Is(err, impl.ErrReserveExceeds) {
		t.Fatalf("reserve past the budget = %v, want ErrReserveExceeds", err)
	}
	stored, ok := r.Span(root.ID)
	if !ok || stored.Reserved != 80*time.Second {
		t.Fatalf("reserved after rejected overdraft = %v ok=%v, want 80s", stored.Reserved, ok)
	}
}

func TestCancelCascadesToDescendants(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	first := mustChild(t, r, root, 10*time.Second)
	second := mustChild(t, r, root, 10*time.Second)
	grandchild := mustChild(t, r, first, 5*time.Second)
	if err := r.Cancel(root, "client_gone"); err != nil {
		t.Fatalf("Cancel root: %v", err)
	}
	for _, s := range []impl.Span{root, first, second, grandchild} {
		stored, ok := r.Span(s.ID)
		if !ok {
			t.Fatalf("span %q disappeared after cancel", s.ID)
		}
		if stored.State != impl.SpanCancelled {
			t.Fatalf("span %q state = %q, want %q", s.ID, stored.State, impl.SpanCancelled)
		}
		if stored.CancelReason != "client_gone" {
			t.Fatalf("span %q reason = %q, want client_gone", s.ID, stored.CancelReason)
		}
	}
}

func TestCancelIsIdempotent(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	child := mustChild(t, r, root, 10*time.Second)
	if err := r.Cancel(child, "superseded"); err != nil {
		t.Fatalf("first Cancel: %v", err)
	}
	if err := r.Cancel(child, "superseded"); err != nil {
		t.Fatalf("repeated Cancel = %v, want idempotent nil", err)
	}
	stored, ok := r.Span(child.ID)
	if !ok || stored.State != impl.SpanCancelled || stored.CancelReason != "superseded" {
		t.Fatalf("cancelled span = %+v ok=%v", stored, ok)
	}
	if got := r.Stats().Cancelled; got != 1 {
		t.Fatalf("cancelled counter = %d, want 1 for a repeated cancel", got)
	}
}

func TestExpiredComparesDeadline(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	if r.Expired(root, relayBase.Add(50*time.Second)) {
		t.Fatal("span reported expired before its deadline")
	}
	if !r.Expired(root, relayBase.Add(100*time.Second)) {
		t.Fatal("span not expired at its deadline")
	}
	if !r.Expired(root, relayBase.Add(500*time.Second)) {
		t.Fatal("span not expired well past its deadline")
	}
}

func TestFinishRejectsDoubleFinish(t *testing.T) {
	r := newRelay(t)
	root := mustStartRoot(t, r, 100*time.Second)
	if err := r.Finish(root, "ok"); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if err := r.Finish(root, "ok"); !errors.Is(err, impl.ErrSpanFinished) {
		t.Fatalf("second Finish = %v, want ErrSpanFinished", err)
	}
	stored, ok := r.Span(root.ID)
	if !ok || stored.State != impl.SpanFinished || stored.Outcome != "ok" {
		t.Fatalf("finished span = %+v ok=%v", stored, ok)
	}
}

func TestConcurrentChildrenRespectSpanLimit(t *testing.T) {
	r := impl.NewDeadlineBudgetRelay(impl.RelayConfig{
		MaxSpans:     5,
		MaxChildren:  10,
		MaxReasonLen: 64,
		MaxBudget:    time.Hour,
	})
	if err := r.SetClock(func() time.Time { return relayBase }); err != nil {
		t.Fatalf("SetClock: %v", err)
	}
	root := mustStartRoot(t, r, 100*time.Second)
	const attempts = 10
	errs := make([]error, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := r.Child(root, time.Second)
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()
	success, limited := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrLimitExceeded):
			limited++
		default:
			t.Fatalf("unexpected child error: %v", err)
		}
	}
	if success != 4 || limited != attempts-4 {
		t.Fatalf("children accepted = %d limited = %d, want 4 and %d", success, limited, attempts-4)
	}
	if got := len(r.Children(root)); got != 4 {
		t.Fatalf("children after the race = %d, want 4", got)
	}
}
