package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-dev-03"
)

func durabilityConfig() impl.DurabilityConfig {
	return impl.DurabilityConfig{
		MaxItemsPerPlayer: 4,
		MaxWearPerCall:    10,
		MaxRepairPerCall:  10,
		DefaultRepairCap:  0,
		GoldPerPoint:      5,
	}
}

func newDurabilityLedger(t *testing.T) *impl.DurabilityLedger {
	t.Helper()
	return impl.NewDurabilityLedger(durabilityConfig())
}

func mustEquip(t *testing.T, l *impl.DurabilityLedger, playerID, itemID string, max int) {
	t.Helper()
	if err := l.Equip(playerID, itemID, max); err != nil {
		t.Fatalf("Equip(%q, %q, %d) error = %v, want nil", playerID, itemID, max, err)
	}
}

func mustWear(t *testing.T, l *impl.DurabilityLedger, playerID, itemID string, amount int) impl.State {
	t.Helper()
	state, err := l.Wear(playerID, itemID, amount)
	if err != nil {
		t.Fatalf("Wear(%q, %q, %d) error = %v, want nil", playerID, itemID, amount, err)
	}
	return state
}

func TestEquipValidatesIdentifiers(t *testing.T) {
	l := newDurabilityLedger(t)

	if err := l.Equip("", "blade", 10); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank player error = %v, want ErrBlankIdentifier", err)
	}
	if err := l.Equip("p1", " ", 10); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank item error = %v, want ErrBlankIdentifier", err)
	}
	if err := l.Equip("p1", "blade", 0); !errors.Is(err, impl.ErrInvalidMax) {
		t.Fatalf("zero max error = %v, want ErrInvalidMax", err)
	}
	if err := l.Equip("p1", "blade", 10); err != nil {
		t.Fatalf("valid equip error = %v, want nil", err)
	}
}

func TestEquipRejectsDuplicateItem(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)

	if err := l.Equip("p1", "blade", 20); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate equip error = %v, want ErrItemExists", err)
	}
}

func TestEquipEnforcesPerPlayerLimit(t *testing.T) {
	cfg := durabilityConfig()
	cfg.MaxItemsPerPlayer = 2
	l := impl.NewDurabilityLedger(cfg)

	mustEquip(t, l, "p1", "blade", 10)
	mustEquip(t, l, "p1", "shield", 10)

	if err := l.Equip("p1", "helm", 10); !errors.Is(err, impl.ErrItemLimit) {
		t.Fatalf("third item error = %v, want ErrItemLimit", err)
	}
}

func TestWearReducesDurability(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)

	state := mustWear(t, l, "p1", "blade", 3)
	if state.Current != 7 || state.Max != 10 {
		t.Fatalf("worn state = %d/%d, want 7/10", state.Current, state.Max)
	}
	if state.Broken {
		t.Fatal("blade reported broken at 7 durability")
	}
	stored, err := l.State("p1", "blade")
	if err != nil {
		t.Fatalf("State error = %v, want nil", err)
	}
	if stored.Current != 7 {
		t.Fatalf("stored durability = %d, want 7", stored.Current)
	}
}

func TestWearRejectsNonPositiveAmount(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)

	if _, err := l.Wear("p1", "blade", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero wear error = %v, want ErrInvalidAmount", err)
	}
	if _, err := l.Wear("p1", "blade", -2); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative wear error = %v, want ErrInvalidAmount", err)
	}
}

func TestWearEnforcesPerCallLimit(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 20)

	if _, err := l.Wear("p1", "blade", 11); !errors.Is(err, impl.ErrWearLimit) {
		t.Fatalf("oversized wear error = %v, want ErrWearLimit", err)
	}
	state, err := l.State("p1", "blade")
	if err != nil {
		t.Fatalf("State error = %v, want nil", err)
	}
	if state.Current != 20 {
		t.Fatalf("durability after rejected wear = %d, want 20", state.Current)
	}
}

func TestWearClampsAtZeroAndMarksBroken(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 5)
	mustWear(t, l, "p1", "blade", 3)

	state := mustWear(t, l, "p1", "blade", 3)
	if state.Current != 0 {
		t.Fatalf("clamped durability = %d, want 0", state.Current)
	}
	if !state.Broken {
		t.Fatal("blade not marked broken at zero durability")
	}
	broken := l.Broken("p1")
	if len(broken) != 1 || broken[0] != "blade" {
		t.Fatalf("Broken(p1) = %v, want [blade]", broken)
	}
}

func TestBrokenListsSortedItemIDs(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "zeta", 2)
	mustEquip(t, l, "p1", "alpha", 2)
	mustWear(t, l, "p1", "zeta", 2)
	mustWear(t, l, "p1", "alpha", 2)

	broken := l.Broken("p1")
	if len(broken) != 2 || broken[0] != "alpha" || broken[1] != "zeta" {
		t.Fatalf("Broken(p1) = %v, want [alpha zeta]", broken)
	}
}

func TestRepairChargesPerMissingPoint(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)
	mustWear(t, l, "p1", "blade", 4)

	cost, err := l.Repair("p1", "blade", 2)
	if err != nil {
		t.Fatalf("Repair error = %v, want nil", err)
	}
	if cost.Repaired != 2 || cost.Gold != 10 {
		t.Fatalf("repair cost = %+v, want repaired 2 gold 10", cost)
	}
	state, err := l.State("p1", "blade")
	if err != nil {
		t.Fatalf("State error = %v, want nil", err)
	}
	if state.Current != 8 {
		t.Fatalf("durability after repair = %d, want 8", state.Current)
	}
}

func TestRepairRejectsNonPositiveAmount(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)
	mustWear(t, l, "p1", "blade", 4)

	if _, err := l.Repair("p1", "blade", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero repair error = %v, want ErrInvalidAmount", err)
	}
	if _, err := l.Repair("p1", "blade", -3); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative repair error = %v, want ErrInvalidAmount", err)
	}
}

func TestSetRepairCapValidatesRange(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)

	if err := l.SetRepairCap("blade", 6); err != nil {
		t.Fatalf("SetRepairCap(6) error = %v, want nil", err)
	}
	if err := l.SetRepairCap("blade", 0); !errors.Is(err, impl.ErrInvalidCap) {
		t.Fatalf("zero cap error = %v, want ErrInvalidCap", err)
	}
	if err := l.SetRepairCap("blade", 11); !errors.Is(err, impl.ErrInvalidCap) {
		t.Fatalf("cap above max error = %v, want ErrInvalidCap", err)
	}
}

func TestPowerIgnoresBrokenItems(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "axe", 10)
	mustEquip(t, l, "p1", "bow", 3)
	mustWear(t, l, "p1", "axe", 4)
	mustWear(t, l, "p1", "bow", 3)

	if got := l.Power("p1"); got != 6 {
		t.Fatalf("Power(p1) = %d, want 6", got)
	}
}

func TestSweepPurgesBrokenItems(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 2)
	mustWear(t, l, "p1", "blade", 2)

	if got := l.Sweep(); got != 1 {
		t.Fatalf("Sweep() = %d, want 1", got)
	}
	if _, err := l.State("p1", "blade"); !errors.Is(err, impl.ErrUnknownItem) {
		t.Fatalf("State after sweep error = %v, want ErrUnknownItem", err)
	}
	if got := len(l.Broken("p1")); got != 0 {
		t.Fatalf("Broken(p1) after sweep = %d entries, want 0", got)
	}
}

func TestSnapshotRestoreKeepsLedger(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 10)
	mustEquip(t, l, "p1", "shield", 4)
	mustWear(t, l, "p1", "blade", 4)
	mustWear(t, l, "p1", "shield", 4)

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}

	restored := impl.NewDurabilityLedger(durabilityConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	state, err := restored.State("p1", "blade")
	if err != nil {
		t.Fatalf("restored State error = %v, want nil", err)
	}
	if state.Current != 6 {
		t.Fatalf("restored blade durability = %d, want 6", state.Current)
	}
	broken := restored.Broken("p1")
	if len(broken) != 1 || broken[0] != "shield" {
		t.Fatalf("restored Broken(p1) = %v, want [shield]", broken)
	}
	if got := restored.Power("p1"); got != 6 {
		t.Fatalf("restored Power(p1) = %d, want 6", got)
	}
}

func TestConcurrentWearIsAtomic(t *testing.T) {
	l := newDurabilityLedger(t)
	mustEquip(t, l, "p1", "blade", 40)

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		errs   []error
		states []impl.State
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				state, err := l.Wear("p1", "blade", 1)
				mu.Lock()
				if err != nil {
					errs = append(errs, err)
				} else {
					states = append(states, state)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	mu.Lock()
	collected := append([]error(nil), errs...)
	seen := append([]impl.State(nil), states...)
	mu.Unlock()
	if len(collected) != 0 {
		t.Fatalf("concurrent wear errors = %v, want none", collected)
	}
	for _, state := range seen {
		if state.Current < 0 || state.Current > 40 {
			t.Fatalf("concurrent wear returned durability %d, want within 0..40", state.Current)
		}
	}
	final, err := l.State("p1", "blade")
	if err != nil {
		t.Fatalf("State error = %v, want nil", err)
	}
	if final.Current != 0 {
		t.Fatalf("durability after 40 points of wear = %d, want 0", final.Current)
	}
}
