package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-sre-01"
)

func near(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-6
}

func newBurnLedger() *impl.SloBurnLedger {
	return impl.NewSloBurnLedger(impl.Limits{
		MaxSLOs:         4,
		MaxWindows:      3,
		MaxObservations: 512,
		UnfreezeWindows: 2,
	})
}

func burnFixture(t *testing.T) *impl.SloBurnLedger {
	t.Helper()
	l := newBurnLedger()
	if err := l.DefineSLO("api-latency", 0.9); err != nil {
		t.Fatalf("DefineSLO api-latency: %v", err)
	}
	ws := []impl.Window{
		{Name: "1h", Seconds: 3600, Threshold: 2, Long: true},
		{Name: "5m", Seconds: 300, Threshold: 2},
	}
	if err := l.SetWindows("api-latency", ws); err != nil {
		t.Fatalf("SetWindows api-latency: %v", err)
	}
	return l
}

func mustObserve(t *testing.T, l *impl.SloBurnLedger, good, total, at int64) {
	t.Helper()
	if err := l.Observe("api-latency", good, total, at); err != nil {
		t.Fatalf("Observe(good=%d total=%d at=%d): %v", good, total, at, err)
	}
}

func TestDefineSLORejectsBlankName(t *testing.T) {
	l := newBurnLedger()
	if err := l.DefineSLO("   ", 0.99); !errors.Is(err, impl.ErrBlankSLO) {
		t.Fatalf("blank name error = %v, want ErrBlankSLO", err)
	}
	if names := l.SLONames(); len(names) != 0 {
		t.Fatalf("rejected name left %v registered", names)
	}
}

func TestDefineSLORejectsTargetOutsideOpenUnitInterval(t *testing.T) {
	l := newBurnLedger()
	for _, target := range []float64{0, 1, 1.5, -0.2} {
		if err := l.DefineSLO("api-latency", target); !errors.Is(err, impl.ErrInvalidTarget) {
			t.Fatalf("target %v error = %v, want ErrInvalidTarget", target, err)
		}
	}
	if err := l.DefineSLO("api-latency", 0.95); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
}

func TestDefineSLORejectsDuplicateName(t *testing.T) {
	l := burnFixture(t)
	if err := l.DefineSLO("api-latency", 0.95); !errors.Is(err, impl.ErrSLOExists) {
		t.Fatalf("duplicate error = %v, want ErrSLOExists", err)
	}
	names := l.SLONames()
	if len(names) != 1 || names[0] != "api-latency" {
		t.Fatalf("names = %v, want exactly [api-latency]", names)
	}
}

func TestDefineSLOEnforcesLimit(t *testing.T) {
	l := impl.NewSloBurnLedger(impl.Limits{MaxSLOs: 1, MaxWindows: 2, MaxObservations: 64, UnfreezeWindows: 1})
	if err := l.DefineSLO("api-latency", 0.9); err != nil {
		t.Fatalf("first DefineSLO: %v", err)
	}
	if err := l.DefineSLO("worker-retry", 0.9); !errors.Is(err, impl.ErrSLOLimit) {
		t.Fatalf("second error = %v, want ErrSLOLimit", err)
	}
	if names := l.SLONames(); len(names) != 1 {
		t.Fatalf("names = %v, want one entry", names)
	}
}

func TestSetWindowsRejectsInvalidDefinition(t *testing.T) {
	l := burnFixture(t)
	if err := l.SetWindows("api-latency", nil); !errors.Is(err, impl.ErrInvalidWindows) {
		t.Fatalf("empty window list error = %v, want ErrInvalidWindows", err)
	}
	zero := []impl.Window{{Name: "1h", Seconds: 0, Threshold: 2, Long: true}}
	if err := l.SetWindows("api-latency", zero); !errors.Is(err, impl.ErrInvalidWindows) {
		t.Fatalf("zero seconds error = %v, want ErrInvalidWindows", err)
	}
	dup := []impl.Window{
		{Name: "1h", Seconds: 3600, Threshold: 2, Long: true},
		{Name: "1h", Seconds: 300, Threshold: 2},
	}
	if err := l.SetWindows("api-latency", dup); !errors.Is(err, impl.ErrInvalidWindows) {
		t.Fatalf("duplicate window name error = %v, want ErrInvalidWindows", err)
	}
	good := []impl.Window{{Name: "1h", Seconds: 60, Threshold: 2}}
	if err := l.SetWindows("ghost", good); !errors.Is(err, impl.ErrSLONotFound) {
		t.Fatalf("unknown slo error = %v, want ErrSLONotFound", err)
	}
}

func TestSetWindowsEnforcesLimit(t *testing.T) {
	l := impl.NewSloBurnLedger(impl.Limits{MaxSLOs: 2, MaxWindows: 1, MaxObservations: 64, UnfreezeWindows: 1})
	if err := l.DefineSLO("api-latency", 0.9); err != nil {
		t.Fatalf("DefineSLO: %v", err)
	}
	ws := []impl.Window{
		{Name: "1h", Seconds: 3600, Threshold: 2, Long: true},
		{Name: "5m", Seconds: 300, Threshold: 2},
	}
	if err := l.SetWindows("api-latency", ws); !errors.Is(err, impl.ErrWindowLimit) {
		t.Fatalf("window limit error = %v, want ErrWindowLimit", err)
	}
}

func TestObserveRejectsInvalidCounts(t *testing.T) {
	l := burnFixture(t)
	if err := l.Observe("api-latency", 20, 10, 100); !errors.Is(err, impl.ErrInvalidCounts) {
		t.Fatalf("good greater than total error = %v, want ErrInvalidCounts", err)
	}
	if err := l.Observe("api-latency", -1, 10, 100); !errors.Is(err, impl.ErrInvalidCounts) {
		t.Fatalf("negative good error = %v, want ErrInvalidCounts", err)
	}
	if err := l.Observe("api-latency", 1, 10, -5); !errors.Is(err, impl.ErrInvalidCounts) {
		t.Fatalf("negative timestamp error = %v, want ErrInvalidCounts", err)
	}
	if err := l.Observe("ghost", 1, 10, 100); !errors.Is(err, impl.ErrSLONotFound) {
		t.Fatalf("unknown slo error = %v, want ErrSLONotFound", err)
	}
}

func TestObserveKeepsNewestWithinLimit(t *testing.T) {
	l := impl.NewSloBurnLedger(impl.Limits{MaxSLOs: 2, MaxWindows: 2, MaxObservations: 3, UnfreezeWindows: 1})
	if err := l.DefineSLO("api-latency", 0.9); err != nil {
		t.Fatalf("DefineSLO: %v", err)
	}
	if err := l.SetWindows("api-latency", []impl.Window{{Name: "1h", Seconds: 3600, Threshold: 2, Long: true}}); err != nil {
		t.Fatalf("SetWindows: %v", err)
	}
	for i := int64(0); i < 4; i++ {
		mustObserve(t, l, 9, 10, 100+i*10)
	}
	obs, err := l.Observations("api-latency")
	if err != nil {
		t.Fatalf("Observations: %v", err)
	}
	if len(obs) != 3 {
		t.Fatalf("retained %d observations, want 3", len(obs))
	}
	if obs[0].At != 110 {
		t.Fatalf("oldest retained sample at %d, want 110", obs[0].At)
	}
	budget, err := l.Budget("api-latency", 200)
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.Total != 30 {
		t.Fatalf("budget total = %d, want 30 after eviction", budget.Total)
	}
}

func TestBurnReportsWindowRates(t *testing.T) {
	l := burnFixture(t)
	mustObserve(t, l, 50, 100, 1000)
	rates, err := l.Burn("api-latency", 1001)
	if err != nil {
		t.Fatalf("Burn: %v", err)
	}
	if len(rates) != 2 {
		t.Fatalf("got %d rates, want 2", len(rates))
	}
	byWindow := map[string]impl.Rate{}
	for _, r := range rates {
		byWindow[r.Window] = r
	}
	for _, name := range []string{"1h", "5m"} {
		r, ok := byWindow[name]
		if !ok {
			t.Fatalf("window %q missing from %v", name, rates)
		}
		if r.Total != 100 || r.Failed != 50 {
			t.Fatalf("window %q total/failed = %d/%d, want 100/50", name, r.Total, r.Failed)
		}
		if !near(r.BurnRate, 5) {
			t.Fatalf("window %q burn rate = %v, want 5", name, r.BurnRate)
		}
		if !r.Exceeded {
			t.Fatalf("window %q not marked exceeded", name)
		}
	}
}

func TestStateFreezesWhenBothWindowsBreach(t *testing.T) {
	l := burnFixture(t)
	mustObserve(t, l, 50, 100, 1000)
	st, err := l.State("api-latency", 1001)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if !st.Frozen {
		t.Fatalf("state = %+v, want frozen after both windows breached", st)
	}
	if st.Reason != impl.ReasonBurnRate {
		t.Fatalf("reason = %q, want %q", st.Reason, impl.ReasonBurnRate)
	}
	if st.FreezeSeq != 1 {
		t.Fatalf("freeze seq = %d, want 1", st.FreezeSeq)
	}
}

func TestFreezeRequiresReasonAndBumpsSeq(t *testing.T) {
	l := burnFixture(t)
	if err := l.Freeze("api-latency", "  "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank reason error = %v, want ErrBlankReason", err)
	}
	if err := l.Freeze("ghost", "release weekend"); !errors.Is(err, impl.ErrSLONotFound) {
		t.Fatalf("unknown slo error = %v, want ErrSLONotFound", err)
	}
	if err := l.Freeze("api-latency", "release weekend"); err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	if err := l.Freeze("api-latency", "capacity drill"); err != nil {
		t.Fatalf("second Freeze: %v", err)
	}
	st, err := l.State("api-latency", 1000)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if !st.Frozen || st.Reason != "capacity drill" || st.FreezeSeq != 2 {
		t.Fatalf("state = %+v, want frozen twice with latest reason", st)
	}
}

func TestUnfreezeKeepsConsumedBudget(t *testing.T) {
	l := burnFixture(t)
	mustObserve(t, l, 95, 100, 1000)
	if err := l.Freeze("api-latency", "release window"); err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	if err := l.Unfreeze("api-latency"); err != nil {
		t.Fatalf("Unfreeze: %v", err)
	}
	st, err := l.State("api-latency", 1001)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if st.Frozen {
		t.Fatalf("state = %+v, want unfrozen", st)
	}
	budget, err := l.Budget("api-latency", 1001)
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if !near(budget.Consumed, 0.5) {
		t.Fatalf("consumed = %v, want 0.5 to survive unfreeze", budget.Consumed)
	}
	if err := l.Unfreeze("ghost"); !errors.Is(err, impl.ErrSLONotFound) {
		t.Fatalf("unknown slo error = %v, want ErrSLONotFound", err)
	}
}

func TestBudgetConsumesFailureRatio(t *testing.T) {
	l := burnFixture(t)
	mustObserve(t, l, 95, 100, 1000)
	budget, err := l.Budget("api-latency", 1001)
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.Target != 0.9 || budget.Total != 100 || budget.Failed != 5 {
		t.Fatalf("budget = %+v, want target 0.9 total 100 failed 5", budget)
	}
	if !near(budget.Allowed, 10) {
		t.Fatalf("allowed = %v, want 10", budget.Allowed)
	}
	if !near(budget.Remaining, 5) {
		t.Fatalf("remaining = %v, want 5", budget.Remaining)
	}
	if !near(budget.Consumed, 0.5) {
		t.Fatalf("consumed = %v, want 0.5", budget.Consumed)
	}
}

func TestSnapshotRestoreKeepsFreezeAndBudget(t *testing.T) {
	l := burnFixture(t)
	mustObserve(t, l, 95, 100, 1000)
	if err := l.Freeze("api-latency", "release window"); err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newBurnLedger()
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	names := other.SLONames()
	if len(names) != 1 || names[0] != "api-latency" {
		t.Fatalf("names = %v, want [api-latency]", names)
	}
	st, err := other.State("api-latency", 1001)
	if err != nil {
		t.Fatalf("State after restore: %v", err)
	}
	if !st.Frozen || st.FreezeSeq != 1 {
		t.Fatalf("state = %+v, want frozen with seq 1", st)
	}
	budget, err := other.Budget("api-latency", 1001)
	if err != nil {
		t.Fatalf("Budget after restore: %v", err)
	}
	if !near(budget.Consumed, 0.5) || budget.Total != 100 {
		t.Fatalf("budget = %+v, want consumed 0.5 over total 100", budget)
	}
	obs, err := other.Observations("api-latency")
	if err != nil {
		t.Fatalf("Observations after restore: %v", err)
	}
	if len(obs) != 1 || obs[0].Good != 95 || obs[0].Total != 100 {
		t.Fatalf("observations = %+v, want one 95/100 sample", obs)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	l := burnFixture(t)
	if err := l.Restore([]byte("{not a ledger")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	names := l.SLONames()
	if len(names) != 1 || names[0] != "api-latency" {
		t.Fatalf("names after failed restore = %v, want intact", names)
	}
}
