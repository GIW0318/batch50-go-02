package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-render2-04"
)

func newPacker(t *testing.T) *impl.TextureChannelPacker {
	t.Helper()
	p, err := impl.NewTextureChannelPacker(impl.PackerConfig{
		MaxTargets: 4,
		MaxSources: 8,
		MaxBytes:   1 << 20,
	})
	if err != nil {
		t.Fatalf("NewTextureChannelPacker: %v", err)
	}
	return p
}

func rgbaTarget(id string, maxSlots int) impl.TargetSpec {
	return impl.TargetSpec{ID: id, Format: impl.FormatRGBA8, Width: 8, Height: 8, MaxSlots: maxSlots}
}

func rgbSource(id string, priority int) impl.SourceSpec {
	return impl.SourceSpec{
		ID:            id,
		Priority:      priority,
		BytesPerPixel: 1,
		Channels:      []impl.Channel{impl.ChR, impl.ChG, impl.ChB},
	}
}

func mustRegister(t *testing.T, p *impl.TextureChannelPacker, spec impl.TargetSpec) {
	t.Helper()
	if err := p.Register(spec); err != nil {
		t.Fatalf("Register(%q): %v", spec.ID, err)
	}
}

func mustAddSource(t *testing.T, p *impl.TextureChannelPacker, spec impl.SourceSpec) {
	t.Helper()
	if err := p.AddSource(spec); err != nil {
		t.Fatalf("AddSource(%q): %v", spec.ID, err)
	}
}

func twoSourcePacker(t *testing.T) *impl.TextureChannelPacker {
	t.Helper()
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 3))
	mustAddSource(t, p, rgbSource("low", 1))
	mustAddSource(t, p, rgbSource("high", 5))
	return p
}

func TestRegisterRejectsDuplicateTarget(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 4))
	if err := p.Register(rgbaTarget("albedo", 4)); !errors.Is(err, impl.ErrDuplicateTarget) {
		t.Fatalf("duplicate target = %v, want ErrDuplicateTarget", err)
	}
	if got := len(p.Targets()); got != 1 {
		t.Fatalf("Targets() = %d, want 1", got)
	}
}

func TestRegisterRejectsTargetLimit(t *testing.T) {
	p, err := impl.NewTextureChannelPacker(impl.PackerConfig{MaxTargets: 1, MaxSources: 4, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("NewTextureChannelPacker: %v", err)
	}
	mustRegister(t, p, rgbaTarget("albedo", 4))
	if err := p.Register(rgbaTarget("mask", 4)); !errors.Is(err, impl.ErrTargetLimit) {
		t.Fatalf("over target limit = %v, want ErrTargetLimit", err)
	}
}

func TestAddSourceRejectsDuplicate(t *testing.T) {
	p := newPacker(t)
	mustAddSource(t, p, rgbSource("low", 1))
	if err := p.AddSource(rgbSource("low", 2)); !errors.Is(err, impl.ErrDuplicateSource) {
		t.Fatalf("duplicate source = %v, want ErrDuplicateSource", err)
	}
}

func TestAddSourceRejectsSourceLimit(t *testing.T) {
	p, err := impl.NewTextureChannelPacker(impl.PackerConfig{MaxTargets: 4, MaxSources: 2, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("NewTextureChannelPacker: %v", err)
	}
	mustAddSource(t, p, rgbSource("a", 1))
	mustAddSource(t, p, rgbSource("b", 2))
	if err := p.AddSource(rgbSource("c", 3)); !errors.Is(err, impl.ErrSourceLimit) {
		t.Fatalf("over source limit = %v, want ErrSourceLimit", err)
	}
}

func TestPlanOrdersByPriorityDescending(t *testing.T) {
	p := twoSourcePacker(t)
	plan, err := p.Plan("albedo")
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Bindings) != 3 {
		t.Fatalf("bindings = %d, want 3", len(plan.Bindings))
	}
	for _, b := range plan.Bindings {
		if b.Source != "high" {
			t.Fatalf("binding %+v came from %q, want the higher priority source", b, b.Source)
		}
	}
	budget, err := p.Budget("albedo")
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1 for the outranked source", budget.Conflicts)
	}
}

func TestAddOverrideBeatsPriority(t *testing.T) {
	p := twoSourcePacker(t)
	if err := p.AddOverride("albedo", impl.ChR, "low"); err != nil {
		t.Fatalf("AddOverride: %v", err)
	}
	plan, err := p.Plan("albedo")
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	found := false
	for _, b := range plan.Bindings {
		if b.Slot == impl.ChR {
			found = true
			if b.Source != "low" {
				t.Fatalf("red slot bound to %q, want the explicit override", b.Source)
			}
		}
	}
	if !found {
		t.Fatalf("plan has no binding for the red slot")
	}
}

func TestValidateRejectsAlphaSlotOnRGB565(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, impl.TargetSpec{ID: "packed", Format: impl.FormatRGB565, Width: 8, Height: 8, MaxSlots: 3})
	mustAddSource(t, p, rgbSource("low", 1))
	if err := p.AddOverride("packed", impl.ChA, "low"); err != nil {
		t.Fatalf("AddOverride: %v", err)
	}
	if err := p.Validate("packed"); !errors.Is(err, impl.ErrSlotUnavailable) {
		t.Fatalf("Validate on RGB565 alpha slot = %v, want ErrSlotUnavailable", err)
	}
}

func TestValidateRejectsUnknownSource(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 4))
	if err := p.AddOverride("albedo", impl.ChR, "ghost"); err != nil {
		t.Fatalf("AddOverride: %v", err)
	}
	if err := p.Validate("albedo"); !errors.Is(err, impl.ErrUnknownSource) {
		t.Fatalf("Validate with missing source = %v, want ErrUnknownSource", err)
	}
}

func TestCommitRejectsVersionConflict(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 4))
	mustAddSource(t, p, rgbSource("low", 1))
	if _, err := p.Commit("albedo", 7); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("Commit with stale version = %v, want ErrVersionConflict", err)
	}
	version, err := p.Version("albedo")
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if version != 0 {
		t.Fatalf("version after rejected commit = %d, want 0", version)
	}
}

func TestCommitIncrementsVersion(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 4))
	mustAddSource(t, p, rgbSource("low", 1))
	version, err := p.Commit("albedo", 0)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if version != 1 {
		t.Fatalf("Commit returned version %d, want 1", version)
	}
	again, err := p.Commit("albedo", 1)
	if err != nil {
		t.Fatalf("second Commit: %v", err)
	}
	if again != 2 {
		t.Fatalf("second Commit returned version %d, want 2", again)
	}
}

func TestCommitIsAtomicOverBudget(t *testing.T) {
	p, err := impl.NewTextureChannelPacker(impl.PackerConfig{MaxTargets: 4, MaxSources: 4, MaxBytes: 16})
	if err != nil {
		t.Fatalf("NewTextureChannelPacker: %v", err)
	}
	mustRegister(t, p, rgbaTarget("albedo", 4))
	mustAddSource(t, p, rgbSource("low", 1))
	if _, err := p.Commit("albedo", 0); !errors.Is(err, impl.ErrOverBudget) {
		t.Fatalf("Commit over budget = %v, want ErrOverBudget", err)
	}
	version, err := p.Version("albedo")
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if version != 0 {
		t.Fatalf("version after over budget commit = %d, want 0", version)
	}
	bindings, err := p.Swizzle("albedo")
	if err != nil {
		t.Fatalf("Swizzle: %v", err)
	}
	if len(bindings) != 0 {
		t.Fatalf("active bindings = %d after rejected commit, want 0", len(bindings))
	}
}

func TestBudgetReportsBytesAndSources(t *testing.T) {
	p := newPacker(t)
	mustRegister(t, p, rgbaTarget("albedo", 4))
	mustAddSource(t, p, rgbSource("low", 1))
	budget, err := p.Budget("albedo")
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.Bytes != 192 {
		t.Fatalf("budget bytes = %d, want 192", budget.Bytes)
	}
	if budget.Sources != 1 || budget.Slots != 3 {
		t.Fatalf("budget = %+v, want sources=1 slots=3", budget)
	}
}

func TestPlanIsDeterministic(t *testing.T) {
	p := twoSourcePacker(t)
	first, err := p.Plan("albedo")
	if err != nil {
		t.Fatalf("first Plan: %v", err)
	}
	second, err := p.Plan("albedo")
	if err != nil {
		t.Fatalf("second Plan: %v", err)
	}
	if len(first.Bindings) != len(second.Bindings) {
		t.Fatalf("binding counts differ: %d vs %d", len(first.Bindings), len(second.Bindings))
	}
	for i := range first.Bindings {
		if first.Bindings[i] != second.Bindings[i] {
			t.Fatalf("binding %d differs: %+v vs %+v", i, first.Bindings[i], second.Bindings[i])
		}
	}
}

func TestSnapshotRestorePreservesPlan(t *testing.T) {
	p := twoSourcePacker(t)
	before, err := p.Plan("albedo")
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newPacker(t)
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	after, err := other.Plan("albedo")
	if err != nil {
		t.Fatalf("Plan after Restore: %v", err)
	}
	if len(after.Bindings) != len(before.Bindings) {
		t.Fatalf("restored bindings = %d, want %d", len(after.Bindings), len(before.Bindings))
	}
	for i := range before.Bindings {
		if after.Bindings[i].Source != before.Bindings[i].Source || after.Bindings[i].Slot != before.Bindings[i].Slot {
			t.Fatalf("restored binding %d = %+v, want %+v", i, after.Bindings[i], before.Bindings[i])
		}
	}
}

func TestRestoreRejectsBadPayload(t *testing.T) {
	p := newPacker(t)
	if err := p.Restore([]byte("???")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(bad payload) = %v, want ErrBadSnapshot", err)
	}
}
