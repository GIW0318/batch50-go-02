package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-sre-03"
)

func newAllocator() *impl.CostShowbackAllocator {
	return impl.NewCostShowbackAllocator(impl.Limits{
		MaxPools:   8,
		MaxTenants: 8,
		MaxWeights: 8,
		MaxWeight:  100,
		MaxCharges: 16,
	})
}

func amounts(charges []impl.Charge) map[string]int64 {
	out := map[string]int64{}
	for _, c := range charges {
		out[c.Tenant] += c.Amount
	}
	return out
}

func mustWeight(t *testing.T, a *impl.CostShowbackAllocator, pool, tenant string, w int64) {
	t.Helper()
	if err := a.SetWeight(pool, tenant, w); err != nil {
		t.Fatalf("SetWeight(%s,%s,%d): %v", pool, tenant, w, err)
	}
}

func mustAllocate(t *testing.T, a *impl.CostShowbackAllocator, pool string) []impl.Charge {
	t.Helper()
	charges, err := a.Allocate(pool)
	if err != nil {
		t.Fatalf("Allocate(%s): %v", pool, err)
	}
	return charges
}

func weightedPool(t *testing.T, pool string, amount int64, tenants ...string) *impl.CostShowbackAllocator {
	t.Helper()
	a := newAllocator()
	if err := a.AddPool(pool, amount); err != nil {
		t.Fatalf("AddPool(%s,%d): %v", pool, amount, err)
	}
	for _, tn := range tenants {
		mustWeight(t, a, pool, tn, 1)
	}
	return a
}

func TestAddPoolRejectsInvalidAmount(t *testing.T) {
	a := newAllocator()
	if err := a.AddPool("  ", 100); !errors.Is(err, impl.ErrBlankPool) {
		t.Fatalf("blank pool error = %v, want ErrBlankPool", err)
	}
	if err := a.AddPool("shared", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	if err := a.AddPool("shared", -5); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount error = %v, want ErrInvalidAmount", err)
	}
	if pools := a.Pools(); len(pools) != 0 {
		t.Fatalf("pools = %v, want none", pools)
	}
}

func TestAddPoolRejectsDuplicateAndLimit(t *testing.T) {
	a := newAllocator()
	if err := a.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	if err := a.AddPool("shared", 2000); !errors.Is(err, impl.ErrPoolExists) {
		t.Fatalf("duplicate error = %v, want ErrPoolExists", err)
	}
	if pools := a.Pools(); len(pools) != 1 {
		t.Fatalf("pools = %v, want one entry", pools)
	}
	small := impl.NewCostShowbackAllocator(impl.Limits{MaxPools: 1, MaxTenants: 4, MaxWeights: 4, MaxWeight: 10, MaxCharges: 4})
	if err := small.AddPool("shared", 1000); err != nil {
		t.Fatalf("first pool: %v", err)
	}
	if err := small.AddPool("egress", 500); !errors.Is(err, impl.ErrPoolLimit) {
		t.Fatalf("pool limit error = %v, want ErrPoolLimit", err)
	}
}

func TestSetWeightRejectsInvalidInput(t *testing.T) {
	a := weightedPool(t, "shared", 1000)
	if err := a.SetWeight("ghost", "alpha", 1); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("unknown pool error = %v, want ErrPoolNotFound", err)
	}
	if err := a.SetWeight("shared", "  ", 1); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	if err := a.SetWeight("shared", "alpha", -1); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("negative weight error = %v, want ErrInvalidWeight", err)
	}
	if err := a.SetWeight("shared", "alpha", 101); !errors.Is(err, impl.ErrWeightCap) {
		t.Fatalf("cap error = %v, want ErrWeightCap", err)
	}
}

func TestSetWeightEnforcesTenantAndEntryLimits(t *testing.T) {
	tenantCap := impl.NewCostShowbackAllocator(impl.Limits{MaxPools: 2, MaxTenants: 2, MaxWeights: 8, MaxWeight: 10, MaxCharges: 8})
	if err := tenantCap.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	mustWeight(t, tenantCap, "shared", "t1", 1)
	mustWeight(t, tenantCap, "shared", "t2", 1)
	if err := tenantCap.SetWeight("shared", "t3", 1); !errors.Is(err, impl.ErrTenantLimit) {
		t.Fatalf("tenant limit error = %v, want ErrTenantLimit", err)
	}

	entryCap := impl.NewCostShowbackAllocator(impl.Limits{MaxPools: 2, MaxTenants: 8, MaxWeights: 1, MaxWeight: 10, MaxCharges: 8})
	if err := entryCap.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	mustWeight(t, entryCap, "shared", "t1", 1)
	if err := entryCap.SetWeight("shared", "t2", 1); !errors.Is(err, impl.ErrWeightLimit) {
		t.Fatalf("weight entry limit error = %v, want ErrWeightLimit", err)
	}
}

func TestAllocateSumsToPoolAmount(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha", "beta", "gamma")
	charges := mustAllocate(t, a, "shared")
	if len(charges) != 3 {
		t.Fatalf("charges = %+v, want three tenants", charges)
	}
	var sum int64
	for _, c := range charges {
		sum += c.Amount
		if c.Amount != 333 && c.Amount != 334 {
			t.Fatalf("charge = %+v, want 333 or 334", c)
		}
		if c.Units != 1 || c.Pool != "shared" {
			t.Fatalf("charge = %+v, want units 1 on pool shared", c)
		}
	}
	if sum != 1000 {
		t.Fatalf("allocated sum = %d, want exactly 1000", sum)
	}
}

func TestAllocateIsIdempotentUntilClose(t *testing.T) {
	a := newAllocator()
	if err := a.AddPool("shared", 900); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	mustWeight(t, a, "shared", "alpha", 1)
	mustWeight(t, a, "shared", "beta", 2)
	first := amounts(mustAllocate(t, a, "shared"))
	if first["alpha"] != 300 || first["beta"] != 600 {
		t.Fatalf("first allocation = %v, want alpha 300 beta 600", first)
	}
	mustWeight(t, a, "shared", "alpha", 3)
	second := amounts(mustAllocate(t, a, "shared"))
	if second["alpha"] != 300 || second["beta"] != 600 {
		t.Fatalf("second allocation = %v, want the sealed first result", second)
	}
	if err := a.Close("shared"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	third := amounts(mustAllocate(t, a, "shared"))
	if third["alpha"] != 540 || third["beta"] != 360 {
		t.Fatalf("third allocation = %v, want alpha 540 beta 360", third)
	}
	if err := a.Close("ghost"); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("unknown close error = %v, want ErrPoolNotFound", err)
	}
}

func TestAllocateRejectsUnknownPoolAndMissingWeights(t *testing.T) {
	a := newAllocator()
	if _, err := a.Allocate("ghost"); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("unknown pool error = %v, want ErrPoolNotFound", err)
	}
	if err := a.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	if _, err := a.Allocate("shared"); !errors.Is(err, impl.ErrNoWeights) {
		t.Fatalf("weightless pool error = %v, want ErrNoWeights", err)
	}
	small := impl.NewCostShowbackAllocator(impl.Limits{MaxPools: 2, MaxTenants: 8, MaxWeights: 8, MaxWeight: 10, MaxCharges: 2})
	if err := small.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	for _, tn := range []string{"t1", "t2", "t3"} {
		mustWeight(t, small, "shared", tn, 1)
	}
	if _, err := small.Allocate("shared"); !errors.Is(err, impl.ErrChargeLimit) {
		t.Fatalf("charge limit error = %v, want ErrChargeLimit", err)
	}
}

func TestDirectAccumulatesPerTenant(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha", "beta")
	mustAllocate(t, a, "shared")
	if err := a.Direct("alpha", 100); err != nil {
		t.Fatalf("first Direct: %v", err)
	}
	if err := a.Direct("alpha", 50); err != nil {
		t.Fatalf("second Direct: %v", err)
	}
	bill, err := a.Bill("alpha")
	if err != nil {
		t.Fatalf("Bill: %v", err)
	}
	if bill.Shared != 500 || bill.Direct != 150 || bill.Total != 650 {
		t.Fatalf("bill = %+v, want shared 500 direct 150 total 650", bill)
	}
}

func TestBillReportsLinesAndUnknownTenant(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha", "beta")
	mustAllocate(t, a, "shared")
	bill, err := a.Bill("alpha")
	if err != nil {
		t.Fatalf("Bill: %v", err)
	}
	if len(bill.Lines) != 1 || bill.Lines[0].Pool != "shared" || bill.Lines[0].Amount != 500 {
		t.Fatalf("lines = %+v, want one 500 charge on shared", bill.Lines)
	}
	if _, err := a.Bill("ghost"); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("unknown tenant error = %v, want ErrTenantNotFound", err)
	}
}

func TestBackfillAddsTags(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha", "beta")
	mustAllocate(t, a, "shared")
	if err := a.Backfill("alpha", "team-pay"); err != nil {
		t.Fatalf("first Backfill: %v", err)
	}
	if err := a.Backfill("alpha", "cost-center-7"); err != nil {
		t.Fatalf("second Backfill: %v", err)
	}
	bill, err := a.Bill("alpha")
	if err != nil {
		t.Fatalf("Bill: %v", err)
	}
	seen := map[string]bool{}
	for _, tag := range bill.Tags {
		seen[tag] = true
	}
	if !seen["team-pay"] || !seen["cost-center-7"] {
		t.Fatalf("tags = %v, want both backfilled tags", bill.Tags)
	}
}

func TestBackfillRejectsInvalidTagAndTenant(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha")
	if err := a.Backfill("alpha", "   "); !errors.Is(err, impl.ErrBlankTag) {
		t.Fatalf("blank tag error = %v, want ErrBlankTag", err)
	}
	if err := a.Backfill("ghost", "team-pay"); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("unknown tenant error = %v, want ErrTenantNotFound", err)
	}
	if err := a.Direct("alpha", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero direct error = %v, want ErrInvalidAmount", err)
	}
}

func TestSetRoundingRejectsUnknownMode(t *testing.T) {
	a := newAllocator()
	if err := a.SetRounding(impl.Rounding{Mode: "random_split"}); !errors.Is(err, impl.ErrInvalidRounding) {
		t.Fatalf("unknown mode error = %v, want ErrInvalidRounding", err)
	}
	if err := a.SetRounding(impl.Rounding{Mode: impl.RoundingStableRemainder}); err != nil {
		t.Fatalf("stable remainder rejected: %v", err)
	}
	if err := a.SetRounding(impl.Rounding{}); err != nil {
		t.Fatalf("default mode rejected: %v", err)
	}
}

func TestReconcileReportsBalancedPools(t *testing.T) {
	a := newAllocator()
	if err := a.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool shared: %v", err)
	}
	if err := a.AddPool("egress", 500); err != nil {
		t.Fatalf("AddPool egress: %v", err)
	}
	mustWeight(t, a, "shared", "alpha", 1)
	mustWeight(t, a, "shared", "beta", 1)
	mustWeight(t, a, "egress", "alpha", 1)
	mustAllocate(t, a, "shared")
	mustAllocate(t, a, "egress")
	if err := a.Direct("alpha", 25); err != nil {
		t.Fatalf("Direct: %v", err)
	}
	report, err := a.Reconcile()
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if report.Pools != 2 || report.Allocated != 1500 || report.DirectTotal != 25 {
		t.Fatalf("report = %+v, want 2 pools, 1500 allocated, 25 direct", report)
	}
	if !report.Balanced {
		t.Fatalf("report = %+v, want balanced", report)
	}
}

func TestSnapshotRestoreKeepsBillsAndTags(t *testing.T) {
	a := newAllocator()
	if err := a.AddPool("shared", 1000); err != nil {
		t.Fatalf("AddPool: %v", err)
	}
	mustWeight(t, a, "shared", "alpha", 1)
	mustWeight(t, a, "shared", "beta", 3)
	mustAllocate(t, a, "shared")
	if err := a.Direct("alpha", 200); err != nil {
		t.Fatalf("Direct: %v", err)
	}
	if err := a.Backfill("alpha", "team-pay"); err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if err := a.SetRounding(impl.Rounding{Mode: impl.RoundingStableRemainder}); err != nil {
		t.Fatalf("SetRounding: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newAllocator()
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	bill, err := other.Bill("alpha")
	if err != nil {
		t.Fatalf("Bill after restore: %v", err)
	}
	if bill.Shared != 250 || bill.Direct != 200 || bill.Total != 450 {
		t.Fatalf("bill = %+v, want shared 250 direct 200 total 450", bill)
	}
	if len(bill.Tags) != 1 || bill.Tags[0] != "team-pay" {
		t.Fatalf("tags = %v, want [team-pay]", bill.Tags)
	}
	again := amounts(mustAllocate(t, other, "shared"))
	if again["alpha"] != 250 || again["beta"] != 750 {
		t.Fatalf("allocation after restore = %v, want alpha 250 beta 750", again)
	}
	report, err := other.Reconcile()
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if report.Allocated != 1000 || !report.Balanced {
		t.Fatalf("report = %+v, want 1000 allocated and balanced", report)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	a := weightedPool(t, "shared", 1000, "alpha", "beta")
	mustAllocate(t, a, "shared")
	if err := a.Restore([]byte("}{ broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if pools := a.Pools(); len(pools) != 1 || pools[0] != "shared" {
		t.Fatalf("pools after failed restore = %v, want intact", pools)
	}
	bill, err := a.Bill("alpha")
	if err != nil {
		t.Fatalf("Bill after failed restore: %v", err)
	}
	if bill.Shared != 500 {
		t.Fatalf("bill after failed restore = %+v, want shared 500 intact", bill)
	}
}
