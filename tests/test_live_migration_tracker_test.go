package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-sys-virt-02"
)

var migrationClock = time.Date(2026, 11, 20, 2, 0, 0, 0, time.UTC)

func migrationConfig() impl.Config {
	return impl.Config{
		MaxPages:      1024,
		MaxRounds:     4,
		RoundLatency:  10 * time.Millisecond,
		DowntimeLimit: 50 * time.Millisecond,
	}
}

func migrationTracker(t *testing.T, pages int, pageSize int) *impl.LiveMigrationTracker {
	t.Helper()
	m := impl.NewLiveMigrationTracker(migrationConfig())
	if err := m.SetMemory(pages, pageSize); err != nil {
		t.Fatalf("SetMemory(%d, %d) failed: %v", pages, pageSize, err)
	}
	return m
}

func TestSetMemoryRejectsInvalidGeometry(t *testing.T) {
	m := impl.NewLiveMigrationTracker(migrationConfig())

	if err := m.SetMemory(0, 4096); !errors.Is(err, impl.ErrBadMemory) {
		t.Fatalf("zero pages error = %v, want ErrBadMemory", err)
	}
	if err := m.SetMemory(16, 0); !errors.Is(err, impl.ErrBadMemory) {
		t.Fatalf("zero page size error = %v, want ErrBadMemory", err)
	}
	if err := m.SetMemory(4096, 4096); !errors.Is(err, impl.ErrPageLimit) {
		t.Fatalf("over page limit error = %v, want ErrPageLimit", err)
	}
}

func TestSetMemoryReportsAlignedBitmap(t *testing.T) {
	m := migrationTracker(t, 10, 4096)

	if got := m.BitmapBytes(); got != 2 {
		t.Fatalf("BitmapBytes = %d, want 2 for 10 pages", got)
	}
	state, err := m.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Pages != 10 || state.Phase != impl.PhaseIdle || state.DirtyPages != 0 {
		t.Fatalf("initial state = %+v, want 10 idle pages and no dirty page", state)
	}
}

func TestDirtyRejectsOutOfRange(t *testing.T) {
	m := migrationTracker(t, 8, 4096)

	if err := m.Dirty(-1, 1); !errors.Is(err, impl.ErrPageRange) {
		t.Fatalf("negative start error = %v, want ErrPageRange", err)
	}
	if err := m.Dirty(0, 0); !errors.Is(err, impl.ErrPageRange) {
		t.Fatalf("zero count error = %v, want ErrPageRange", err)
	}
	if err := m.Dirty(7, 2); !errors.Is(err, impl.ErrPageRange) {
		t.Fatalf("overrun error = %v, want ErrPageRange", err)
	}
	if err := m.Dirty(6, 2); err != nil {
		t.Fatalf("in range Dirty failed: %v", err)
	}
}

func TestRoundLimitIsEnforced(t *testing.T) {
	cfg := migrationConfig()
	cfg.MaxRounds = 2
	m := impl.NewLiveMigrationTracker(cfg)
	if err := m.SetMemory(8, 4096); err != nil {
		t.Fatalf("SetMemory failed: %v", err)
	}
	if err := m.Dirty(0, 8); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := m.BeginRound(4096 * 2); err != nil {
			t.Fatalf("BeginRound %d failed: %v", i+1, err)
		}
	}
	if _, err := m.BeginRound(4096 * 2); !errors.Is(err, impl.ErrRoundLimit) {
		t.Fatalf("third BeginRound error = %v, want ErrRoundLimit", err)
	}
}

func TestBeginRoundDerivesBudgetFromBandwidth(t *testing.T) {
	m := migrationTracker(t, 16, 4096)
	if err := m.Dirty(0, 4); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}

	r, err := m.BeginRound(4096 * 3)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}
	if r.Index != 1 {
		t.Fatalf("round index = %d, want 1", r.Index)
	}
	if r.Budget != 3 {
		t.Fatalf("round budget = %d, want 3 pages", r.Budget)
	}
	if r.Assigned != 3 {
		t.Fatalf("round assigned = %d, want 3", r.Assigned)
	}
	want := []int{0, 1, 2, 3}
	if len(r.Dirty) != len(want) {
		t.Fatalf("round dirty = %v, want %v", r.Dirty, want)
	}
	for i, page := range want {
		if r.Dirty[i] != page {
			t.Fatalf("round dirty = %v, want ascending %v", r.Dirty, want)
		}
	}
}

func TestBeginRoundRejectsInvalidBandwidth(t *testing.T) {
	m := migrationTracker(t, 8, 4096)

	if _, err := m.BeginRound(0); !errors.Is(err, impl.ErrBandwidth) {
		t.Fatalf("zero bandwidth error = %v, want ErrBandwidth", err)
	}
	if _, err := m.BeginRound(4095); !errors.Is(err, impl.ErrBandwidth) {
		t.Fatalf("sub page bandwidth error = %v, want ErrBandwidth", err)
	}
}

func TestCompleteRoundRejectsForeignPage(t *testing.T) {
	m := migrationTracker(t, 8, 4096)
	if err := m.Dirty(0, 2); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	r, err := m.BeginRound(4096 * 4)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}

	if _, err := m.CompleteRound(r, []int{0, 5}); !errors.Is(err, impl.ErrUnexpectedPage) {
		t.Fatalf("foreign page error = %v, want ErrUnexpectedPage", err)
	}
	progress, err := m.CompleteRound(r, []int{0})
	if err != nil {
		t.Fatalf("CompleteRound failed: %v", err)
	}
	if progress.Copied != 1 || progress.Round != r.Index {
		t.Fatalf("progress = %+v, want one copied page in round %d", progress, r.Index)
	}
}

func TestCompleteRoundRejectsStaleRound(t *testing.T) {
	m := migrationTracker(t, 8, 4096)
	if err := m.Dirty(0, 4); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	first, err := m.BeginRound(4096 * 2)
	if err != nil {
		t.Fatalf("first BeginRound failed: %v", err)
	}
	second, err := m.BeginRound(4096 * 2)
	if err != nil {
		t.Fatalf("second BeginRound failed: %v", err)
	}
	if second.Index != first.Index+1 {
		t.Fatalf("round index %d does not follow %d", second.Index, first.Index)
	}
	if _, err := m.CompleteRound(first, nil); !errors.Is(err, impl.ErrRoundMismatch) {
		t.Fatalf("stale round error = %v, want ErrRoundMismatch", err)
	}
}

func TestCompleteRoundCountsDuplicatesOnce(t *testing.T) {
	m := migrationTracker(t, 8, 4096)
	if err := m.Dirty(0, 3); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	r, err := m.BeginRound(4096 * 4)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}

	progress, err := m.CompleteRound(r, []int{0, 0, 1})
	if err != nil {
		t.Fatalf("CompleteRound failed: %v", err)
	}
	if progress.Copied != 2 {
		t.Fatalf("copied = %d, want 2 distinct pages", progress.Copied)
	}
	if progress.Total != 8 {
		t.Fatalf("total = %d, want 8", progress.Total)
	}
}

func TestConvergedFalseUnderBacklog(t *testing.T) {
	m := migrationTracker(t, 64, 4096)
	if err := m.Dirty(0, 64); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	if _, err := m.BeginRound(8192); err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}

	if m.Converged() {
		t.Fatal("Converged = true with a 64 page backlog on two pages per round")
	}
	if m.EstimateDowntime() <= 0 {
		t.Fatalf("EstimateDowntime = %v, want a positive estimate", m.EstimateDowntime())
	}
}

func TestConvergedWhenNothingDirty(t *testing.T) {
	m := migrationTracker(t, 8, 4096)

	if !m.Converged() {
		t.Fatal("Converged = false with no dirty page")
	}
	if got := m.EstimateDowntime(); got != 0 {
		t.Fatalf("EstimateDowntime = %v, want 0 with no dirty page", got)
	}
}

func TestSwitchOverRequiresConvergence(t *testing.T) {
	m := migrationTracker(t, 64, 4096)
	if err := m.Dirty(0, 64); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	if _, err := m.BeginRound(8192); err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}

	if err := m.SwitchOver(migrationClock); !errors.Is(err, impl.ErrNotConverged) {
		t.Fatalf("premature SwitchOver error = %v, want ErrNotConverged", err)
	}
	state, err := m.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Phase != impl.PhaseRunning {
		t.Fatalf("phase = %q, want running after refused switch", state.Phase)
	}
}

func TestSwitchOverSealsSourceAndIsIdempotent(t *testing.T) {
	m := migrationTracker(t, 8, 4096)
	if err := m.Dirty(0, 8); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	r, err := m.BeginRound(4096 * 8)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}
	if _, err := m.CompleteRound(r, []int{0, 1, 2, 3, 4, 5, 6, 7}); err != nil {
		t.Fatalf("CompleteRound failed: %v", err)
	}
	if !m.Converged() {
		t.Fatal("Converged = false after the whole memory was copied")
	}

	if err := m.SwitchOver(migrationClock); err != nil {
		t.Fatalf("SwitchOver failed: %v", err)
	}
	state, err := m.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Phase != impl.PhaseSwitched || !state.SwitchedAt.Equal(migrationClock) {
		t.Fatalf("state = %+v, want switched at %v", state, migrationClock)
	}
	if err := m.SwitchOver(migrationClock.Add(time.Minute)); err != nil {
		t.Fatalf("repeated SwitchOver failed: %v", err)
	}
	again, err := m.State()
	if err != nil {
		t.Fatalf("State after repeated switch failed: %v", err)
	}
	if again.Phase != impl.PhaseSwitched {
		t.Fatalf("phase = %q, want switched after repeated switch", again.Phase)
	}
	if err := m.Dirty(0, 1); !errors.Is(err, impl.ErrSourceSealed) {
		t.Fatalf("Dirty after switch error = %v, want ErrSourceSealed", err)
	}
}

func TestAbortBlocksFurtherRounds(t *testing.T) {
	m := migrationTracker(t, 8, 4096)
	if err := m.Dirty(0, 4); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	r, err := m.BeginRound(4096 * 2)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}

	if err := m.Abort("source host panic"); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	if _, err := m.BeginRound(4096 * 2); !errors.Is(err, impl.ErrAborted) {
		t.Fatalf("BeginRound after abort error = %v, want ErrAborted", err)
	}
	if _, err := m.CompleteRound(r, []int{0}); !errors.Is(err, impl.ErrAborted) {
		t.Fatalf("CompleteRound after abort error = %v, want ErrAborted", err)
	}
	if err := m.SwitchOver(migrationClock); !errors.Is(err, impl.ErrAborted) {
		t.Fatalf("SwitchOver after abort error = %v, want ErrAborted", err)
	}
	state, err := m.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Phase != impl.PhaseAborted || state.AbortReason != "source host panic" {
		t.Fatalf("state = %+v, want aborted with the recorded reason", state)
	}
}

func TestSnapshotRestoreKeepsBitmapAndRound(t *testing.T) {
	m := migrationTracker(t, 16, 4096)
	if err := m.Dirty(0, 6); err != nil {
		t.Fatalf("Dirty failed: %v", err)
	}
	r, err := m.BeginRound(4096 * 4)
	if err != nil {
		t.Fatalf("BeginRound failed: %v", err)
	}
	if _, err := m.CompleteRound(r, []int{0, 1}); err != nil {
		t.Fatalf("CompleteRound failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewLiveMigrationTracker(migrationConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	state, err := restored.State()
	if err != nil {
		t.Fatalf("restored State failed: %v", err)
	}
	if state.Pages != 16 || state.RoundIndex != 1 || state.Phase != impl.PhaseRunning {
		t.Fatalf("restored state = %+v, want 16 pages in round 1 running", state)
	}
	if state.DirtyPages <= 0 {
		t.Fatalf("restored dirty pages = %d, want some pages still pending", state.DirtyPages)
	}

	if err := restored.Restore([]byte(`{"pages":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	kept, err := restored.State()
	if err != nil || kept.Pages != 16 {
		t.Fatalf("corrupt Restore damaged state: %+v err=%v", kept, err)
	}
}
