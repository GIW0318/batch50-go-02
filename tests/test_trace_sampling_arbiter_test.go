package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-sre2-04"
)

var samplingBase = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func samplingConfig() impl.SamplingConfig {
	return impl.SamplingConfig{
		MaxServices:     4,
		MaxDecisions:    8,
		DefaultRate:     1.0,
		RateStep:        0.2,
		Cooldown:        5 * time.Minute,
		ServiceBudget:   2,
		PriorityReserve: 1,
	}
}

func registerService(t *testing.T, a *impl.TraceSamplingArbiter, name string, rate float64) {
	t.Helper()
	if err := a.RegisterService(name, rate); err != nil {
		t.Fatalf("RegisterService(%s, %v): %v", name, rate, err)
	}
}

func TestRegisterServiceStoresRate(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	registerService(t, arbiter, "api", 0.5)
	if got := arbiter.GlobalThreshold(); got != 5000 {
		t.Fatalf("GlobalThreshold = %d, want 5000 for rate 0.5", got)
	}
	services := arbiter.Services()
	if len(services) != 1 || services[0] != "api" {
		t.Fatalf("Services = %v, want [api]", services)
	}
}

func TestRegisterServiceRejectsDuplicate(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	registerService(t, arbiter, "api", 0.5)
	if err := arbiter.RegisterService("api", 0.6); !errors.Is(err, impl.ErrServiceExists) {
		t.Fatalf("duplicate service error = %v, want ErrServiceExists", err)
	}
}

func TestRegisterServiceRejectsInvalidRate(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	if err := arbiter.RegisterService("api", 1.5); !errors.Is(err, impl.ErrInvalidRate) {
		t.Fatalf("out-of-range rate error = %v, want ErrInvalidRate", err)
	}
}

func TestRegisterServiceEnforcesLimit(t *testing.T) {
	cfg := samplingConfig()
	cfg.MaxServices = 1
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 0.5)
	if err := arbiter.RegisterService("db", 0.5); !errors.Is(err, impl.ErrServiceLimit) {
		t.Fatalf("over-limit service error = %v, want ErrServiceLimit", err)
	}
}

func TestDecideRejectsUnknownService(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	if _, err := arbiter.Decide("trace-1", "ghost", false, samplingBase); !errors.Is(err, impl.ErrServiceUnknown) {
		t.Fatalf("unknown service error = %v, want ErrServiceUnknown", err)
	}
}

func TestDecideRejectsBlankTrace(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	registerService(t, arbiter, "api", 1.0)
	if _, err := arbiter.Decide("  ", "api", false, samplingBase); !errors.Is(err, impl.ErrTraceRequired) {
		t.Fatalf("blank trace error = %v, want ErrTraceRequired", err)
	}
}

func TestDecideCachesDecision(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 10
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 1.0)
	first, err := arbiter.Decide("trace-cache", "api", false, samplingBase)
	if err != nil {
		t.Fatalf("first Decide: %v", err)
	}
	second, err := arbiter.Decide("trace-cache", "api", false, samplingBase)
	if err != nil {
		t.Fatalf("second Decide: %v", err)
	}
	if first.Cached {
		t.Fatal("first decision must not be reported as cached")
	}
	if !second.Cached {
		t.Fatal("second decision must be served from cache")
	}
	if first.Sampled != second.Sampled || first.Threshold != second.Threshold {
		t.Fatalf("cached decision = %+v, want same verdict as %+v", second, first)
	}
	if got := arbiter.Decisions(); got != 1 {
		t.Fatalf("Decisions = %d, want 1", got)
	}
}

func TestDecideEnforcesDecisionCacheLimit(t *testing.T) {
	cfg := samplingConfig()
	cfg.MaxDecisions = 2
	cfg.ServiceBudget = 10
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 1.0)
	for _, trace := range []string{"trace-a", "trace-b", "trace-c"} {
		if _, err := arbiter.Decide(trace, "api", false, samplingBase); err != nil {
			t.Fatalf("Decide(%s): %v", trace, err)
		}
	}
	if got := arbiter.Decisions(); got != 2 {
		t.Fatalf("Decisions = %d, want cache capped at 2", got)
	}
}

func TestDecideSamplesWithinBudget(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 2
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 1.0)
	for i, trace := range []string{"t-1", "t-2"} {
		decision, err := arbiter.Decide(trace, "api", false, samplingBase)
		if err != nil {
			t.Fatalf("Decide(%s): %v", trace, err)
		}
		if !decision.Sampled {
			t.Fatalf("decision %d sampled = false, want true within budget", i)
		}
	}
	third, err := arbiter.Decide("t-3", "api", false, samplingBase)
	if err != nil {
		t.Fatalf("third Decide: %v", err)
	}
	if third.Sampled {
		t.Fatal("third decision sampled = true, want false after budget exhausted")
	}
	used, limit, err := arbiter.Budget("api", samplingBase)
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if used != 3 || limit != 2 {
		t.Fatalf("Budget = %d/%d, want 3/2", used, limit)
	}
}

func TestBudgetResetsOnNewSecond(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 2
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 1.0)
	for _, trace := range []string{"t-1", "t-2", "t-3"} {
		if _, err := arbiter.Decide(trace, "api", false, samplingBase); err != nil {
			t.Fatalf("Decide(%s): %v", trace, err)
		}
	}
	used, _, err := arbiter.Budget("api", samplingBase)
	if err != nil {
		t.Fatalf("Budget current second: %v", err)
	}
	if used != 3 {
		t.Fatalf("used = %d, want 3 before window reset", used)
	}
	used, limit, err := arbiter.Budget("api", samplingBase.Add(time.Second))
	if err != nil {
		t.Fatalf("Budget next second: %v", err)
	}
	if used != 0 || limit != 2 {
		t.Fatalf("next-second budget = %d/%d, want 0/2", used, limit)
	}
}

func TestPriorityUsesReserve(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 0
	cfg.PriorityReserve = 1
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 0.5)
	decision, err := arbiter.Decide("trace-priority", "api", true, samplingBase)
	if err != nil {
		t.Fatalf("priority Decide: %v", err)
	}
	if !decision.Sampled || !decision.Priority {
		t.Fatalf("priority decision = %+v, want sampled priority trace", decision)
	}
	used, _, err := arbiter.Budget("api", samplingBase)
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if used != 0 {
		t.Fatalf("used = %d, want 0 when the reserve slot is used", used)
	}
}

func TestAdjustRateAppliesWithinStep(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	registerService(t, arbiter, "api", 0.5)
	rate, err := arbiter.AdjustRate("api", 0.6, samplingBase)
	if err != nil {
		t.Fatalf("AdjustRate: %v", err)
	}
	if rate != 0.6 {
		t.Fatalf("rate = %v, want 0.6", rate)
	}
	if got := arbiter.GlobalThreshold(); got != 6000 {
		t.Fatalf("GlobalThreshold = %d, want 6000 after adjustment", got)
	}
}

func TestAdjustRateRejectsStepTooLarge(t *testing.T) {
	arbiter := impl.NewTraceSamplingArbiter(samplingConfig())
	registerService(t, arbiter, "api", 0.5)
	if _, err := arbiter.AdjustRate("api", 0.9, samplingBase); !errors.Is(err, impl.ErrRateStepTooLarge) {
		t.Fatalf("step over-limit error = %v, want ErrRateStepTooLarge", err)
	}
	if got := arbiter.GlobalThreshold(); got != 5000 {
		t.Fatalf("GlobalThreshold = %d, want 5000 after rejected adjustment", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 10
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 0.5)
	before, err := arbiter.Decide("trace-snap", "api", false, samplingBase)
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	data, err := arbiter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewTraceSamplingArbiter(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := restored.Decisions(); got != 1 {
		t.Fatalf("Decisions after Restore = %d, want 1", got)
	}
	after, ok := restored.DecisionFor("trace-snap")
	if !ok {
		t.Fatal("DecisionFor after Restore = missing, want cached decision")
	}
	if after.Sampled != before.Sampled || after.Threshold != before.Threshold {
		t.Fatalf("restored decision = %+v, want %+v", after, before)
	}
	if got := restored.GlobalThreshold(); got != 5000 {
		t.Fatalf("restored GlobalThreshold = %d, want 5000", got)
	}
}

func TestConcurrentDecideSameTrace(t *testing.T) {
	cfg := samplingConfig()
	cfg.ServiceBudget = 10
	arbiter := impl.NewTraceSamplingArbiter(cfg)
	registerService(t, arbiter, "api", 1.0)
	const workers = 8
	var wg sync.WaitGroup
	decisions := make([]impl.Decision, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			decisions[slot], errs[slot] = arbiter.Decide("trace-shared", "api", false, samplingBase)
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Decide error: %v", err)
		}
	}
	for _, decision := range decisions {
		if decision.Sampled != decisions[0].Sampled || decision.Threshold != decisions[0].Threshold {
			t.Fatalf("concurrent decisions differ: %+v vs %+v", decision, decisions[0])
		}
	}
	if got := arbiter.Decisions(); got != 1 {
		t.Fatalf("Decisions = %d, want exactly one cached decision", got)
	}
}
