package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch50-go-game-other2-03"
)

func fishingConfig() impl.FishingConfig {
	return impl.FishingConfig{
		MaxTicks:     40,
		BreakTension: 100,
		MaxTension:   120,
		ReelStep:     30,
		SlackRelief:  30,
		StruggleStep: 0,
		StaminaStart: 100,
		StaminaDrain: 10,
	}
}

func newFishingSolver(t *testing.T, cfg impl.FishingConfig, durability int) *impl.FishingTensionSolver {
	t.Helper()
	solver, err := impl.NewFishingTensionSolver(cfg, durability)
	if err != nil {
		t.Fatalf("NewFishingTensionSolver: %v", err)
	}
	if solver == nil {
		t.Fatal("NewFishingTensionSolver returned nil")
	}
	return solver
}

func nearlyEqual(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestNewRejectsNonPositiveMaxTicks(t *testing.T) {
	cfg := fishingConfig()
	cfg.MaxTicks = 0
	if _, err := impl.NewFishingTensionSolver(cfg, 3); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero max ticks error = %v, want ErrInvalidConfig", err)
	}
}

func TestNewRejectsZeroDurability(t *testing.T) {
	if _, err := impl.NewFishingTensionSolver(fishingConfig(), 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero durability error = %v, want ErrInvalidConfig", err)
	}
}

func TestTickBeforeStartReturnsError(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if _, err := solver.Tick(impl.TickInput{Reel: true}); !errors.Is(err, impl.ErrNotStarted) {
		t.Fatalf("tick before start error = %v, want ErrNotStarted", err)
	}
	if got := solver.State(); got != impl.StateIdle {
		t.Fatalf("state = %q, want %q", got, impl.StateIdle)
	}
	if got := solver.TicksUsed(); got != 0 {
		t.Fatalf("ticks used = %d, want 0", got)
	}
}

func TestStartEntersReelingState(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := solver.State(); got != impl.StateReeling {
		t.Fatalf("state = %q, want %q", got, impl.StateReeling)
	}
	if got := solver.TicksUsed(); got != 0 {
		t.Fatalf("ticks used = %d, want 0", got)
	}
	if got := solver.Stamina(); !nearlyEqual(got, 100) {
		t.Fatalf("stamina = %v, want 100", got)
	}
	if got := solver.Durability(); got != 3 {
		t.Fatalf("durability = %d, want 3", got)
	}
}

func TestReelRaisesTension(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	first, err := solver.Tick(impl.TickInput{Reel: true})
	if err != nil {
		t.Fatalf("first reel tick: %v", err)
	}
	afterFirst := solver.Tension()
	if afterFirst <= 0 {
		t.Fatalf("tension after reel = %v, want positive", afterFirst)
	}
	if !nearlyEqual(first.Tension, afterFirst) {
		t.Fatalf("result tension = %v, solver tension = %v", first.Tension, afterFirst)
	}
	if first.Broke {
		t.Fatal("first reel tick must not break the line")
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
		t.Fatalf("second reel tick: %v", err)
	}
	if got := solver.Tension(); got <= afterFirst {
		t.Fatalf("tension after second reel = %v, want above %v", got, afterFirst)
	}
	if got := solver.TicksUsed(); got != 2 {
		t.Fatalf("ticks used = %d, want 2", got)
	}
}

func TestSlackLowersTension(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
	}
	before := solver.Tension()
	if _, err := solver.Tick(impl.TickInput{Slack: true}); err != nil {
		t.Fatalf("slack tick: %v", err)
	}
	after := solver.Tension()
	if !nearlyEqual(after, before-30) {
		t.Fatalf("tension after slack = %v, want %v", after, before-30)
	}
	if got := solver.State(); got != impl.StateReeling {
		t.Fatalf("state after slack = %q, want %q", got, impl.StateReeling)
	}
}

func TestBreakStrictlyAboveThreshold(t *testing.T) {
	cfg := fishingConfig()
	cfg.ReelStep = 40
	solver := newFishingSolver(t, cfg, 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	broke := false
	for i := 0; i < 10; i++ {
		result, err := solver.Tick(impl.TickInput{Reel: true})
		if errors.Is(err, impl.ErrRoundOver) {
			break
		}
		if err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
		if result.Broke {
			broke = true
			break
		}
	}
	if !broke {
		t.Fatalf("no break after repeated reeling, tension %v", solver.Tension())
	}
	if got := solver.State(); got != impl.StateBroken {
		t.Fatalf("state = %q, want %q", got, impl.StateBroken)
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); !errors.Is(err, impl.ErrRoundOver) {
		t.Fatalf("tick after break error = %v, want ErrRoundOver", err)
	}
}

func TestTickBudgetEnforced(t *testing.T) {
	cfg := fishingConfig()
	cfg.MaxTicks = 2
	cfg.ReelStep = 5
	solver := newFishingSolver(t, cfg, 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); !errors.Is(err, impl.ErrTickBudget) {
		t.Fatalf("over budget error = %v, want ErrTickBudget", err)
	}
	if got := solver.TicksUsed(); got != 2 {
		t.Fatalf("ticks used = %d, want 2", got)
	}
}

func TestStaminaDropsWhileReeling(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
		t.Fatalf("reel tick: %v", err)
	}
	afterReel := solver.Stamina()
	if afterReel >= 100 {
		t.Fatalf("stamina after reel = %v, want below 100", afterReel)
	}
	if afterReel < 0 {
		t.Fatalf("stamina after reel = %v, want non-negative", afterReel)
	}
	if _, err := solver.Tick(impl.TickInput{Slack: true}); err != nil {
		t.Fatalf("slack tick: %v", err)
	}
	if got := solver.Stamina(); !nearlyEqual(got, afterReel) {
		t.Fatalf("stamina after slack = %v, want unchanged %v", got, afterReel)
	}
}

func TestLandingInReelWindow(t *testing.T) {
	cfg := fishingConfig()
	cfg.ReelStep = 5
	cfg.StaminaStart = 10
	cfg.StaminaDrain = 5
	solver := newFishingSolver(t, cfg, 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	landed := false
	for i := 0; i < 10; i++ {
		result, err := solver.Tick(impl.TickInput{Reel: true})
		if errors.Is(err, impl.ErrRoundOver) {
			break
		}
		if err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
		if result.Landed {
			landed = true
			break
		}
	}
	if !landed {
		t.Fatalf("fish not landed, stamina %v tension %v", solver.Stamina(), solver.Tension())
	}
	if got := solver.State(); got != impl.StateLanded {
		t.Fatalf("state = %q, want %q", got, impl.StateLanded)
	}
}

func TestLandingConsumesDurability(t *testing.T) {
	cfg := fishingConfig()
	cfg.ReelStep = 5
	cfg.StaminaStart = 10
	cfg.StaminaDrain = 5
	solver := newFishingSolver(t, cfg, 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for i := 0; i < 10; i++ {
		result, err := solver.Tick(impl.TickInput{Reel: true})
		if err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
		if result.Landed {
			break
		}
	}
	if got := solver.State(); got != impl.StateLanded {
		t.Fatalf("state = %q, want %q", got, impl.StateLanded)
	}
	if got := solver.Durability(); got != 2 {
		t.Fatalf("durability after landing = %d, want 2", got)
	}
}

func TestStartRejectedWhenDurabilitySpent(t *testing.T) {
	cfg := fishingConfig()
	cfg.ReelStep = 5
	cfg.StaminaStart = 10
	cfg.StaminaDrain = 5
	solver := newFishingSolver(t, cfg, 1)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for i := 0; i < 10; i++ {
		result, err := solver.Tick(impl.TickInput{Reel: true})
		if err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
		if result.Landed {
			break
		}
	}
	if got := solver.Durability(); got != 0 {
		t.Fatalf("durability = %d, want 0", got)
	}
	if err := solver.Start(12); !errors.Is(err, impl.ErrRodBroken) {
		t.Fatalf("start with spent rod error = %v, want ErrRodBroken", err)
	}
}

func TestAbortEndsRound(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(11); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
		t.Fatalf("reel tick: %v", err)
	}
	if err := solver.Abort(); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if got := solver.State(); got != impl.StateAborted {
		t.Fatalf("state = %q, want %q", got, impl.StateAborted)
	}
	if got := solver.TicksUsed(); got != 1 {
		t.Fatalf("ticks used after abort = %d, want 1", got)
	}
	if _, err := solver.Tick(impl.TickInput{Slack: true}); !errors.Is(err, impl.ErrRoundOver) {
		t.Fatalf("tick after abort error = %v, want ErrRoundOver", err)
	}
}

func TestSnapshotRestoreKeepsProgress(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Start(5); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
			t.Fatalf("reel tick %d: %v", i, err)
		}
	}
	savedTension := solver.Tension()
	savedStamina := solver.Stamina()
	data, err := solver.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if _, err := solver.Tick(impl.TickInput{Reel: true}); err != nil {
		t.Fatalf("third reel tick: %v", err)
	}
	if err := solver.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := solver.TicksUsed(); got != 2 {
		t.Fatalf("ticks used after restore = %d, want 2", got)
	}
	if got := solver.Tension(); !nearlyEqual(got, savedTension) {
		t.Fatalf("tension after restore = %v, want %v", got, savedTension)
	}
	if got := solver.Stamina(); !nearlyEqual(got, savedStamina) {
		t.Fatalf("stamina after restore = %v, want %v", got, savedStamina)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	solver := newFishingSolver(t, fishingConfig(), 3)
	if err := solver.Restore([]byte("not-a-round")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if got := solver.State(); got != impl.StateIdle {
		t.Fatalf("state after failed restore = %q, want %q", got, impl.StateIdle)
	}
}
