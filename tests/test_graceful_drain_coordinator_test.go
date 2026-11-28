package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server2-05"
)

var drainNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

const (
	drainGrace = 30 * time.Second
	drainForce = 10 * time.Second
)

func drainConfig() impl.DrainConfig {
	return impl.DrainConfig{
		GracePeriod:        drainGrace,
		ForcePeriod:        drainForce,
		MaxInflight:        8,
		MaxBackgroundTasks: 2,
	}
}

func TestRegisterRejectsBlankAndDuplicate(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("   ", drainNow); !errors.Is(err, impl.ErrBlankRequest) {
		t.Fatalf("blank request error = %v, want ErrBlankRequest", err)
	}
	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := coordinator.Register("req-1", drainNow); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("duplicate Register error = %v, want ErrDuplicateRequest", err)
	}
	if got := coordinator.InFlight(); got != 1 {
		t.Fatalf("InFlight = %d, want 1", got)
	}
}

func TestRegisterEnforcesInflightLimit(t *testing.T) {
	cfg := drainConfig()
	cfg.MaxInflight = 2
	coordinator := impl.NewGracefulDrainCoordinator(cfg)

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register req-1 failed: %v", err)
	}
	if err := coordinator.Register("req-2", drainNow); err != nil {
		t.Fatalf("Register req-2 failed: %v", err)
	}
	if err := coordinator.Register("req-3", drainNow); !errors.Is(err, impl.ErrInflightLimit) {
		t.Fatalf("third Register error = %v, want ErrInflightLimit", err)
	}
	if got := coordinator.InFlight(); got != 2 {
		t.Fatalf("InFlight = %d, want 2", got)
	}
}

func TestRegisterRejectedAfterDrain(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register req-1 failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	if err := coordinator.Register("req-2", drainNow); !errors.Is(err, impl.ErrDraining) {
		t.Fatalf("Register after drain error = %v, want ErrDraining", err)
	}
	if got := coordinator.InFlight(); got != 1 {
		t.Fatalf("InFlight after rejected Register = %d, want 1", got)
	}
}

func TestBeginDrainIsIdempotent(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("first BeginDrain failed: %v", err)
	}
	first := coordinator.State()
	if first.Phase != impl.DrainPhaseDraining {
		t.Fatalf("phase after BeginDrain = %q, want %q", first.Phase, impl.DrainPhaseDraining)
	}
	if err := coordinator.BeginDrain(drainNow.Add(5 * time.Second)); err != nil {
		t.Fatalf("second BeginDrain failed: %v", err)
	}
	second := coordinator.State()
	if !second.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("started at changed: %v -> %v", first.StartedAt, second.StartedAt)
	}
	if !second.DrainDeadline.Equal(first.DrainDeadline) || !second.ForceDeadline.Equal(first.ForceDeadline) {
		t.Fatalf("deadlines changed: %v/%v -> %v/%v", first.DrainDeadline, first.ForceDeadline, second.DrainDeadline, second.ForceDeadline)
	}
}

func TestCompleteRejectsUnknownRequest(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Complete("missing", drainNow); !errors.Is(err, impl.ErrUnknownRequest) {
		t.Fatalf("unknown request error = %v, want ErrUnknownRequest", err)
	}
	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := coordinator.Complete("req-1", drainNow); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if err := coordinator.Complete("req-1", drainNow); !errors.Is(err, impl.ErrUnknownRequest) {
		t.Fatalf("second Complete error = %v, want ErrUnknownRequest", err)
	}
}

func TestCompleteReleasesInflight(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register req-1 failed: %v", err)
	}
	if err := coordinator.Register("req-2", drainNow); err != nil {
		t.Fatalf("Register req-2 failed: %v", err)
	}
	if err := coordinator.Complete("req-1", drainNow); err != nil {
		t.Fatalf("Complete req-1 failed: %v", err)
	}
	if got := coordinator.InFlight(); got != 1 {
		t.Fatalf("InFlight = %d, want 1", got)
	}
	if got := coordinator.State().InFlight; got != 1 {
		t.Fatalf("state InFlight = %d, want 1", got)
	}
	if err := coordinator.Complete("req-2", drainNow); err != nil {
		t.Fatalf("Complete req-2 failed: %v", err)
	}
	if got := coordinator.InFlight(); got != 0 {
		t.Fatalf("InFlight after all completes = %d, want 0", got)
	}
}

func TestAdvanceBeforeDeadlineStaysDraining(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	state, err := coordinator.Advance(drainNow.Add(drainGrace - time.Millisecond))
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if state.Phase != impl.DrainPhaseDraining {
		t.Fatalf("phase = %q, want %q", state.Phase, impl.DrainPhaseDraining)
	}
	if state.InFlight != 1 || len(state.Unfinished) != 0 {
		t.Fatalf("state = %+v, want one in-flight request and no unfinished list", state)
	}
}

func TestAdvanceToForcedListsUnfinished(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register req-1 failed: %v", err)
	}
	if err := coordinator.Register("req-2", drainNow); err != nil {
		t.Fatalf("Register req-2 failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	state, err := coordinator.Advance(drainNow.Add(drainGrace + time.Millisecond))
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if state.Phase != impl.DrainPhaseForced {
		t.Fatalf("phase = %q, want %q", state.Phase, impl.DrainPhaseForced)
	}
	if len(state.Unfinished) != 2 {
		t.Fatalf("unfinished length = %d, want 2", len(state.Unfinished))
	}
	if state.Unfinished[0] != "req-1" || state.Unfinished[1] != "req-2" {
		t.Fatalf("unfinished = %v, want registration order [req-1 req-2]", state.Unfinished)
	}
	if got := coordinator.Unfinished(); len(got) != 2 || got[0] != "req-1" {
		t.Fatalf("Unfinished() = %v, want registration order", got)
	}
	if got := coordinator.InFlight(); got != 2 {
		t.Fatalf("InFlight = %d, want 2", got)
	}
}

func TestAdvanceToStoppedAfterForceDeadline(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	state, err := coordinator.Advance(drainNow.Add(drainGrace + drainForce + time.Millisecond))
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if state.Phase != impl.DrainPhaseStopped {
		t.Fatalf("phase = %q, want %q", state.Phase, impl.DrainPhaseStopped)
	}
	if len(state.Unfinished) != 1 || state.Unfinished[0] != "req-1" {
		t.Fatalf("unfinished = %v, want [req-1]", state.Unfinished)
	}
}

func TestBackgroundStartsUntilLimit(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.StartBackground("task-1"); err != nil {
		t.Fatalf("StartBackground task-1 failed: %v", err)
	}
	if err := coordinator.StartBackground("task-2"); err != nil {
		t.Fatalf("StartBackground task-2 failed: %v", err)
	}
	if err := coordinator.StartBackground("task-3"); !errors.Is(err, impl.ErrBackgroundLimit) {
		t.Fatalf("third StartBackground error = %v, want ErrBackgroundLimit", err)
	}
	if got := coordinator.PendingBackground(); got != 2 {
		t.Fatalf("PendingBackground = %d, want 2", got)
	}
}

func TestBackgroundBlockedAfterDrain(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.StartBackground("task-1"); err != nil {
		t.Fatalf("StartBackground task-1 failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	if err := coordinator.StartBackground("task-2"); !errors.Is(err, impl.ErrBackgroundBlocked) {
		t.Fatalf("StartBackground after drain error = %v, want ErrBackgroundBlocked", err)
	}
	if got := coordinator.PendingBackground(); got != 1 {
		t.Fatalf("PendingBackground = %d, want 1", got)
	}
	if err := coordinator.FinishBackground("task-1"); err != nil {
		t.Fatalf("FinishBackground task-1 failed: %v", err)
	}
	if got := coordinator.PendingBackground(); got != 0 {
		t.Fatalf("PendingBackground after finish = %d, want 0", got)
	}
}

func TestBackgroundFinishUnknownTask(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.FinishBackground("missing"); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("unknown task error = %v, want ErrUnknownTask", err)
	}
	if err := coordinator.StartBackground("task-1"); err != nil {
		t.Fatalf("StartBackground failed: %v", err)
	}
	if err := coordinator.FinishBackground("task-1"); err != nil {
		t.Fatalf("FinishBackground failed: %v", err)
	}
	if err := coordinator.FinishBackground("task-1"); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("second FinishBackground error = %v, want ErrUnknownTask", err)
	}
}

func TestInitialPhaseAccepting(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if got := coordinator.Phase(); got != impl.DrainPhaseAccepting {
		t.Fatalf("Phase = %q, want %q", got, impl.DrainPhaseAccepting)
	}
	state := coordinator.State()
	if state.Phase != impl.DrainPhaseAccepting {
		t.Fatalf("state phase = %q, want %q", state.Phase, impl.DrainPhaseAccepting)
	}
	if state.InFlight != 0 || state.Background != 0 || len(state.Unfinished) != 0 {
		t.Fatalf("initial state = %+v, want empty counters", state)
	}
}

func TestConcurrentRegisterCompleteNoLeak(t *testing.T) {
	cfg := drainConfig()
	cfg.MaxInflight = 64
	coordinator := impl.NewGracefulDrainCoordinator(cfg)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			requestID := "req-" + string(rune('a'+idx))
			if err := coordinator.Register(requestID, drainNow); err != nil {
				errs <- err
				return
			}
			if err := coordinator.Complete(requestID, drainNow); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent register/complete failed: %v", err)
	}
	if got := coordinator.InFlight(); got != 0 {
		t.Fatalf("InFlight after all requests completed = %d, want 0", got)
	}
	if got := coordinator.State().InFlight; got != 0 {
		t.Fatalf("state InFlight = %d, want 0", got)
	}
}

func TestSnapshotRestoreRebuildsDrainState(t *testing.T) {
	coordinator := impl.NewGracefulDrainCoordinator(drainConfig())

	if err := coordinator.Register("req-1", drainNow); err != nil {
		t.Fatalf("Register req-1 failed: %v", err)
	}
	if err := coordinator.Register("req-2", drainNow); err != nil {
		t.Fatalf("Register req-2 failed: %v", err)
	}
	if err := coordinator.BeginDrain(drainNow); err != nil {
		t.Fatalf("BeginDrain failed: %v", err)
	}
	forced, err := coordinator.Advance(drainNow.Add(drainGrace + time.Millisecond))
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	snapshot, err := coordinator.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewGracefulDrainCoordinator(drainConfig())
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := restored.State()
	if state.Phase != impl.DrainPhaseForced {
		t.Fatalf("restored phase = %q, want %q", state.Phase, impl.DrainPhaseForced)
	}
	if state.InFlight != 2 {
		t.Fatalf("restored InFlight = %d, want 2", state.InFlight)
	}
	if len(state.Unfinished) != 2 || state.Unfinished[0] != "req-1" || state.Unfinished[1] != "req-2" {
		t.Fatalf("restored unfinished = %v, want [req-1 req-2]", state.Unfinished)
	}
	if !state.StartedAt.Equal(forced.StartedAt) {
		t.Fatalf("restored started at = %v, want %v", state.StartedAt, forced.StartedAt)
	}
	if !state.ForceDeadline.Equal(forced.ForceDeadline) {
		t.Fatalf("restored force deadline = %v, want %v", state.ForceDeadline, forced.ForceDeadline)
	}
	if err := restored.Restore([]byte("{not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("broken snapshot error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Phase(); got != impl.DrainPhaseForced {
		t.Fatalf("phase after failed Restore = %q, want %q", got, impl.DrainPhaseForced)
	}
}
