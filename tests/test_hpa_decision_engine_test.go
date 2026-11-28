package task

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-cloud-02"
)

var hpaNow = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

func hpaLimits() impl.Limits {
	return impl.Limits{
		MaxSamplesPerMetric: 64,
		MaxPolicies:         4,
		MaxWindow:           30 * time.Minute,
		MaxReplicas:         50,
	}
}

func newHPA(t *testing.T) *impl.HpaDecisionEngine {
	t.Helper()
	engine := impl.NewHpaDecisionEngine(hpaLimits())
	if err := engine.SetBounds(1, 20); err != nil {
		t.Fatalf("SetBounds failed: %v", err)
	}
	if err := engine.SetTolerance(0.1); err != nil {
		t.Fatalf("SetTolerance failed: %v", err)
	}
	if err := engine.SetReplicas(4); err != nil {
		t.Fatalf("SetReplicas failed: %v", err)
	}
	return engine
}

func TestSetBoundsRejectsInvalidRange(t *testing.T) {
	engine := impl.NewHpaDecisionEngine(hpaLimits())

	if err := engine.SetBounds(-1, 4); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("negative min error = %v, want ErrInvalidBounds", err)
	}
	if err := engine.SetBounds(6, 4); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("min above max error = %v, want ErrInvalidBounds", err)
	}
	if err := engine.SetBounds(1, 500); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("max above configured ceiling error = %v, want ErrInvalidBounds", err)
	}
	if err := engine.SetBounds(1, 20); err != nil {
		t.Fatalf("SetBounds(1, 20) failed: %v", err)
	}
}

func TestSetToleranceRangeAndHold(t *testing.T) {
	engine := newHPA(t)

	if err := engine.SetTolerance(-0.1); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("negative tolerance error = %v, want ErrInvalidTolerance", err)
	}
	if err := engine.SetTolerance(0.9); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("oversized tolerance error = %v, want ErrInvalidTolerance", err)
	}
	if err := engine.SetTolerance(0.5); err != nil {
		t.Fatalf("SetTolerance(0.5) failed: %v", err)
	}
	if err := engine.Observe("cpu", 120, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	desired, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 4 {
		t.Fatalf("desired replicas = %d, want 4 while ratio is inside tolerance", desired)
	}
	decision, err := engine.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Direction != impl.DirectionNone {
		t.Fatalf("direction = %q, want %q", decision.Direction, impl.DirectionNone)
	}
	if decision.Reason != impl.ReasonTolerance {
		t.Fatalf("reason = %q, want %q", decision.Reason, impl.ReasonTolerance)
	}
}

func TestSetWindowRejectsInvalidKind(t *testing.T) {
	engine := newHPA(t)

	if err := engine.SetWindow("vertical", time.Minute); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("unknown window kind error = %v, want ErrInvalidWindow", err)
	}
	if err := engine.SetWindow(impl.KindScaleUp, -time.Minute); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("negative window error = %v, want ErrInvalidWindow", err)
	}
	if err := engine.SetWindow(impl.KindScaleDown, time.Hour); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("window above configured ceiling error = %v, want ErrInvalidWindow", err)
	}
	if err := engine.SetWindow(impl.KindScaleUp, 10*time.Minute); err != nil {
		t.Fatalf("SetWindow(scale_up, 10m) failed: %v", err)
	}
}

func TestObserveRejectsInvalidSample(t *testing.T) {
	engine := newHPA(t)

	if err := engine.Observe("", 100, 100, hpaNow); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("blank metric error = %v, want ErrInvalidSample", err)
	}
	if err := engine.Observe("cpu", -1, 100, hpaNow); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("negative current error = %v, want ErrInvalidSample", err)
	}
	if err := engine.Observe("cpu", 100, math.NaN(), hpaNow); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("NaN target error = %v, want ErrInvalidSample", err)
	}
	if err := engine.Observe("cpu", 100, 0, hpaNow); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("zero target error = %v, want ErrInvalidSample", err)
	}
	if err := engine.Observe("cpu", 100, 100, time.Time{}); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("zero sample time error = %v, want ErrInvalidSample", err)
	}
}

func TestObserveRejectedWhileFrozen(t *testing.T) {
	engine := newHPA(t)

	if err := engine.Freeze("cost review"); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	if err := engine.Observe("cpu", 100, 100, hpaNow); !errors.Is(err, impl.ErrFrozen) {
		t.Fatalf("observe while frozen error = %v, want ErrFrozen", err)
	}
}

func TestSampleLimitEnforced(t *testing.T) {
	limits := hpaLimits()
	limits.MaxSamplesPerMetric = 3
	engine := impl.NewHpaDecisionEngine(limits)
	if err := engine.SetBounds(1, 20); err != nil {
		t.Fatalf("SetBounds failed: %v", err)
	}
	if err := engine.SetReplicas(2); err != nil {
		t.Fatalf("SetReplicas failed: %v", err)
	}

	for i := 0; i < 3; i++ {
		if err := engine.Observe("cpu", 100, 100, hpaNow.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("sample %d rejected: %v", i, err)
		}
	}
	if err := engine.Observe("cpu", 100, 100, hpaNow.Add(4*time.Second)); !errors.Is(err, impl.ErrSampleLimit) {
		t.Fatalf("sample over limit error = %v, want ErrSampleLimit", err)
	}
	if got := len(engine.Samples("cpu")); got != 3 {
		t.Fatalf("stored samples = %d, want 3", got)
	}
}

func TestDesiredRoundsUpRatio(t *testing.T) {
	engine := newHPA(t)
	if err := engine.Observe("cpu", 180, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	desired, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 8 {
		t.Fatalf("desired replicas = %d, want 8 for ratio 1.8 on 4 replicas", desired)
	}
	decision, err := engine.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Direction != impl.DirectionUp || decision.Change != 4 {
		t.Fatalf("decision = %+v, want direction up with change 4", decision)
	}
}

func TestDesiredClampsToBounds(t *testing.T) {
	high := newHPA(t)
	if err := high.Observe("cpu", 1000, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	desired, err := high.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 20 {
		t.Fatalf("desired replicas = %d, want upper bound 20", desired)
	}
	decision, err := high.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Reason != impl.ReasonClampedMax {
		t.Fatalf("reason = %q, want %q", decision.Reason, impl.ReasonClampedMax)
	}

	low := newHPA(t)
	if err := low.Observe("cpu", 1, 1000, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	desired, err = low.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 1 {
		t.Fatalf("desired replicas = %d, want lower bound 1", desired)
	}
	decision, err = low.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Reason != impl.ReasonClampedMin {
		t.Fatalf("reason = %q, want %q", decision.Reason, impl.ReasonClampedMin)
	}
}

func TestDesiredUsesUpWindowRecommendation(t *testing.T) {
	engine := newHPA(t)
	if err := engine.SetWindow(impl.KindScaleUp, 10*time.Minute); err != nil {
		t.Fatalf("SetWindow failed: %v", err)
	}
	if err := engine.Observe("cpu", 150, 100, hpaNow.Add(-8*time.Minute)); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := engine.Observe("cpu", 250, 100, hpaNow.Add(-2*time.Minute)); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}

	desired, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 6 {
		t.Fatalf("desired replicas = %d, want 6 from the smallest up recommendation in window", desired)
	}
}

func TestAddPolicyRejectsInvalidPolicy(t *testing.T) {
	engine := newHPA(t)

	if err := engine.AddPolicy("vertical", impl.SelectMax, 1, time.Minute); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("unknown policy kind error = %v, want ErrInvalidPolicy", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, "median", 1, time.Minute); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("unknown select rule error = %v, want ErrInvalidPolicy", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMax, 0, time.Minute); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("zero policy value error = %v, want ErrInvalidPolicy", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMax, 1, 0); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("zero policy period error = %v, want ErrInvalidPolicy", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMax, 1, time.Minute); err != nil {
		t.Fatalf("AddPolicy(max, 1) failed: %v", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMin, 2, time.Minute); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("mixed select rule error = %v, want ErrInvalidPolicy", err)
	}
	if err := engine.AddPolicy(impl.KindScaleDown, impl.SelectMax, 1, time.Minute); err != nil {
		t.Fatalf("AddPolicy(scale_down) failed: %v", err)
	}
}

func TestPolicyCapsChangePerPeriod(t *testing.T) {
	engine := newHPA(t)
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMax, 1, time.Minute); err != nil {
		t.Fatalf("first policy failed: %v", err)
	}
	if err := engine.AddPolicy(impl.KindScaleUp, impl.SelectMax, 2, time.Minute); err != nil {
		t.Fatalf("second policy failed: %v", err)
	}
	if err := engine.Observe("cpu", 300, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	desired, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	if desired != 6 {
		t.Fatalf("desired replicas = %d, want 6 after the largest policy caps change at 2", desired)
	}
	decision, err := engine.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Change != 2 {
		t.Fatalf("change = %d, want 2", decision.Change)
	}
	if decision.Policies != 2 {
		t.Fatalf("policies counted = %d, want 2", decision.Policies)
	}
}

func TestFreezeAndUnfreeze(t *testing.T) {
	engine := newHPA(t)
	if err := engine.Observe("cpu", 200, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	if err := engine.Freeze("  "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank freeze reason error = %v, want ErrBlankReason", err)
	}
	if err := engine.Freeze("cost review"); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	desired, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired while frozen failed: %v", err)
	}
	if desired != 4 {
		t.Fatalf("desired replicas while frozen = %d, want current 4", desired)
	}
	decision, err := engine.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if !decision.Frozen || decision.Reason != impl.ReasonFrozen {
		t.Fatalf("decision = %+v, want frozen with frozen reason", decision)
	}

	if err := engine.Unfreeze(); err != nil {
		t.Fatalf("Unfreeze failed: %v", err)
	}
	desired, err = engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired after unfreeze failed: %v", err)
	}
	if desired != 8 {
		t.Fatalf("desired replicas after unfreeze = %d, want 8", desired)
	}
}

func TestExplainReportsDecision(t *testing.T) {
	engine := newHPA(t)
	if err := engine.Observe("cpu", 160, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	want, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}
	decision, err := engine.Explain()
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if decision.Desired != want {
		t.Fatalf("explained desired = %d, want %d", decision.Desired, want)
	}
	if decision.Current != 4 {
		t.Fatalf("explained current = %d, want 4", decision.Current)
	}
	if decision.Metric != "cpu" {
		t.Fatalf("explained metric = %q, want cpu", decision.Metric)
	}
	if decision.Direction != impl.DirectionUp {
		t.Fatalf("explained direction = %q, want %q", decision.Direction, impl.DirectionUp)
	}
	if decision.Change != 3 {
		t.Fatalf("explained change = %d, want 3", decision.Change)
	}
}

func TestSnapshotRestorePreservesSamples(t *testing.T) {
	engine := newHPA(t)
	if err := engine.Observe("cpu", 150, 100, hpaNow.Add(-2*time.Minute)); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := engine.Observe("cpu", 250, 100, hpaNow.Add(-time.Minute)); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	want, err := engine.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired failed: %v", err)
	}

	blob, err := engine.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(blob) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewHpaDecisionEngine(hpaLimits())
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := len(restored.Samples("cpu")); got != 2 {
		t.Fatalf("restored samples = %d, want 2", got)
	}
	got, err := restored.Desired(hpaNow)
	if err != nil {
		t.Fatalf("Desired after restore failed: %v", err)
	}
	if got != want {
		t.Fatalf("restored desired = %d, want %d", got, want)
	}

	if err := restored.Restore([]byte("not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := len(restored.Samples("cpu")); got != 2 {
		t.Fatalf("samples after corrupt restore = %d, want 2", got)
	}
}

func TestConcurrentObserveKeepsSamplesConsistent(t *testing.T) {
	limits := hpaLimits()
	limits.MaxSamplesPerMetric = 100
	engine := impl.NewHpaDecisionEngine(limits)
	if err := engine.SetBounds(1, 20); err != nil {
		t.Fatalf("SetBounds failed: %v", err)
	}
	if err := engine.SetReplicas(4); err != nil {
		t.Fatalf("SetReplicas failed: %v", err)
	}

	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = engine.Observe("cpu", 100, 100, hpaNow.Add(time.Duration(idx)*time.Second))
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Observe %d failed: %v", i, err)
		}
	}
	if got := len(engine.Samples("cpu")); got != workers {
		t.Fatalf("stored samples = %d, want %d without lost appends", got, workers)
	}
}
