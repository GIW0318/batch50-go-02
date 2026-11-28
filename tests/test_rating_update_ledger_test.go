package task

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-dev-04"
)

func ratingConfig() impl.RatingConfig {
	return impl.RatingConfig{
		DefaultRating:     1500,
		MinRating:         900,
		MaxRating:         2100,
		ProvisionalGames:  10,
		ProvisionalK:      80,
		TransitionK:       48,
		EstablishedK:      32,
		MaxTeams:          4,
		MaxPlayersPerTeam: 3,
		MaxPlayers:        16,
	}
}

func newRatingLedger(t *testing.T) *impl.RatingUpdateLedger {
	t.Helper()
	return impl.NewRatingUpdateLedger(ratingConfig())
}

func mustRegister(t *testing.T, l *impl.RatingUpdateLedger, playerID string, rating float64) {
	t.Helper()
	if err := l.Register(playerID, rating); err != nil {
		t.Fatalf("Register(%q, %v) error = %v, want nil", playerID, rating, err)
	}
}

func TestRegisterValidatesPlayerID(t *testing.T) {
	l := newRatingLedger(t)

	if err := l.Register("  ", 1500); !errors.Is(err, impl.ErrBlankPlayer) {
		t.Fatalf("blank player error = %v, want ErrBlankPlayer", err)
	}
	if err := l.Register("A", 1500); err != nil {
		t.Fatalf("valid register error = %v, want nil", err)
	}
}

func TestRegisterRejectsDuplicateAndLimit(t *testing.T) {
	cfg := ratingConfig()
	cfg.MaxPlayers = 2
	l := impl.NewRatingUpdateLedger(cfg)

	mustRegister(t, l, "A", 1500)
	if err := l.Register("A", 1600); !errors.Is(err, impl.ErrPlayerExists) {
		t.Fatalf("duplicate register error = %v, want ErrPlayerExists", err)
	}
	mustRegister(t, l, "B", 1500)
	if err := l.Register("C", 1500); !errors.Is(err, impl.ErrPlayerLimit) {
		t.Fatalf("third register error = %v, want ErrPlayerLimit", err)
	}
}

func TestRegisterRejectsOutOfRangeRating(t *testing.T) {
	l := newRatingLedger(t)

	if err := l.Register("A", 800); !errors.Is(err, impl.ErrRatingRange) {
		t.Fatalf("low rating error = %v, want ErrRatingRange", err)
	}
	if err := l.Register("A", 2200); !errors.Is(err, impl.ErrRatingRange) {
		t.Fatalf("high rating error = %v, want ErrRatingRange", err)
	}
}

func TestPreviewRequiresRegisteredPlayers(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)

	_, err := l.Preview("m1", [][]string{{"A"}, {"ghost"}}, 0)
	if !errors.Is(err, impl.ErrUnknownPlayer) {
		t.Fatalf("unregistered preview error = %v, want ErrUnknownPlayer", err)
	}
}

func TestPreviewValidatesWinnerIndex(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)
	teams := [][]string{{"A"}, {"B"}}

	if _, err := l.Preview("", teams, 0); !errors.Is(err, impl.ErrBlankMatch) {
		t.Fatalf("blank match error = %v, want ErrBlankMatch", err)
	}
	if _, err := l.Preview("m1", teams, 2); !errors.Is(err, impl.ErrInvalidWinner) {
		t.Fatalf("winner out of range error = %v, want ErrInvalidWinner", err)
	}
	if _, err := l.Preview("m1", teams, -2); !errors.Is(err, impl.ErrInvalidWinner) {
		t.Fatalf("winner below draw error = %v, want ErrInvalidWinner", err)
	}
}

func TestPreviewDoesNotMutateRatings(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)

	deltas, err := l.Preview("m1", [][]string{{"A"}, {"B"}}, 0)
	if err != nil {
		t.Fatalf("Preview error = %v, want nil", err)
	}
	if len(deltas) != 2 {
		t.Fatalf("preview deltas = %d, want 2", len(deltas))
	}
	if got := l.Rating("A"); got != 1600 {
		t.Fatalf("Rating(A) after preview = %v, want 1600", got)
	}
	if got := l.Rating("B"); got != 1400 {
		t.Fatalf("Rating(B) after preview = %v, want 1400", got)
	}
}

func TestSubmitAppliesDeltas(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)

	deltas, err := l.Submit("m1", [][]string{{"A"}, {"B"}}, 0)
	if err != nil {
		t.Fatalf("Submit error = %v, want nil", err)
	}
	if len(deltas) != 2 {
		t.Fatalf("submitted deltas = %d, want 2", len(deltas))
	}

	ratingA := l.Rating("A")
	ratingB := l.Rating("B")
	if ratingA <= 1600 {
		t.Fatalf("Rating(A) = %v, want above 1600", ratingA)
	}
	if ratingB >= 1400 {
		t.Fatalf("Rating(B) = %v, want below 1400", ratingB)
	}
	if math.Abs((ratingA+ratingB)-3000) > 1e-6 {
		t.Fatalf("rating sum = %v, want 3000", ratingA+ratingB)
	}
}

func TestSubmitIsIdempotentPerMatch(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)
	teams := [][]string{{"A"}, {"B"}}

	first, err := l.Submit("m1", teams, 0)
	if err != nil {
		t.Fatalf("first Submit error = %v, want nil", err)
	}
	afterFirst := l.Rating("A")

	second, err := l.Submit("m1", teams, 1)
	if err != nil {
		t.Fatalf("second Submit error = %v, want nil", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated Submit deltas = %v, want first result %v", second, first)
	}
	if got := l.Rating("A"); got != afterFirst {
		t.Fatalf("Rating(A) after repeated submit = %v, want %v", got, afterFirst)
	}
}

func TestProvisionalFlagForNewPlayer(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1500)

	if !l.Provisional("A") {
		t.Fatal("Provisional(A) = false, want true for a new player")
	}
	if l.Provisional("ghost") {
		t.Fatal("Provisional(ghost) = true, want false for an unknown player")
	}
}

func TestSetKFactorValidatesStageAndValue(t *testing.T) {
	l := newRatingLedger(t)

	if err := l.SetKFactor("casual", 32); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("unknown stage error = %v, want ErrUnknownStage", err)
	}
	if err := l.SetKFactor(impl.StageEstablished, 0); !errors.Is(err, impl.ErrInvalidK) {
		t.Fatalf("zero k error = %v, want ErrInvalidK", err)
	}
	if err := l.SetKFactor(impl.StageEstablished, 64); err != nil {
		t.Fatalf("valid k error = %v, want nil", err)
	}
}

func TestRatingClampedToBounds(t *testing.T) {
	cfg := ratingConfig()
	cfg.MinRating = 900
	cfg.MaxRating = 1400
	l := impl.NewRatingUpdateLedger(cfg)
	mustRegister(t, l, "A", 1400)
	mustRegister(t, l, "B", 1000)

	deltas, err := l.Submit("m1", [][]string{{"A"}, {"B"}}, 0)
	if err != nil {
		t.Fatalf("Submit error = %v, want nil", err)
	}
	if got := l.Rating("A"); got != 1400 {
		t.Fatalf("Rating(A) after win at cap = %v, want 1400", got)
	}
	if len(deltas) != 2 || deltas[0].After != 1400 || deltas[0].Change != 0 {
		t.Fatalf("clamped delta = %+v, want After 1400 and Change 0", deltas)
	}
}

func TestRollbackRestoresMatchDeltas(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)

	if _, err := l.Submit("m1", [][]string{{"A"}, {"B"}}, 0); err != nil {
		t.Fatalf("Submit error = %v, want nil", err)
	}
	if got := l.Rating("A"); got == 1600 {
		t.Fatalf("Rating(A) after submit = %v, want changed", got)
	}
	if err := l.Rollback("m1"); err != nil {
		t.Fatalf("Rollback error = %v, want nil", err)
	}
	if got := l.Rating("A"); math.Abs(got-1600) > 1e-6 {
		t.Fatalf("Rating(A) after rollback = %v, want 1600", got)
	}
	if got := l.Rating("B"); math.Abs(got-1400) > 1e-6 {
		t.Fatalf("Rating(B) after rollback = %v, want 1400", got)
	}
	if err := l.Rollback("m1"); !errors.Is(err, impl.ErrMatchRolledBack) {
		t.Fatalf("second rollback error = %v, want ErrMatchRolledBack", err)
	}
}

func TestSnapshotRestoreKeepsRatings(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)
	if _, err := l.Submit("m1", [][]string{{"A"}, {"B"}}, 0); err != nil {
		t.Fatalf("Submit error = %v, want nil", err)
	}

	before := l.Rating("A")
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}

	restored := impl.NewRatingUpdateLedger(ratingConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if got := restored.Rating("A"); math.Abs(got-before) > 1e-9 {
		t.Fatalf("restored Rating(A) = %v, want %v", got, before)
	}
	if !restored.Provisional("A") {
		t.Fatal("restored Provisional(A) = false, want true")
	}
	if got := restored.Matches("A"); got != 1 {
		t.Fatalf("restored Matches(A) = %d, want 1", got)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	l := newRatingLedger(t)

	if err := l.Restore([]byte("not a rating snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}

func TestConcurrentSubmitSingleApplication(t *testing.T) {
	l := newRatingLedger(t)
	mustRegister(t, l, "A", 1600)
	mustRegister(t, l, "B", 1400)
	teams := [][]string{{"A"}, {"B"}}

	type result struct {
		deltas []impl.Delta
		err    error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			deltas, err := l.Submit("m1", teams, 0)
			results <- result{deltas: deltas, err: err}
		}()
	}
	wg.Wait()
	close(results)

	var first []impl.Delta
	for got := range results {
		if got.err != nil {
			t.Fatalf("concurrent Submit error = %v, want nil", got.err)
		}
		if first == nil {
			first = got.deltas
			continue
		}
		if !reflect.DeepEqual(first, got.deltas) {
			t.Fatalf("concurrent Submit deltas = %v, want %v", got.deltas, first)
		}
	}
	if len(first) != 2 {
		t.Fatalf("concurrent Submit returned %d deltas, want 2", len(first))
	}
	if got := l.Rating("A"); math.Abs(got-first[0].After) > 1e-9 {
		t.Fatalf("Rating(A) = %v, want %v applied exactly once", got, first[0].After)
	}
}
