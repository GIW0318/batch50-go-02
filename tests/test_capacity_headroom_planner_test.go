package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-sre-04"
)

type sample struct {
	used int64
	at   int64
}

func near(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-6
}

func newCapacityPlanner() *impl.CapacityHeadroomPlanner {
	return impl.NewCapacityHeadroomPlanner(impl.Limits{MaxPools: 4, MaxSamples: 64, MaxPlans: 8})
}

func capacityPolicy() impl.Policy {
	return impl.Policy{
		LookbackSeconds: 3600,
		MinSamples:      3,
		NPlusOne:        3,
		LeadSeconds:     600,
		MaxSlope:        100,
		PlanTTLSeconds:  600,
	}
}

func capacityFixture(t *testing.T) *impl.CapacityHeadroomPlanner {
	t.Helper()
	p := newCapacityPlanner()
	if err := p.SetPolicy(capacityPolicy()); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	return p
}

func seedSamples(t *testing.T, p *impl.CapacityHeadroomPlanner, pool string, capacity int64, samples []sample) {
	t.Helper()
	for _, s := range samples {
		if err := p.Observe(pool, s.used, capacity, s.at); err != nil {
			t.Fatalf("Observe(%s,%d,%d,%d): %v", pool, s.used, capacity, s.at, err)
		}
	}
}

func ramp(final int64) []sample {
	return []sample{{final - 300, 0}, {final - 200, 100}, {final - 100, 200}, {final, 300}}
}

func TestObserveRejectsInvalidSample(t *testing.T) {
	p := capacityFixture(t)
	if err := p.Observe("  ", 10, 100, 0); !errors.Is(err, impl.ErrBlankPool) {
		t.Fatalf("blank pool error = %v, want ErrBlankPool", err)
	}
	if err := p.Observe("search", 10, 0, 0); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("zero capacity error = %v, want ErrInvalidCapacity", err)
	}
	if err := p.Observe("search", -1, 100, 0); !errors.Is(err, impl.ErrInvalidUsage) {
		t.Fatalf("negative used error = %v, want ErrInvalidUsage", err)
	}
	if err := p.Observe("search", 10, 100, -5); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("negative timestamp error = %v, want ErrInvalidSample", err)
	}
	if pools := p.Pools(); len(pools) != 0 {
		t.Fatalf("pools = %v, want none", pools)
	}
}

func TestObserveEnforcesSampleLimit(t *testing.T) {
	p := impl.NewCapacityHeadroomPlanner(impl.Limits{MaxPools: 2, MaxSamples: 3, MaxPlans: 4})
	if err := p.SetPolicy(capacityPolicy()); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	seedSamples(t, p, "search", 10000, ramp(400))
	stats := p.Stats()
	if stats.Samples != 3 || stats.Pools != 1 {
		t.Fatalf("stats = %+v, want 1 pool and 3 samples", stats)
	}
	trend, err := p.Trend("search", 301)
	if err != nil {
		t.Fatalf("Trend: %v", err)
	}
	if trend.Samples != 3 {
		t.Fatalf("trend samples = %d, want 3 after eviction", trend.Samples)
	}
}

func TestObserveEnforcesPoolLimit(t *testing.T) {
	p := impl.NewCapacityHeadroomPlanner(impl.Limits{MaxPools: 2, MaxSamples: 16, MaxPlans: 4})
	if err := p.SetPolicy(capacityPolicy()); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	seedSamples(t, p, "search", 10000, []sample{{100, 0}})
	seedSamples(t, p, "indexer", 10000, []sample{{100, 0}})
	if err := p.Observe("cache", 100, 10000, 0); !errors.Is(err, impl.ErrPoolLimit) {
		t.Fatalf("third pool error = %v, want ErrPoolLimit", err)
	}
	if pools := p.Pools(); len(pools) != 2 {
		t.Fatalf("pools = %v, want two entries", pools)
	}
}

func TestTrendComputesLinearSlope(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 10000, ramp(400))
	trend, err := p.Trend("search", 301)
	if err != nil {
		t.Fatalf("Trend: %v", err)
	}
	if !near(trend.Slope, 1) {
		t.Fatalf("slope = %v, want 1 per second", trend.Slope)
	}
	if trend.Samples != 4 || trend.Pool != "search" {
		t.Fatalf("trend = %+v, want 4 samples on search", trend)
	}
}

func TestTrendAndProjectRejectUnknownPool(t *testing.T) {
	p := capacityFixture(t)
	if _, err := p.Trend("ghost", 100); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("trend error = %v, want ErrPoolNotFound", err)
	}
	if _, err := p.Project("ghost", 100); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("project error = %v, want ErrPoolNotFound", err)
	}
}

func TestTrendClampsDecliningWaterline(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 10000, []sample{{400, 0}, {300, 100}, {200, 200}, {100, 300}})
	trend, err := p.Trend("search", 301)
	if err != nil {
		t.Fatalf("Trend: %v", err)
	}
	if !near(trend.Slope, 0) {
		t.Fatalf("slope = %v, want 0 for a declining waterline", trend.Slope)
	}
	projected, err := p.Project("search", 600)
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	if projected != 100 {
		t.Fatalf("projected = %d, want the latest 100 with zero growth", projected)
	}
}

func TestProjectExtrapolatesFromLatestSample(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 10000, ramp(400))
	projected, err := p.Project("search", 600)
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	if projected != 700 {
		t.Fatalf("projected = %d, want 700", projected)
	}
}

func TestHeadroomReportsUsageAndNonNegativeMargin(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 10000, ramp(600))
	h, err := p.Headroom("search", 301)
	if err != nil {
		t.Fatalf("Headroom: %v", err)
	}
	if h.Pool != "search" || h.Used != 600 || h.Cap != 10000 {
		t.Fatalf("headroom = %+v, want search used 600 cap 10000", h)
	}
	if h.Margin < 0 {
		t.Fatalf("margin = %d, want non-negative", h.Margin)
	}
}

func TestRecommendCreatesReusablePlan(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 1000, ramp(750))
	plan, err := p.Recommend("search", 300)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if plan.ID == "" || plan.Pool != "search" {
		t.Fatalf("plan = %+v, want identified plan for search", plan)
	}
	if plan.Add <= 0 {
		t.Fatalf("plan = %+v, want a positive increment", plan)
	}
	if plan.ExpiresAt != 900 {
		t.Fatalf("expires at %d, want 900", plan.ExpiresAt)
	}
	again, err := p.Recommend("search", 300)
	if err != nil {
		t.Fatalf("second Recommend: %v", err)
	}
	if again.ID != plan.ID {
		t.Fatalf("second plan id %q, want the first id %q", again.ID, plan.ID)
	}
}

func TestSetPolicyRejectsInvalidSettings(t *testing.T) {
	p := newCapacityPlanner()
	bad := []impl.Policy{
		{LookbackSeconds: 0, MinSamples: 3, NPlusOne: 3, LeadSeconds: 600, MaxSlope: 100, PlanTTLSeconds: 600},
		{LookbackSeconds: 3600, MinSamples: 0, NPlusOne: 3, LeadSeconds: 600, MaxSlope: 100, PlanTTLSeconds: 600},
		{LookbackSeconds: 3600, MinSamples: 3, NPlusOne: 1, LeadSeconds: 600, MaxSlope: 100, PlanTTLSeconds: 600},
		{LookbackSeconds: 3600, MinSamples: 3, NPlusOne: 3, LeadSeconds: -1, MaxSlope: 100, PlanTTLSeconds: 600},
		{LookbackSeconds: 3600, MinSamples: 3, NPlusOne: 3, LeadSeconds: 600, MaxSlope: 0, PlanTTLSeconds: 600},
		{LookbackSeconds: 3600, MinSamples: 3, NPlusOne: 3, LeadSeconds: 600, MaxSlope: 100, PlanTTLSeconds: 0},
	}
	for i, policy := range bad {
		if err := p.SetPolicy(policy); !errors.Is(err, impl.ErrInvalidPolicy) {
			t.Fatalf("policy %d error = %v, want ErrInvalidPolicy", i, err)
		}
	}
	if err := p.SetPolicy(capacityPolicy()); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
}

func TestAckIsIdempotentPerPlan(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 1000, ramp(750))
	plan, err := p.Recommend("search", 300)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if err := p.Ack("search", plan.ID); err != nil {
		t.Fatalf("first Ack: %v", err)
	}
	if err := p.Ack("search", plan.ID); err != nil {
		t.Fatalf("second Ack: %v", err)
	}
	if err := p.Ack("search", "plan-missing"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestAckRejectsExpiredPlan(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 1000, ramp(750))
	plan, err := p.Recommend("search", 300)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if err := p.SetNow(2000); err != nil {
		t.Fatalf("SetNow: %v", err)
	}
	if err := p.Ack("search", plan.ID); !errors.Is(err, impl.ErrPlanExpired) {
		t.Fatalf("expired ack error = %v, want ErrPlanExpired", err)
	}
}

func TestRecommendEnforcesPlanLimit(t *testing.T) {
	p := impl.NewCapacityHeadroomPlanner(impl.Limits{MaxPools: 4, MaxSamples: 32, MaxPlans: 1})
	if err := p.SetPolicy(capacityPolicy()); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	seedSamples(t, p, "search", 1000, ramp(750))
	seedSamples(t, p, "indexer", 1000, ramp(750))
	if _, err := p.Recommend("search", 300); err != nil {
		t.Fatalf("first Recommend: %v", err)
	}
	if _, err := p.Recommend("indexer", 300); !errors.Is(err, impl.ErrPlanLimit) {
		t.Fatalf("plan limit error = %v, want ErrPlanLimit", err)
	}
}

func TestSnapshotRestoreKeepsTrendAndPlans(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 1000, ramp(750))
	plan, err := p.Recommend("search", 300)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if err := p.Ack("search", plan.ID); err != nil {
		t.Fatalf("Ack: %v", err)
	}
	if err := p.SetNow(350); err != nil {
		t.Fatalf("SetNow: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newCapacityPlanner()
	if err := other.SetNow(350); err != nil {
		t.Fatalf("SetNow: %v", err)
	}
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if pools := other.Pools(); len(pools) != 1 || pools[0] != "search" {
		t.Fatalf("pools = %v, want [search]", pools)
	}
	trend, err := other.Trend("search", 301)
	if err != nil {
		t.Fatalf("Trend after restore: %v", err)
	}
	if !near(trend.Slope, 1) || trend.Samples != 4 {
		t.Fatalf("trend = %+v, want slope 1 over 4 samples", trend)
	}
	if stats := other.Stats(); stats.Pools != 1 || stats.Plans != 1 {
		t.Fatalf("stats = %+v, want one pool and one plan", stats)
	}
	restored, err := other.Recommend("search", 300)
	if err != nil {
		t.Fatalf("Recommend after restore: %v", err)
	}
	if restored.ID != plan.ID || restored.Add != plan.Add {
		t.Fatalf("plan after restore = %+v, want %+v", restored, plan)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	p := capacityFixture(t)
	seedSamples(t, p, "search", 1000, ramp(750))
	if err := p.Restore([]byte("<not json>")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	trend, err := p.Trend("search", 301)
	if err != nil {
		t.Fatalf("Trend after failed restore: %v", err)
	}
	if !near(trend.Slope, 1) || trend.Samples != 4 {
		t.Fatalf("trend after failed restore = %+v, want intact slope 1 over 4 samples", trend)
	}
}
