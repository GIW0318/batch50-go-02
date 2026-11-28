package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other-01"
)

func draftConfig() impl.DraftConfig {
	return impl.DraftConfig{
		MaxSeats:   4,
		MaxMatches: 8,
		MaxPool:    20,
		BanRounds:  2,
		PickRounds: 2,
		TurnMs:     30000,
	}
}

func draftPool() []string {
	return []string{"h01", "h02", "h03", "h04", "h05", "h06", "h07", "h08", "h09", "h10", "h11", "h12"}
}

func newDraftArbiter(t *testing.T) *impl.DraftPhaseArbiter {
	t.Helper()
	a := impl.NewDraftPhaseArbiter(draftConfig())
	if err := a.SetClock(func() int64 { return 1000 }); err != nil {
		t.Fatalf("SetClock: %v", err)
	}
	if err := a.DefinePool(draftPool()); err != nil {
		t.Fatalf("DefinePool: %v", err)
	}
	return a
}

func startDraft(t *testing.T) (*impl.DraftPhaseArbiter, impl.Phase) {
	t.Helper()
	a := newDraftArbiter(t)
	p, err := a.Start("match-1", 2)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return a, p
}

func TestDefinePoolRejectsEmptyDuplicateAndBlank(t *testing.T) {
	a := impl.NewDraftPhaseArbiter(draftConfig())
	if err := a.DefinePool(nil); !errors.Is(err, impl.ErrPoolEmpty) {
		t.Fatalf("empty pool error = %v, want ErrPoolEmpty", err)
	}
	if err := a.DefinePool([]string{"h01", "h01"}); !errors.Is(err, impl.ErrPoolDuplicate) {
		t.Fatalf("duplicate pool error = %v, want ErrPoolDuplicate", err)
	}
	if err := a.DefinePool([]string{"h01", "   "}); !errors.Is(err, impl.ErrPoolBlank) {
		t.Fatalf("blank pool error = %v, want ErrPoolBlank", err)
	}
}

func TestDefinePoolRejectsOversizedPool(t *testing.T) {
	cfg := draftConfig()
	cfg.MaxPool = 3
	a := impl.NewDraftPhaseArbiter(cfg)
	if err := a.DefinePool([]string{"h01", "h02", "h03", "h04"}); !errors.Is(err, impl.ErrPoolTooLarge) {
		t.Fatalf("oversized pool error = %v, want ErrPoolTooLarge", err)
	}
}

func TestStartRejectsMissingPool(t *testing.T) {
	a := impl.NewDraftPhaseArbiter(draftConfig())
	if _, err := a.Start("match-1", 2); !errors.Is(err, impl.ErrPoolUndefined) {
		t.Fatalf("start without pool error = %v, want ErrPoolUndefined", err)
	}
}

func TestStartRejectsSeatCountOutOfRange(t *testing.T) {
	a := newDraftArbiter(t)
	if _, err := a.Start("match-low", 0); !errors.Is(err, impl.ErrSeatsOutOfRange) {
		t.Fatalf("seat count 0 error = %v, want ErrSeatsOutOfRange", err)
	}
	if _, err := a.Start("match-high", 5); !errors.Is(err, impl.ErrSeatsOutOfRange) {
		t.Fatalf("seat count 5 error = %v, want ErrSeatsOutOfRange", err)
	}
}

func TestStartRejectsDuplicateMatch(t *testing.T) {
	a, _ := startDraft(t)
	if _, err := a.Start("match-1", 2); !errors.Is(err, impl.ErrMatchExists) {
		t.Fatalf("duplicate match error = %v, want ErrMatchExists", err)
	}
}

func TestStartOpensBanForFirstSeat(t *testing.T) {
	a := newDraftArbiter(t)
	p, err := a.Start("match-1", 2)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if p.MatchID != "match-1" || p.Round != 1 || p.Step != impl.StepBan || p.Seat != "1" {
		t.Fatalf("opening phase = %+v, want match-1 round 1 ban seat 1", p)
	}
	if p.Remaining != 30000 {
		t.Fatalf("remaining = %d, want 30000", p.Remaining)
	}
	if p.Done {
		t.Fatalf("opening phase must not be done")
	}
}

func TestBanRejectsHeroOutsidePool(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "1", "not-a-hero"); !errors.Is(err, impl.ErrNotInPool) {
		t.Fatalf("off-pool ban error = %v, want ErrNotInPool", err)
	}
}

func TestBanRejectsRepeatedHero(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "1", "h01"); err != nil {
		t.Fatalf("first ban: %v", err)
	}
	if err := a.Ban("match-1", "2", "h01"); !errors.Is(err, impl.ErrHeroUsed) {
		t.Fatalf("repeat ban error = %v, want ErrHeroUsed", err)
	}
}

func TestBanRejectsSeatNotOnTheClock(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "2", "h01"); !errors.Is(err, impl.ErrNotYourTurn) {
		t.Fatalf("off-clock ban error = %v, want ErrNotYourTurn", err)
	}
}

func TestBanAdvancesSeatsInSnakeOrder(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "1", "h01"); err != nil {
		t.Fatalf("ban seat 1: %v", err)
	}
	p, err := a.State("match-1")
	if err != nil {
		t.Fatalf("State after first ban: %v", err)
	}
	if p.Round != 1 || p.Seat != "2" {
		t.Fatalf("after seat 1 = round %d seat %q, want round 1 seat 2", p.Round, p.Seat)
	}
	if err := a.Ban("match-1", "2", "h02"); err != nil {
		t.Fatalf("ban seat 2: %v", err)
	}
	p, err = a.State("match-1")
	if err != nil {
		t.Fatalf("State after second ban: %v", err)
	}
	if p.Round != 2 || p.Seat != "2" {
		t.Fatalf("after round 1 = round %d seat %q, want round 2 seat 2", p.Round, p.Seat)
	}
	if err := a.Ban("match-1", "2", "h03"); err != nil {
		t.Fatalf("ban seat 2 first: %v", err)
	}
	p, err = a.State("match-1")
	if err != nil {
		t.Fatalf("State after third ban: %v", err)
	}
	if p.Round != 2 || p.Seat != "1" {
		t.Fatalf("snake order = round %d seat %q, want round 2 seat 1", p.Round, p.Seat)
	}
}

func TestBanSameSeatSameRoundIsIdempotent(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "1", "h01"); err != nil {
		t.Fatalf("first ban: %v", err)
	}
	if err := a.Ban("match-1", "1", "h01"); err != nil {
		t.Fatalf("replayed ban must be idempotent, got %v", err)
	}
	p, err := a.State("match-1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if len(p.Banned) != 1 || p.Banned[0] != "h01" {
		t.Fatalf("banned = %v, want [h01]", p.Banned)
	}
	if p.Seat != "2" {
		t.Fatalf("seat after replay = %q, want 2", p.Seat)
	}
}

func TestPickRequiresPickStep(t *testing.T) {
	a, _ := startDraft(t)
	if _, err := a.Pick("match-1", "1", "h01"); !errors.Is(err, impl.ErrWrongStep) {
		t.Fatalf("pick during ban error = %v, want ErrWrongStep", err)
	}
}

func TestPickRecordsSelections(t *testing.T) {
	a, _ := startDraft(t)
	bans := []struct {
		seat string
		hero string
	}{
		{"1", "h01"},
		{"2", "h02"},
		{"2", "h03"},
		{"1", "h04"},
	}
	for _, b := range bans {
		if err := a.Ban("match-1", b.seat, b.hero); err != nil {
			t.Fatalf("ban %s by seat %s: %v", b.hero, b.seat, err)
		}
	}
	p, err := a.State("match-1")
	if err != nil {
		t.Fatalf("State at pick step: %v", err)
	}
	if p.Step != impl.StepPick || p.Round != 3 || p.Seat != "1" {
		t.Fatalf("pick step phase = %+v, want round 3 pick seat 1", p)
	}
	next, err := a.Pick("match-1", "1", "h05")
	if err != nil {
		t.Fatalf("Pick: %v", err)
	}
	if len(next.Picked) != 1 || next.Picked[0] != "h05" {
		t.Fatalf("picked = %v, want [h05]", next.Picked)
	}
	if next.Seat != "2" {
		t.Fatalf("seat after pick = %q, want 2", next.Seat)
	}
}

func TestTimeoutAdvancesPhaseWithoutStall(t *testing.T) {
	a, _ := startDraft(t)
	p, err := a.Timeout("match-1")
	if err != nil {
		t.Fatalf("first timeout: %v", err)
	}
	if len(p.Banned) != 1 {
		t.Fatalf("banned count after timeout = %d, want 1", len(p.Banned))
	}
	if p.Round != 1 || p.Seat != "2" || p.Done {
		t.Fatalf("phase after timeout = %+v, want round 1 seat 2 running", p)
	}
	p, err = a.Timeout("match-1")
	if err != nil {
		t.Fatalf("second timeout: %v", err)
	}
	if len(p.Banned) != 2 {
		t.Fatalf("banned count after second timeout = %d, want 2", len(p.Banned))
	}
	if p.Round != 2 || p.Seat != "2" {
		t.Fatalf("phase after second timeout = %+v, want round 2 seat 2", p)
	}
}

func TestSnapshotRestoreKeepsProgress(t *testing.T) {
	a, _ := startDraft(t)
	if err := a.Ban("match-1", "1", "h01"); err != nil {
		t.Fatalf("ban: %v", err)
	}
	raw, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	b := newDraftArbiter(t)
	if err := b.Restore(raw); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	p, err := b.State("match-1")
	if err != nil {
		t.Fatalf("State after restore: %v", err)
	}
	if p.Seat != "2" || p.Round != 1 || len(p.Banned) != 1 || p.Banned[0] != "h01" {
		t.Fatalf("restored phase = %+v, want round 1 seat 2 with h01 banned", p)
	}
	if err := b.Ban("match-1", "2", "h02"); err != nil {
		t.Fatalf("ban after restore: %v", err)
	}
	c := impl.NewDraftPhaseArbiter(draftConfig())
	if err := c.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}
