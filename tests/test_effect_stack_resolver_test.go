package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev2-01"
)

var effectClock = time.Date(2026, 5, 12, 20, 0, 0, 0, time.UTC)

func effectConfig() impl.EffectConfig {
	return impl.EffectConfig{
		MaxAurasPerUnit:   8,
		MaxStacksPerGroup: 5,
		MaxRemovePerTick:  3,
	}
}

func newEffectResolver(cfg impl.EffectConfig) *impl.EffectStackResolver {
	resolver := impl.NewEffectStackResolver(cfg)
	resolver.SetNow(effectClock)
	return resolver
}

func testAura(id, group string) impl.Aura {
	return impl.Aura{
		ID:        id,
		Unit:      "hero-1",
		Group:     group,
		Source:    "caster-alpha",
		Kind:      impl.KindBuff,
		Priority:  5,
		MaxStacks: 4,
		Merge:     impl.MergeRefresh,
		Duration:  10 * time.Second,
		Mods:      impl.Stats{Attack: 5},
	}
}

func TestApplyCreatesActiveAura(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	applied, err := resolver.Apply(testAura("might", "attack-buffs"))
	if err != nil {
		t.Fatalf("Apply valid aura: %v", err)
	}
	if applied.AuraID != "might" || applied.Group != "attack-buffs" || applied.Source != "caster-alpha" {
		t.Fatalf("applied identity = %+v", applied)
	}
	if applied.Stacks != 1 {
		t.Fatalf("applied stacks = %d, want 1", applied.Stacks)
	}
	wantExpiry := effectClock.Add(10 * time.Second)
	if !applied.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("applied expiry = %v, want %v", applied.ExpiresAt, wantExpiry)
	}
	active := resolver.Active("hero-1")
	if len(active) != 1 || active[0].ID != "might" {
		t.Fatalf("active auras = %+v, want one might aura", active)
	}
	if stacks := resolver.Stacks("hero-1", "attack-buffs"); stacks != 1 {
		t.Fatalf("group stacks = %d, want 1", stacks)
	}
}

func TestApplyRejectsBlankIdentity(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	blankUnit := testAura("might", "attack-buffs")
	blankUnit.Unit = "  "
	if _, err := resolver.Apply(blankUnit); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("blank unit error = %v, want ErrInvalidAura", err)
	}
	blankID := testAura("", "attack-buffs")
	if _, err := resolver.Apply(blankID); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("blank aura id error = %v, want ErrInvalidAura", err)
	}
	blankGroup := testAura("might", "")
	if _, err := resolver.Apply(blankGroup); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("blank group error = %v, want ErrInvalidAura", err)
	}
	blankSource := testAura("might", "attack-buffs")
	blankSource.Source = " "
	if _, err := resolver.Apply(blankSource); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("blank source error = %v, want ErrInvalidAura", err)
	}
}

func TestApplyHonoursGroupStackCap(t *testing.T) {
	cfg := effectConfig()
	cfg.MaxStacksPerGroup = 2
	resolver := newEffectResolver(cfg)

	aura := testAura("fury", "rage")
	aura.MaxStacks = 9
	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if _, err := resolver.Apply(aura); !errors.Is(err, impl.ErrStackCap) {
		t.Fatalf("third Apply error = %v, want ErrStackCap", err)
	}
	if stacks := resolver.Stacks("hero-1", "rage"); stacks != 2 {
		t.Fatalf("stacks after cap = %d, want 2", stacks)
	}
}

func TestApplyHonoursUnitAuraLimit(t *testing.T) {
	cfg := effectConfig()
	cfg.MaxAurasPerUnit = 2
	resolver := newEffectResolver(cfg)

	if _, err := resolver.Apply(testAura("first", "group-a")); err != nil {
		t.Fatalf("Apply first: %v", err)
	}
	if _, err := resolver.Apply(testAura("second", "group-b")); err != nil {
		t.Fatalf("Apply second: %v", err)
	}
	if _, err := resolver.Apply(testAura("third", "group-c")); !errors.Is(err, impl.ErrUnitLimit) {
		t.Fatalf("Apply third error = %v, want ErrUnitLimit", err)
	}
	if active := resolver.Active("hero-1"); len(active) != 2 {
		t.Fatalf("active count = %d, want 2", len(active))
	}
}

func TestApplyRefreshResetsExpiry(t *testing.T) {
	resolver := newEffectResolver(effectConfig())
	aura := testAura("might", "attack-buffs")

	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	resolver.SetNow(effectClock.Add(4 * time.Second))
	applied, err := resolver.Apply(aura)
	if err != nil {
		t.Fatalf("refresh Apply: %v", err)
	}
	if applied.Stacks != 2 {
		t.Fatalf("refresh stacks = %d, want 2", applied.Stacks)
	}
	wantExpiry := effectClock.Add(14 * time.Second)
	if !applied.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("refresh expiry = %v, want %v", applied.ExpiresAt, wantExpiry)
	}
	if active := resolver.Active("hero-1"); len(active) != 1 {
		t.Fatalf("active count after refresh = %d, want 1", len(active))
	}
}

func TestApplyExtendAddsRemainingDuration(t *testing.T) {
	resolver := newEffectResolver(effectConfig())
	aura := testAura("regen", "healing")
	aura.Merge = impl.MergeExtend

	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	resolver.SetNow(effectClock.Add(4 * time.Second))
	applied, err := resolver.Apply(aura)
	if err != nil {
		t.Fatalf("extend Apply: %v", err)
	}
	if applied.Stacks != 2 {
		t.Fatalf("extend stacks = %d, want 2", applied.Stacks)
	}
	wantExpiry := effectClock.Add(20 * time.Second)
	if !applied.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("extend expiry = %v, want %v", applied.ExpiresAt, wantExpiry)
	}
}

func TestApplyRejectsUnknownMergeMode(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	unknown := testAura("might", "attack-buffs")
	unknown.Merge = "stack"
	if _, err := resolver.Apply(unknown); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("unknown merge error = %v, want ErrInvalidAura", err)
	}
	zeroDuration := testAura("might", "attack-buffs")
	zeroDuration.Duration = 0
	if _, err := resolver.Apply(zeroDuration); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("zero duration error = %v, want ErrInvalidAura", err)
	}
}

func TestApplyExclusivePriorityReplaces(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	defensive := testAura("defensive-stance", "stance")
	defensive.Exclusive = true
	defensive.Priority = 5
	if _, err := resolver.Apply(defensive); err != nil {
		t.Fatalf("Apply defensive: %v", err)
	}

	aggressive := testAura("aggressive-stance", "stance")
	aggressive.Exclusive = true
	aggressive.Priority = 7
	applied, err := resolver.Apply(aggressive)
	if err != nil {
		t.Fatalf("Apply aggressive: %v", err)
	}
	if len(applied.Replaced) != 1 || applied.Replaced[0] != "defensive-stance" {
		t.Fatalf("replaced list = %v, want defensive-stance", applied.Replaced)
	}
	active := resolver.Active("hero-1")
	if len(active) != 1 || active[0].ID != "aggressive-stance" {
		t.Fatalf("active after replacement = %+v", active)
	}

	weak := testAura("weak-stance", "stance")
	weak.Exclusive = true
	weak.Priority = 3
	if _, err := resolver.Apply(weak); !errors.Is(err, impl.ErrLowerPriority) {
		t.Fatalf("lower priority error = %v, want ErrLowerPriority", err)
	}
	if active := resolver.Active("hero-1"); len(active) != 1 || active[0].ID != "aggressive-stance" {
		t.Fatalf("active after rejected aura = %+v", active)
	}
}

func TestRemoveDeletesAuraAndReportsMissing(t *testing.T) {
	resolver := newEffectResolver(effectConfig())
	if _, err := resolver.Apply(testAura("might", "attack-buffs")); err != nil {
		t.Fatalf("Apply might: %v", err)
	}
	if _, err := resolver.Apply(testAura("shield", "defense-buffs")); err != nil {
		t.Fatalf("Apply shield: %v", err)
	}

	if err := resolver.Remove("hero-1", "might"); err != nil {
		t.Fatalf("Remove existing: %v", err)
	}
	if active := resolver.Active("hero-1"); len(active) != 1 || active[0].ID != "shield" {
		t.Fatalf("active after remove = %+v", active)
	}
	if err := resolver.Remove("hero-1", "might"); !errors.Is(err, impl.ErrAuraNotFound) {
		t.Fatalf("Remove missing error = %v, want ErrAuraNotFound", err)
	}
	if err := resolver.Remove(" ", "might"); !errors.Is(err, impl.ErrInvalidAura) {
		t.Fatalf("Remove blank unit error = %v, want ErrInvalidAura", err)
	}
}

func TestStacksSumsAcrossGroup(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	if _, err := resolver.Apply(testAura("might", "war")); err != nil {
		t.Fatalf("Apply might: %v", err)
	}
	if _, err := resolver.Apply(testAura("rage", "war")); err != nil {
		t.Fatalf("Apply rage: %v", err)
	}
	if _, err := resolver.Apply(testAura("might", "war")); err != nil {
		t.Fatalf("Refresh might: %v", err)
	}
	if stacks := resolver.Stacks("hero-1", "war"); stacks != 3 {
		t.Fatalf("war stacks = %d, want 3", stacks)
	}
	if _, err := resolver.Apply(testAura("focus", "mind")); err != nil {
		t.Fatalf("Apply focus: %v", err)
	}
	if stacks := resolver.Stacks("hero-1", "mind"); stacks != 1 {
		t.Fatalf("mind stacks = %d, want 1", stacks)
	}
}

func TestResolveStatsSumsModifiers(t *testing.T) {
	resolver := newEffectResolver(effectConfig())
	resolver.SetBase("hero-1", impl.Stats{Attack: 10, Defense: 4})

	buff := testAura("might", "attack-buffs")
	buff.Mods = impl.Stats{Attack: 5, Defense: 1}
	buff.MaxStacks = 3
	if _, err := resolver.Apply(buff); err != nil {
		t.Fatalf("Apply buff: %v", err)
	}
	if _, err := resolver.Apply(buff); err != nil {
		t.Fatalf("Refresh buff: %v", err)
	}
	stats := resolver.ResolveStats("hero-1")
	if stats.Attack != 20 {
		t.Fatalf("attack = %d, want 20 (base 10 plus two stacks of 5)", stats.Attack)
	}
	if stats.Defense != 6 {
		t.Fatalf("defense = %d, want 6 (base 4 plus two stacks of 1)", stats.Defense)
	}

	haste := testAura("swift", "speed")
	haste.Mods = impl.Stats{Haste: 2}
	haste.Snapshot = true
	if _, err := resolver.Apply(haste); err != nil {
		t.Fatalf("Apply haste: %v", err)
	}
	if stats := resolver.ResolveStats("hero-1"); stats.Haste != 2 {
		t.Fatalf("haste = %d, want 2", stats.Haste)
	}
}

func TestTickExpiresAndReturnsExpired(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	short := testAura("short-buff", "timers")
	short.Duration = 5 * time.Second
	long := testAura("long-buff", "timers")
	long.Duration = 10 * time.Second
	if _, err := resolver.Apply(short); err != nil {
		t.Fatalf("Apply short: %v", err)
	}
	if _, err := resolver.Apply(long); err != nil {
		t.Fatalf("Apply long: %v", err)
	}

	expired := resolver.Tick(effectClock.Add(7 * time.Second))
	if len(expired) != 1 || expired[0].AuraID != "short-buff" {
		t.Fatalf("expired = %+v, want only short-buff", expired)
	}
	if expired[0].Stacks != 1 || expired[0].Unit != "hero-1" {
		t.Fatalf("expired entry = %+v", expired[0])
	}
	active := resolver.Active("hero-1")
	if len(active) != 1 || active[0].ID != "long-buff" {
		t.Fatalf("active after tick = %+v", active)
	}
}

func TestTickHonoursRemoveLimit(t *testing.T) {
	cfg := effectConfig()
	cfg.MaxRemovePerTick = 2
	resolver := newEffectResolver(cfg)

	for i, id := range []string{"one", "two", "three"} {
		aura := testAura(id, "timers")
		aura.Duration = time.Duration(5+i) * time.Second
		if _, err := resolver.Apply(aura); err != nil {
			t.Fatalf("Apply %s: %v", id, err)
		}
	}

	first := resolver.Tick(effectClock.Add(20 * time.Second))
	if len(first) != 2 {
		t.Fatalf("first tick removed %d, want 2", len(first))
	}
	second := resolver.Tick(effectClock.Add(20 * time.Second))
	if len(second) != 1 {
		t.Fatalf("second tick removed %d, want 1", len(second))
	}
	if active := resolver.Active("hero-1"); len(active) != 0 {
		t.Fatalf("active after both ticks = %d, want 0", len(active))
	}
}

func TestDispelRemovesLimitedByKind(t *testing.T) {
	resolver := newEffectResolver(effectConfig())

	buff := testAura("might", "attack-buffs")
	if _, err := resolver.Apply(buff); err != nil {
		t.Fatalf("Apply buff: %v", err)
	}
	weak := testAura("poison", "control")
	weak.Kind = impl.KindDebuff
	weak.Priority = 3
	if _, err := resolver.Apply(weak); err != nil {
		t.Fatalf("Apply poison: %v", err)
	}
	strong := testAura("curse", "control")
	strong.Kind = impl.KindDebuff
	strong.Priority = 8
	if _, err := resolver.Apply(strong); err != nil {
		t.Fatalf("Apply curse: %v", err)
	}

	removed := resolver.Dispel("hero-1", impl.KindDebuff, 1)
	if len(removed) != 1 || removed[0].ID != "poison" {
		t.Fatalf("dispel removed = %+v, want poison (lowest priority)", removed)
	}
	if active := resolver.Active("hero-1"); len(active) != 2 {
		t.Fatalf("active after first dispel = %d, want 2", len(active))
	}
	if rest := resolver.Dispel("hero-1", impl.KindDebuff, 5); len(rest) != 1 || rest[0].ID != "curse" {
		t.Fatalf("second dispel = %+v, want curse", rest)
	}
	if active := resolver.Active("hero-1"); len(active) != 1 || active[0].ID != "might" {
		t.Fatalf("active after second dispel = %+v", active)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	resolver := newEffectResolver(effectConfig())
	resolver.SetBase("hero-1", impl.Stats{Attack: 1})
	aura := testAura("might", "attack-buffs")
	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("Apply first: %v", err)
	}
	if _, err := resolver.Apply(aura); err != nil {
		t.Fatalf("Apply second: %v", err)
	}
	data, err := resolver.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newEffectResolver(effectConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	if stacks := restored.Stacks("hero-1", "attack-buffs"); stacks != 2 {
		t.Fatalf("restored stacks = %d, want 2", stacks)
	}
	stats := restored.ResolveStats("hero-1")
	if stats.Attack != 11 {
		t.Fatalf("restored attack = %d, want 11", stats.Attack)
	}
	if active := restored.Active("hero-1"); len(active) != 1 || active[0].ID != "might" {
		t.Fatalf("restored active = %+v", active)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if stacks := restored.Stacks("hero-1", "attack-buffs"); stacks != 2 {
		t.Fatalf("stacks after corrupt restore = %d, want 2", stacks)
	}
}
