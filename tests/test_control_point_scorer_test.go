package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-dev-02"
)

func pointConfig() impl.ScoreConfig {
	return impl.ScoreConfig{
		PointsPerSecond:    3,
		CapturePoints:      10,
		TargetScore:        100,
		StreakThreshold:    1000,
		StreakFactor:       1.5,
		MaxScore:           1000,
		MaxPoints:          6,
		MaxTeamsPerContest: 3,
	}
}

func newPointScorer(t *testing.T) *impl.ControlPointScorer {
	t.Helper()
	return impl.NewControlPointScorer(pointConfig())
}

func mustAddPoint(t *testing.T, s *impl.ControlPointScorer, id string, pos impl.Vec2, radius float64) {
	t.Helper()
	if err := s.AddPoint(id, pos, radius); err != nil {
		t.Fatalf("AddPoint(%q) error = %v, want nil", id, err)
	}
}

func mustSetOwner(t *testing.T, s *impl.ControlPointScorer, pointID, team string) {
	t.Helper()
	if err := s.SetOwner(pointID, team); err != nil {
		t.Fatalf("SetOwner(%q, %q) error = %v, want nil", pointID, team, err)
	}
}

func mustTickScore(t *testing.T, s *impl.ControlPointScorer, dt float64) impl.ScoreDelta {
	t.Helper()
	delta, err := s.Tick(dt)
	if err != nil {
		t.Fatalf("Tick(%v) error = %v, want nil", dt, err)
	}
	return delta
}

func TestAddPointValidatesInput(t *testing.T) {
	s := newPointScorer(t)

	if err := s.AddPoint("", impl.Vec2{}, 5); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank point error = %v, want ErrBlankIdentifier", err)
	}
	if err := s.AddPoint("p1", impl.Vec2{}, 0); !errors.Is(err, impl.ErrInvalidRadius) {
		t.Fatalf("zero radius error = %v, want ErrInvalidRadius", err)
	}
	if err := s.AddPoint("p1", impl.Vec2{X: 1}, 5); err != nil {
		t.Fatalf("valid point error = %v, want nil", err)
	}
}

func TestAddPointEnforcesLimit(t *testing.T) {
	cfg := pointConfig()
	cfg.MaxPoints = 2
	s := impl.NewControlPointScorer(cfg)

	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustAddPoint(t, s, "p2", impl.Vec2{X: 20}, 5)

	if err := s.AddPoint("p3", impl.Vec2{X: 40}, 5); !errors.Is(err, impl.ErrPointLimit) {
		t.Fatalf("third point error = %v, want ErrPointLimit", err)
	}
}

func TestAddPointRejectsDuplicate(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)

	if err := s.AddPoint("p1", impl.Vec2{X: 9}, 5); !errors.Is(err, impl.ErrPointExists) {
		t.Fatalf("duplicate point error = %v, want ErrPointExists", err)
	}
}

func TestSetOwnerRejectsUnknownPoint(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)

	if err := s.SetOwner("ghost", "alpha"); !errors.Is(err, impl.ErrUnknownPoint) {
		t.Fatalf("unknown point error = %v, want ErrUnknownPoint", err)
	}
	if err := s.SetOwner("p1", " "); !errors.Is(err, impl.ErrBlankTeam) {
		t.Fatalf("blank team error = %v, want ErrBlankTeam", err)
	}
	if err := s.SetOwner("p1", "alpha"); err != nil {
		t.Fatalf("valid owner error = %v, want nil", err)
	}
}

func TestSetOwnerAwardsCapturePoints(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, s, "p1", "alpha")

	if got := s.Score("alpha"); got != 10 {
		t.Fatalf("Score(alpha) after first capture = %d, want 10", got)
	}
	if got := s.Score("bravo"); got != 0 {
		t.Fatalf("Score(bravo) = %d, want 0", got)
	}
	if owner, ok := s.Owner("p1"); !ok || owner != "alpha" {
		t.Fatalf("Owner(p1) = %q/%v, want alpha/true", owner, ok)
	}
}

func TestContestMarksPointContested(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, s, "p1", "alpha")

	if err := s.Contest("p1", []string{"alpha", "bravo"}); err != nil {
		t.Fatalf("Contest error = %v, want nil", err)
	}
	if !s.Contested("p1") {
		t.Fatal("Contested(p1) = false, want true after two-team contest")
	}
}

func TestContestRequiresTwoTeams(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)

	if err := s.Contest("p1", []string{"alpha"}); !errors.Is(err, impl.ErrContestTeams) {
		t.Fatalf("single team contest error = %v, want ErrContestTeams", err)
	}
	if err := s.Contest("p1", []string{"alpha", "alpha"}); !errors.Is(err, impl.ErrContestTeams) {
		t.Fatalf("duplicate team contest error = %v, want ErrContestTeams", err)
	}
	if err := s.Contest("p1", nil); !errors.Is(err, impl.ErrContestTeams) {
		t.Fatalf("empty contest error = %v, want ErrContestTeams", err)
	}
}

func TestTickScoresHeldPoints(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustAddPoint(t, s, "p2", impl.Vec2{X: 20}, 5)
	mustSetOwner(t, s, "p1", "alpha")
	mustSetOwner(t, s, "p2", "alpha")

	delta := mustTickScore(t, s, 1)
	if delta.Deltas["alpha"] != 6 {
		t.Fatalf("tick delta for alpha = %v, want 6", delta.Deltas["alpha"])
	}
	if delta.Totals["alpha"] != 26 {
		t.Fatalf("tick total for alpha = %v, want 26", delta.Totals["alpha"])
	}
	if got := s.Score("alpha"); got != 26 {
		t.Fatalf("Score(alpha) = %d, want 26", got)
	}
}

func TestTickSkipsContestedPoint(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, s, "p1", "alpha")
	if err := s.Contest("p1", []string{"alpha", "bravo"}); err != nil {
		t.Fatalf("Contest error = %v, want nil", err)
	}

	delta := mustTickScore(t, s, 1)
	if len(delta.Deltas) != 0 {
		t.Fatalf("contested tick deltas = %v, want empty", delta.Deltas)
	}
	if got := s.Score("alpha"); got != 10 {
		t.Fatalf("Score(alpha) during contest = %d, want 10", got)
	}
}

func TestTickRejectsNonPositiveDelta(t *testing.T) {
	s := newPointScorer(t)

	if _, err := s.Tick(0); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("zero delta error = %v, want ErrBadDelta", err)
	}
	if _, err := s.Tick(-1); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("negative delta error = %v, want ErrBadDelta", err)
	}
}

func TestScoreReachesWinner(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, s, "p1", "alpha")

	for i := 0; i < 30; i++ {
		mustTickScore(t, s, 1)
	}

	if got := s.Score("alpha"); got != 100 {
		t.Fatalf("Score(alpha) after ticks = %d, want 100", got)
	}
	if winner, ok := s.Winner(); !ok || winner != "alpha" {
		t.Fatalf("Winner() = %q/%v, want alpha/true", winner, ok)
	}
}

func TestSuddenDeathRequiresTie(t *testing.T) {
	leading := newPointScorer(t)
	mustAddPoint(t, leading, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, leading, "p1", "alpha")
	mustTickScore(t, leading, 1)
	if err := leading.SuddenDeath(true); !errors.Is(err, impl.ErrNotTied) {
		t.Fatalf("sudden death without tie error = %v, want ErrNotTied", err)
	}

	tied := newPointScorer(t)
	mustAddPoint(t, tied, "p1", impl.Vec2{}, 5)
	mustAddPoint(t, tied, "p2", impl.Vec2{X: 20}, 5)
	mustSetOwner(t, tied, "p1", "alpha")
	mustSetOwner(t, tied, "p2", "bravo")
	mustTickScore(t, tied, 1)
	if s1, s2 := tied.Score("alpha"), tied.Score("bravo"); s1 != s2 {
		t.Fatalf("tied scores = %d/%d, want equal", s1, s2)
	}
	if err := tied.SuddenDeath(true); err != nil {
		t.Fatalf("SuddenDeath(true) on tie error = %v, want nil", err)
	}
}

func TestResetClearsMatch(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustSetOwner(t, s, "p1", "alpha")
	mustTickScore(t, s, 1)

	if err := s.Reset(); err != nil {
		t.Fatalf("Reset error = %v, want nil", err)
	}
	if got := s.Score("alpha"); got != 0 {
		t.Fatalf("Score(alpha) after reset = %d, want 0", got)
	}
	if _, ok := s.Owner("p1"); ok {
		t.Fatal("Owner(p1) still present after reset")
	}
	if _, ok := s.Winner(); ok {
		t.Fatal("Winner() still set after reset")
	}
	if got := len(s.Points()); got != 0 {
		t.Fatalf("Points() after reset = %d, want 0", got)
	}
}

func TestSnapshotRestoreKeepsScores(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustAddPoint(t, s, "p2", impl.Vec2{X: 20}, 5)
	mustSetOwner(t, s, "p1", "alpha")
	mustSetOwner(t, s, "p2", "alpha")
	mustTickScore(t, s, 1)

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}

	restored := impl.NewControlPointScorer(pointConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if got := restored.Score("alpha"); got != 26 {
		t.Fatalf("restored Score(alpha) = %d, want 26", got)
	}
	if owner, ok := restored.Owner("p1"); !ok || owner != "alpha" {
		t.Fatalf("restored Owner(p1) = %q/%v, want alpha/true", owner, ok)
	}
	if restored.Contested("p1") {
		t.Fatal("restored Contested(p1) = true, want false")
	}
}

func TestConcurrentReadersSeeStableScores(t *testing.T) {
	s := newPointScorer(t)
	mustAddPoint(t, s, "p1", impl.Vec2{}, 5)
	mustAddPoint(t, s, "p2", impl.Vec2{X: 20}, 5)
	mustSetOwner(t, s, "p1", "alpha")
	mustSetOwner(t, s, "p2", "alpha")
	mustTickScore(t, s, 1)

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed bool
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if s.Score("alpha") != 26 {
					mu.Lock()
					failed = true
					mu.Unlock()
					return
				}
				if owner, ok := s.Owner("p1"); !ok || owner != "alpha" {
					mu.Lock()
					failed = true
					mu.Unlock()
					return
				}
				if s.Contested("p1") {
					mu.Lock()
					failed = true
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if failed {
		t.Fatal("concurrent readers observed inconsistent scores or ownership")
	}
}
