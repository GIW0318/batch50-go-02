package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other-04"
)

func ledgerConfig() impl.LedgerConfig {
	return impl.LedgerConfig{
		WindowSec:  1000,
		MaxTiers:   4,
		MaxRecords: 8,
	}
}

func newLedger(t *testing.T) *impl.AbandonPenaltyLedger {
	t.Helper()
	l := impl.NewAbandonPenaltyLedger(ledgerConfig())
	ladder := []impl.Tier{
		{Abandons: 1, CooldownSec: 300},
		{Abandons: 2, CooldownSec: 900},
		{Abandons: 3, CooldownSec: 3600},
	}
	if err := l.SetLadder(ladder); err != nil {
		t.Fatalf("SetLadder: %v", err)
	}
	return l
}

func TestRecordAbandonRejectsInvalidInput(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("", "p1", 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank match error = %v, want ErrInvalidInput", err)
	}
	if _, err := l.RecordAbandon("m1", "   ", 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank player error = %v, want ErrInvalidInput", err)
	}
	if _, err := l.RecordAbandon("m1", "p1", -1); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("negative time error = %v, want ErrInvalidTime", err)
	}
}

func TestRecordAbandonRaisesTierByWindowCount(t *testing.T) {
	l := newLedger(t)
	first, err := l.RecordAbandon("m1", "p1", 1000)
	if err != nil {
		t.Fatalf("first abandon: %v", err)
	}
	if first.Tier != 1 || first.Abandons != 1 {
		t.Fatalf("first penalty = %+v, want tier 1 with one abandon", first)
	}
	if first.Cooldown != 300 || first.Until != 1300 {
		t.Fatalf("first cooldown = %d until %d, want 300 until 1300", first.Cooldown, first.Until)
	}
	second, err := l.RecordAbandon("m2", "p1", 1010)
	if err != nil {
		t.Fatalf("second abandon: %v", err)
	}
	if second.Tier != 2 || second.Abandons != 2 {
		t.Fatalf("second penalty = %+v, want tier 2 with two abandons", second)
	}
	if second.Cooldown != 900 || second.Until != 1910 {
		t.Fatalf("second cooldown = %d until %d, want 900 until 1910", second.Cooldown, second.Until)
	}
	if second.Until <= first.Until {
		t.Fatalf("cooldown until decreased from %d to %d", first.Until, second.Until)
	}
}

func TestRecordAbandonPrunesOutsideWindow(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("first abandon: %v", err)
	}
	later, err := l.RecordAbandon("m2", "p1", 2500)
	if err != nil {
		t.Fatalf("later abandon: %v", err)
	}
	if later.Abandons != 1 {
		t.Fatalf("window abandons = %d, want 1 after pruning", later.Abandons)
	}
	if later.Tier != 1 {
		t.Fatalf("tier = %d, want 1", later.Tier)
	}
}

func TestCurrentReportsRemainingCooldown(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	p, err := l.Current("p1", 1100)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if p.Tier != 1 || p.Cooldown != 200 || p.Until != 1300 {
		t.Fatalf("current penalty = %+v, want tier 1 with 200s left until 1300", p)
	}
}

func TestCurrentRejectsUnknownPlayer(t *testing.T) {
	l := newLedger(t)
	if _, err := l.Current("ghost", 1000); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player error = %v, want ErrPlayerNotFound", err)
	}
}

func TestDecayClearsAfterCooldownExpires(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	if got := l.Decay("p1", 1299); got != 1 {
		t.Fatalf("decay before expiry = %d, want 1", got)
	}
	if got := l.Decay("p1", 1300); got != 0 {
		t.Fatalf("decay at expiry = %d, want 0", got)
	}
	p, err := l.Current("p1", 1300)
	if err != nil {
		t.Fatalf("Current at expiry: %v", err)
	}
	if p.Tier != 0 || p.Cooldown != 0 {
		t.Fatalf("penalty after expiry = %+v, want tier 0 with no cooldown", p)
	}
}

func TestRecordCompleteLowersOneTier(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("first abandon: %v", err)
	}
	if _, err := l.RecordAbandon("m2", "p1", 1010); err != nil {
		t.Fatalf("second abandon: %v", err)
	}
	afterFirst, err := l.RecordComplete("m3", "p1", 1020)
	if err != nil {
		t.Fatalf("first complete: %v", err)
	}
	if afterFirst.Tier != 1 {
		t.Fatalf("tier after one complete = %d, want 1", afterFirst.Tier)
	}
	afterSecond, err := l.RecordComplete("m4", "p1", 1030)
	if err != nil {
		t.Fatalf("second complete: %v", err)
	}
	if afterSecond.Tier != 0 {
		t.Fatalf("tier after two completes = %d, want 0", afterSecond.Tier)
	}
}

func TestRecordCompleteRejectsWithoutActivePenalty(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordComplete("m1", "p1", 1000); !errors.Is(err, impl.ErrNoActivePenalty) {
		t.Fatalf("complete without penalty error = %v, want ErrNoActivePenalty", err)
	}
	if _, err := l.RecordComplete("", "p1", 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank match error = %v, want ErrInvalidInput", err)
	}
}

func TestSetLadderRejectsInvalidTiers(t *testing.T) {
	l := impl.NewAbandonPenaltyLedger(ledgerConfig())
	if err := l.SetLadder(nil); !errors.Is(err, impl.ErrLadderInvalid) {
		t.Fatalf("empty ladder error = %v, want ErrLadderInvalid", err)
	}
	if err := l.SetLadder([]impl.Tier{{Abandons: 1, CooldownSec: 300}, {Abandons: 1, CooldownSec: 600}}); !errors.Is(err, impl.ErrLadderInvalid) {
		t.Fatalf("repeated threshold error = %v, want ErrLadderInvalid", err)
	}
	if err := l.SetLadder([]impl.Tier{{Abandons: 1, CooldownSec: 0}}); !errors.Is(err, impl.ErrLadderInvalid) {
		t.Fatalf("zero cooldown error = %v, want ErrLadderInvalid", err)
	}
	tooMany := []impl.Tier{
		{Abandons: 1, CooldownSec: 60},
		{Abandons: 2, CooldownSec: 120},
		{Abandons: 3, CooldownSec: 240},
		{Abandons: 4, CooldownSec: 480},
		{Abandons: 5, CooldownSec: 960},
	}
	if err := l.SetLadder(tooMany); !errors.Is(err, impl.ErrLadderLimit) {
		t.Fatalf("too many tiers error = %v, want ErrLadderLimit", err)
	}
}

func TestSetLadderDrivesCooldown(t *testing.T) {
	l := impl.NewAbandonPenaltyLedger(ledgerConfig())
	custom := []impl.Tier{
		{Abandons: 1, CooldownSec: 60},
		{Abandons: 2, CooldownSec: 120},
	}
	if err := l.SetLadder(custom); err != nil {
		t.Fatalf("SetLadder: %v", err)
	}
	first, err := l.RecordAbandon("m1", "p1", 1000)
	if err != nil {
		t.Fatalf("first abandon: %v", err)
	}
	if first.Cooldown != 60 || first.Until != 1060 {
		t.Fatalf("first cooldown = %d until %d, want 60 until 1060", first.Cooldown, first.Until)
	}
	second, err := l.RecordAbandon("m2", "p1", 1010)
	if err != nil {
		t.Fatalf("second abandon: %v", err)
	}
	if second.Cooldown != 120 || second.Until != 1130 {
		t.Fatalf("second cooldown = %d until %d, want 120 until 1130", second.Cooldown, second.Until)
	}
}

func TestForgiveClearsActivePenalty(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	if err := l.Forgive("p1", "  "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v, want ErrInvalidReason", err)
	}
	if err := l.Forgive("p1", "support gesture"); err != nil {
		t.Fatalf("Forgive: %v", err)
	}
	p, err := l.Current("p1", 1050)
	if err != nil {
		t.Fatalf("Current after forgive: %v", err)
	}
	if p.Tier != 0 || p.Cooldown != 0 {
		t.Fatalf("penalty after forgive = %+v, want cleared", p)
	}
	if err := l.Forgive("p1", "again"); !errors.Is(err, impl.ErrNoActivePenalty) {
		t.Fatalf("second forgive error = %v, want ErrNoActivePenalty", err)
	}
}

func TestForgiveRejectsUnknownPlayer(t *testing.T) {
	l := newLedger(t)
	if err := l.Forgive("ghost", "goodwill"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player error = %v, want ErrPlayerNotFound", err)
	}
}

func TestStatsCountsEvents(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("abandon p1: %v", err)
	}
	if _, err := l.RecordAbandon("m2", "p2", 1000); err != nil {
		t.Fatalf("abandon p2: %v", err)
	}
	if _, err := l.RecordComplete("m3", "p1", 1010); err != nil {
		t.Fatalf("complete p1: %v", err)
	}
	if err := l.Forgive("p2", "goodwill"); err != nil {
		t.Fatalf("forgive p2: %v", err)
	}
	st := l.Stats()
	if st.Abandons != 2 || st.Completes != 1 || st.Forgiven != 1 || st.Players != 2 {
		t.Fatalf("stats = %+v, want abandons 2 completes 1 forgiven 1 players 2", st)
	}
}

func TestSnapshotRestoreKeepsLedger(t *testing.T) {
	l := newLedger(t)
	if _, err := l.RecordAbandon("m1", "p1", 1000); err != nil {
		t.Fatalf("first abandon: %v", err)
	}
	if _, err := l.RecordAbandon("m2", "p1", 1010); err != nil {
		t.Fatalf("second abandon: %v", err)
	}
	raw, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	fresh := impl.NewAbandonPenaltyLedger(ledgerConfig())
	if err := fresh.Restore(raw); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	p, err := fresh.Current("p1", 1100)
	if err != nil {
		t.Fatalf("Current after restore: %v", err)
	}
	if p.Tier != 2 || p.Until != 1910 || p.Cooldown != 810 {
		t.Fatalf("restored penalty = %+v, want tier 2 with 810s left until 1910", p)
	}
	after, err := fresh.RecordComplete("m3", "p1", 1110)
	if err != nil {
		t.Fatalf("complete after restore: %v", err)
	}
	if after.Tier != 1 {
		t.Fatalf("tier after restore and complete = %d, want 1", after.Tier)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	l := impl.NewAbandonPenaltyLedger(ledgerConfig())
	if err := l.Restore([]byte("@@broken@@")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}
