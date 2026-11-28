package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-dev-01"
)

func perceptionConfig() impl.PerceptionConfig {
	return impl.PerceptionConfig{
		ViewRange:             10,
		PairsPerTick:          8,
		MaxObservers:          4,
		MaxTargetsPerObserver: 4,
		MaxAlerts:             8,
		SuspiciousThreshold:   0.4,
		AlertThreshold:        0.6,
		DowngradeMargin:       0.15,
		DecayRate:             0.5,
	}
}

func newPerceptionTracker(t *testing.T) *impl.StealthPerceptionTracker {
	t.Helper()
	return impl.NewStealthPerceptionTracker(perceptionConfig())
}

func mustAddObserver(t *testing.T, tr *impl.StealthPerceptionTracker, id string, pos impl.Vec3, facing, fov float64) {
	t.Helper()
	if err := tr.AddObserver(id, pos, facing, fov); err != nil {
		t.Fatalf("AddObserver(%q) error = %v, want nil", id, err)
	}
}

func mustAddTarget(t *testing.T, tr *impl.StealthPerceptionTracker, id string, pos impl.Vec3, stealth float64) {
	t.Helper()
	if err := tr.AddTarget(id, pos, stealth); err != nil {
		t.Fatalf("AddTarget(%q) error = %v, want nil", id, err)
	}
}

func mustTickPerception(t *testing.T, tr *impl.StealthPerceptionTracker, dt float64) []impl.Alert {
	t.Helper()
	alerts, err := tr.Tick(dt)
	if err != nil {
		t.Fatalf("Tick(%v) error = %v, want nil", dt, err)
	}
	return alerts
}

func TestAddObserverValidatesInput(t *testing.T) {
	tr := newPerceptionTracker(t)

	if err := tr.AddObserver("", impl.Vec3{}, 0, 90); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank observer error = %v, want ErrBlankIdentifier", err)
	}
	if err := tr.AddObserver("o1", impl.Vec3{}, 0, 0); !errors.Is(err, impl.ErrInvalidFOV) {
		t.Fatalf("zero fov error = %v, want ErrInvalidFOV", err)
	}
	if err := tr.AddObserver("o1", impl.Vec3{}, 0, 181); !errors.Is(err, impl.ErrInvalidFOV) {
		t.Fatalf("wide fov error = %v, want ErrInvalidFOV", err)
	}
	if err := tr.AddObserver("o1", impl.Vec3{}, 0, 90); err != nil {
		t.Fatalf("valid observer error = %v, want nil", err)
	}
}

func TestAddObserverEnforcesLimit(t *testing.T) {
	cfg := perceptionConfig()
	cfg.MaxObservers = 2
	tr := impl.NewStealthPerceptionTracker(cfg)

	mustAddObserver(t, tr, "o1", impl.Vec3{}, 0, 90)
	mustAddObserver(t, tr, "o2", impl.Vec3{X: 1}, 0, 90)

	if err := tr.AddObserver("o3", impl.Vec3{X: 2}, 0, 90); !errors.Is(err, impl.ErrObserverLimit) {
		t.Fatalf("third observer error = %v, want ErrObserverLimit", err)
	}
}

func TestAddTargetValidatesInput(t *testing.T) {
	tr := newPerceptionTracker(t)

	if err := tr.AddTarget("", impl.Vec3{}, 0); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank target error = %v, want ErrBlankIdentifier", err)
	}
	if err := tr.AddTarget("t1", impl.Vec3{}, -0.1); !errors.Is(err, impl.ErrInvalidStealth) {
		t.Fatalf("negative stealth error = %v, want ErrInvalidStealth", err)
	}
	if err := tr.AddTarget("t1", impl.Vec3{}, 1.5); !errors.Is(err, impl.ErrInvalidStealth) {
		t.Fatalf("high stealth error = %v, want ErrInvalidStealth", err)
	}
	if err := tr.AddTarget("t1", impl.Vec3{}, 0.2); err != nil {
		t.Fatalf("valid target error = %v, want nil", err)
	}
}

func TestAddTargetEnforcesPerObserverCap(t *testing.T) {
	cfg := perceptionConfig()
	cfg.MaxTargetsPerObserver = 2
	tr := impl.NewStealthPerceptionTracker(cfg)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)

	mustAddTarget(t, tr, "t1", impl.Vec3{X: 1}, 0)
	mustAddTarget(t, tr, "t2", impl.Vec3{X: 2}, 0)

	if err := tr.AddTarget("t3", impl.Vec3{X: 3}, 0); !errors.Is(err, impl.ErrTargetLimit) {
		t.Fatalf("third target error = %v, want ErrTargetLimit", err)
	}
}

func TestMoveUnknownEntityRejected(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 2}, 0)

	if err := tr.Move("ghost", impl.Vec3{X: 1}); !errors.Is(err, impl.ErrUnknownEntity) {
		t.Fatalf("unknown move error = %v, want ErrUnknownEntity", err)
	}
	if err := tr.Move("obs", impl.Vec3{X: 1}); err != nil {
		t.Fatalf("observer move error = %v, want nil", err)
	}
	if err := tr.Move("tgt", impl.Vec3{X: 3}); err != nil {
		t.Fatalf("target move error = %v, want nil", err)
	}
}

func TestVisibilityGrowsForNearerTarget(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "near", impl.Vec3{X: 2}, 0)
	mustAddTarget(t, tr, "far", impl.Vec3{X: 8}, 0)

	mustTickPerception(t, tr, 1)

	near := tr.Visibility("obs", "near")
	far := tr.Visibility("obs", "far")
	if far <= 0 {
		t.Fatalf("far target visibility = %v, want positive", far)
	}
	if near <= far {
		t.Fatalf("near visibility = %v, far visibility = %v, want near > far", near, far)
	}
}

func TestVisibilityDecaysOutsideView(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 2}, 0)

	mustTickPerception(t, tr, 1)
	before := tr.Visibility("obs", "tgt")
	if before <= 0.5 {
		t.Fatalf("initial visibility = %v, want above 0.5", before)
	}

	if err := tr.Move("tgt", impl.Vec3{X: -5}); err != nil {
		t.Fatalf("Move target behind observer: %v", err)
	}
	mustTickPerception(t, tr, 1)

	after := tr.Visibility("obs", "tgt")
	if after >= before {
		t.Fatalf("visibility after leaving view = %v, want below %v", after, before)
	}
	if after <= 0.05 {
		t.Fatalf("visibility dropped to %v, want a gradual decay above 0.05", after)
	}
}

func TestEmitNoiseRaisesVisibilityFloor(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: -5}, 0)

	mustTickPerception(t, tr, 1)
	if got := tr.Visibility("obs", "tgt"); got != 0 {
		t.Fatalf("visibility without noise = %v, want 0", got)
	}
	if err := tr.EmitNoise("tgt", 0.8); err != nil {
		t.Fatalf("EmitNoise error = %v, want nil", err)
	}
	mustTickPerception(t, tr, 1)

	got := tr.Visibility("obs", "tgt")
	if got <= 0.5 {
		t.Fatalf("visibility with noise = %v, want above 0.5", got)
	}
	if got > 1 {
		t.Fatalf("visibility with noise = %v, want at most 1", got)
	}
}

func TestTickEmitsAlertOncePerCrossing(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 1}, 0)

	first := mustTickPerception(t, tr, 1)
	if len(first) != 1 {
		t.Fatalf("first tick alerts = %d, want 1", len(first))
	}
	if first[0].ObserverID != "obs" || first[0].TargetID != "tgt" {
		t.Fatalf("alert pair = %s/%s, want obs/tgt", first[0].ObserverID, first[0].TargetID)
	}
	if first[0].Tier != impl.TierAlerted {
		t.Fatalf("alert tier = %v, want TierAlerted", first[0].Tier)
	}
	if first[0].Visibility <= 0.6 {
		t.Fatalf("alert visibility = %v, want above 0.6", first[0].Visibility)
	}

	second := mustTickPerception(t, tr, 0.5)
	if len(second) != 0 {
		t.Fatalf("second tick alerts = %d, want 0 while tier is unchanged", len(second))
	}
	if got := len(tr.Alerts()); got != 1 {
		t.Fatalf("stored alerts = %d, want 1", got)
	}
}

func TestTickRespectsPairBudget(t *testing.T) {
	cfg := perceptionConfig()
	cfg.PairsPerTick = 1
	tr := impl.NewStealthPerceptionTracker(cfg)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "aa", impl.Vec3{X: 1}, 0)
	mustAddTarget(t, tr, "bb", impl.Vec3{X: 2}, 0)
	mustAddTarget(t, tr, "cc", impl.Vec3{X: 3}, 0)

	mustTickPerception(t, tr, 1)
	if tr.Visibility("obs", "aa") <= 0 {
		t.Fatalf("first pair visibility = 0, want positive after first tick")
	}
	if tr.Visibility("obs", "bb") != 0 || tr.Visibility("obs", "cc") != 0 {
		t.Fatalf("unprocessed pairs aa/bb/cc = %v/%v/%v, want 0",
			tr.Visibility("obs", "aa"), tr.Visibility("obs", "bb"), tr.Visibility("obs", "cc"))
	}

	mustTickPerception(t, tr, 1)
	if tr.Visibility("obs", "bb") <= 0 {
		t.Fatalf("second pair visibility = 0, want positive after second tick")
	}
	if tr.Visibility("obs", "cc") != 0 {
		t.Fatalf("third pair visibility = %v, want 0 until third tick", tr.Visibility("obs", "cc"))
	}
}

func TestTickRejectsNonPositiveDelta(t *testing.T) {
	tr := newPerceptionTracker(t)

	if _, err := tr.Tick(0); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("zero delta error = %v, want ErrBadDelta", err)
	}
	if _, err := tr.Tick(-0.25); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("negative delta error = %v, want ErrBadDelta", err)
	}
}

func TestTierReportsAlertedObserver(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 1}, 0)

	mustTickPerception(t, tr, 1)

	if got := tr.Tier("obs"); got != impl.TierAlerted {
		t.Fatalf("Tier(obs) = %v, want TierAlerted", got)
	}
	if got := tr.Tier("ghost"); got != impl.TierCalm {
		t.Fatalf("Tier(ghost) = %v, want TierCalm", got)
	}
}

func TestSnapshotRestoreKeepsVisibility(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 1}, 0)
	mustTickPerception(t, tr, 1)

	before := tr.Visibility("obs", "tgt")
	data, err := tr.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}

	restored := impl.NewStealthPerceptionTracker(perceptionConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}

	after := restored.Visibility("obs", "tgt")
	if math.Abs(after-before) > 1e-9 {
		t.Fatalf("restored visibility = %v, want %v", after, before)
	}
	if got := restored.Tier("obs"); got != impl.TierAlerted {
		t.Fatalf("restored tier = %v, want TierAlerted", got)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	tr := newPerceptionTracker(t)

	if err := tr.Restore([]byte("not a perception snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}

func TestConcurrentReadersSeeAccumulatedVisibility(t *testing.T) {
	tr := newPerceptionTracker(t)
	mustAddObserver(t, tr, "obs", impl.Vec3{}, 0, 90)
	mustAddTarget(t, tr, "tgt", impl.Vec3{X: 1}, 0)
	mustTickPerception(t, tr, 1)

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed bool
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if tr.Visibility("obs", "tgt") < 0.8 {
					mu.Lock()
					failed = true
					mu.Unlock()
					return
				}
				if tr.Tier("obs") != impl.TierAlerted {
					mu.Lock()
					failed = true
					mu.Unlock()
					return
				}
				if _, err := tr.Tick(0.05); err != nil {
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
		t.Fatal("concurrent readers observed a stale or regressed visibility")
	}
}
