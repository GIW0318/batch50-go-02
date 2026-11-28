package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev2-03"
)

var auditClock = time.Date(2026, 7, 8, 21, 30, 0, 0, time.UTC)

func auditConfig() impl.AuditConfig {
	return impl.AuditConfig{
		MaxSpeed:            10,
		MaxVerticalSpeed:    5,
		MaxSamplesPerPlayer: 32,
		MaxIsolated:         2,
		RollbackWindow:      2 * time.Second,
		SpeedPoints:         6,
		AirbornePoints:      4,
		BlockedPoints:       9,
		DecayInterval:       5 * time.Second,
		DecayPoints:         4,
		IsolateThreshold:    10,
	}
}

func walkSample(player string, seq int64, at time.Time, x float64) impl.Sample {
	return impl.Sample{
		Player:   player,
		Seq:      seq,
		At:       at,
		X:        x,
		Y:        0,
		Z:        0,
		Grounded: true,
		State:    impl.MoveWalk,
	}
}

func ingestAll(t *testing.T, auditor *impl.MovementIntegrityAuditor, samples []impl.Sample) {
	t.Helper()
	for _, sample := range samples {
		if err := auditor.Ingest(sample); err != nil {
			t.Fatalf("Ingest seq %d: %v", sample.Seq, err)
		}
	}
}

func overspeedRun(player string, at time.Time) []impl.Sample {
	return []impl.Sample{
		walkSample(player, 1, at, 0),
		walkSample(player, 2, at.Add(time.Second), 20),
	}
}

func isolateByScore(t *testing.T, auditor *impl.MovementIntegrityAuditor, player string, at time.Time) {
	t.Helper()
	ingestAll(t, auditor, []impl.Sample{
		walkSample(player, 1, at, 0),
		walkSample(player, 2, at.Add(time.Second), 20),
		walkSample(player, 3, at.Add(2*time.Second), 40),
	})
	if err := auditor.Isolate(player); err != nil {
		t.Fatalf("Isolate %s: %v", player, err)
	}
}

func TestIngestRejectsBlankPlayer(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())

	blank := walkSample("  ", 1, auditClock, 0)
	if err := auditor.Ingest(blank); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("blank player error = %v, want ErrInvalidSample", err)
	}
	zeroSeq := walkSample("player-1", 0, auditClock, 0)
	if err := auditor.Ingest(zeroSeq); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("zero seq error = %v, want ErrInvalidSample", err)
	}
}

func TestIngestRejectsZeroTimestamp(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())

	sample := walkSample("player-1", 1, time.Time{}, 0)
	if err := auditor.Ingest(sample); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("zero time error = %v, want ErrInvalidSample", err)
	}
}

func TestIngestOverspeedScores(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, overspeedRun("player-1", auditClock))

	if score := auditor.Score("player-1"); score != 6 {
		t.Fatalf("score = %d, want 6", score)
	}
	violations := auditor.Violations("player-1")
	if len(violations) != 1 {
		t.Fatalf("violations = %+v, want one entry", violations)
	}
	if violations[0].Code != impl.ViolationOverspeed || violations[0].Seq != 2 || violations[0].Points != 6 {
		t.Fatalf("violation = %+v, want overspeed at seq 2 worth 6", violations[0])
	}
}

func TestIngestAtLimitDoesNotScore(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 10),
	})

	if score := auditor.Score("player-1"); score != 0 {
		t.Fatalf("score at the limit = %d, want 0", score)
	}
	if violations := auditor.Violations("player-1"); len(violations) != 0 {
		t.Fatalf("violations at the limit = %+v, want none", violations)
	}
	if samples := auditor.Window("player-1", auditClock, auditClock.Add(2*time.Second)); len(samples) != 2 {
		t.Fatalf("window samples = %d, want 2", len(samples))
	}
}

func TestScoreAccumulatesViolations(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 20),
		walkSample("player-1", 3, auditClock.Add(2*time.Second), 40),
	})

	if score := auditor.Score("player-1"); score != 12 {
		t.Fatalf("score = %d, want 12", score)
	}
}

func TestDecayReducesScore(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 20),
		walkSample("player-1", 3, auditClock.Add(2*time.Second), 40),
	})

	removed := auditor.Decay(auditClock.Add(12 * time.Second))
	if removed != 8 {
		t.Fatalf("decayed points = %d, want 8", removed)
	}
	if score := auditor.Score("player-1"); score != 4 {
		t.Fatalf("score after decay = %d, want 4", score)
	}
	if again := auditor.Decay(auditClock.Add(13 * time.Second)); again != 0 {
		t.Fatalf("decayed points on second call = %d, want 0", again)
	}
	if score := auditor.Score("player-1"); score != 4 {
		t.Fatalf("score after second decay = %d, want 4", score)
	}
}

func TestIsolateBelowThreshold(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{walkSample("player-1", 1, auditClock, 0)})

	if err := auditor.Isolate("player-1"); !errors.Is(err, impl.ErrBelowThreshold) {
		t.Fatalf("isolate below threshold error = %v, want ErrBelowThreshold", err)
	}
	state, ok := auditor.State("player-1")
	if !ok || state.Isolated {
		t.Fatalf("state after rejected isolate = %+v ok=%v", state, ok)
	}
}

func TestIsolateFreezesScoring(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 20),
		walkSample("player-1", 3, auditClock.Add(2*time.Second), 40),
	})

	if err := auditor.Isolate("player-1"); err != nil {
		t.Fatalf("Isolate: %v", err)
	}
	if err := auditor.Ingest(walkSample("player-1", 4, auditClock.Add(3*time.Second), 60)); err != nil {
		t.Fatalf("Ingest while isolated: %v", err)
	}
	if score := auditor.Score("player-1"); score != 12 {
		t.Fatalf("score while isolated = %d, want 12 (frozen)", score)
	}
	if state, ok := auditor.State("player-1"); !ok || !state.Isolated {
		t.Fatalf("state = %+v ok=%v, want isolated", state, ok)
	}
}

func TestIsolateHonoursCapacity(t *testing.T) {
	cfg := auditConfig()
	cfg.MaxIsolated = 1
	auditor := impl.NewMovementIntegrityAuditor(cfg)
	isolateByScore(t, auditor, "player-1", auditClock)

	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-2", 1, auditClock, 0),
		walkSample("player-2", 2, auditClock.Add(time.Second), 20),
		walkSample("player-2", 3, auditClock.Add(2*time.Second), 40),
	})
	if err := auditor.Isolate("player-2"); !errors.Is(err, impl.ErrIsolateLimit) {
		t.Fatalf("second isolate error = %v, want ErrIsolateLimit", err)
	}
	if state, ok := auditor.State("player-2"); !ok || state.Isolated {
		t.Fatalf("second player state = %+v ok=%v, want not isolated", state, ok)
	}
}

func TestReleaseClearsIsolation(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	isolateByScore(t, auditor, "player-1", auditClock)

	if err := auditor.Release("player-1"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	state, ok := auditor.State("player-1")
	if !ok {
		t.Fatal("player missing after release")
	}
	if state.Isolated {
		t.Fatal("player still isolated after release")
	}
	if state.Score != 0 {
		t.Fatalf("score after release = %d, want 0", state.Score)
	}
	if err := auditor.Release("player-1"); !errors.Is(err, impl.ErrNotIsolated) {
		t.Fatalf("second release error = %v, want ErrNotIsolated", err)
	}
}

func TestWindowFiltersTimeRange(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 5),
		walkSample("player-1", 3, auditClock.Add(2*time.Second), 10),
	})

	samples := auditor.Window("player-1", auditClock, auditClock.Add(time.Second))
	if len(samples) != 2 {
		t.Fatalf("window sample count = %d, want 2", len(samples))
	}
	if samples[0].Seq != 1 || samples[1].Seq != 2 {
		t.Fatalf("window order = %d,%d, want 1,2", samples[0].Seq, samples[1].Seq)
	}
	if reversed := auditor.Window("player-1", auditClock.Add(time.Second), auditClock); len(reversed) != 0 {
		t.Fatalf("reversed window = %+v, want empty", reversed)
	}
}

func TestWindowHonoursSampleCapacity(t *testing.T) {
	cfg := auditConfig()
	cfg.MaxSamplesPerPlayer = 3
	auditor := impl.NewMovementIntegrityAuditor(cfg)
	for i := 1; i <= 4; i++ {
		sample := walkSample("player-1", int64(i), auditClock.Add(time.Duration(i)*time.Second), float64(i)*2)
		if err := auditor.Ingest(sample); err != nil {
			t.Fatalf("Ingest seq %d: %v", i, err)
		}
	}

	samples := auditor.Window("player-1", auditClock, auditClock.Add(10*time.Second))
	if len(samples) != 3 {
		t.Fatalf("window sample count = %d, want 3", len(samples))
	}
	if samples[0].Seq != 2 || samples[2].Seq != 4 {
		t.Fatalf("retained sequence range = %d..%d, want 2..4", samples[0].Seq, samples[2].Seq)
	}
	state, ok := auditor.State("player-1")
	if !ok || state.Samples != 3 || state.LastSeq != 4 {
		t.Fatalf("state = %+v ok=%v, want 3 samples and last seq 4", state, ok)
	}
}

func TestViolationsOrderedBySeq(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, []impl.Sample{
		walkSample("player-1", 1, auditClock, 0),
		walkSample("player-1", 2, auditClock.Add(time.Second), 20),
		walkSample("player-1", 3, auditClock.Add(2*time.Second), 40),
	})

	violations := auditor.Violations("player-1")
	if len(violations) != 2 {
		t.Fatalf("violation count = %d, want 2", len(violations))
	}
	if violations[0].Seq != 2 || violations[1].Seq != 3 {
		t.Fatalf("violation order = %d,%d, want 2,3", violations[0].Seq, violations[1].Seq)
	}
	if violations[0].Code != impl.ViolationOverspeed || violations[1].Code != impl.ViolationOverspeed {
		t.Fatalf("violation codes = %q,%q, want overspeed twice", violations[0].Code, violations[1].Code)
	}
}

func TestStateReportsPlayer(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	ingestAll(t, auditor, overspeedRun("player-1", auditClock))

	state, ok := auditor.State("player-1")
	if !ok {
		t.Fatal("State reported missing player")
	}
	if state.Player != "player-1" {
		t.Fatalf("state player = %q, want player-1", state.Player)
	}
	if state.Score != 6 || state.Samples != 2 || state.LastSeq != 2 {
		t.Fatalf("state = %+v, want score 6 with 2 samples and last seq 2", state)
	}
	if !state.LastAt.Equal(auditClock.Add(time.Second)) {
		t.Fatalf("state last time = %v, want %v", state.LastAt, auditClock.Add(time.Second))
	}
	if _, ok := auditor.State("player-missing"); ok {
		t.Fatal("State reported an unknown player")
	}
}

func TestSnapshotRestoreAndCorrupt(t *testing.T) {
	auditor := impl.NewMovementIntegrityAuditor(auditConfig())
	isolateByScore(t, auditor, "player-1", auditClock)

	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewMovementIntegrityAuditor(auditConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	if score := restored.Score("player-1"); score != 12 {
		t.Fatalf("restored score = %d, want 12", score)
	}
	state, ok := restored.State("player-1")
	if !ok || !state.Isolated || state.Samples != 3 {
		t.Fatalf("restored state = %+v ok=%v, want isolated with 3 samples", state, ok)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if score := restored.Score("player-1"); score != 12 {
		t.Fatalf("score after corrupt restore = %d, want 12", score)
	}
}
