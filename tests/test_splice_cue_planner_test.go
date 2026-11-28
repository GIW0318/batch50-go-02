package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-av2-03"
)

func cueConfig() impl.CueConfig {
	return impl.CueConfig{
		SegmentMs:     6000,
		MinGapMs:      1000,
		MaxCueMs:      8000,
		DailyBudgetMs: 120000,
	}
}

func mustPlanner(t *testing.T, cfg impl.CueConfig) *impl.SpliceCuePlanner {
	t.Helper()
	p, err := impl.NewSpliceCuePlanner(cfg)
	if err != nil {
		t.Fatalf("NewSpliceCuePlanner error = %v, want nil", err)
	}
	if p == nil {
		t.Fatal("NewSpliceCuePlanner returned nil planner")
	}
	return p
}

func addCue(t *testing.T, p *impl.SpliceCuePlanner, id string, requested, duration int64, priority int) impl.Cue {
	t.Helper()
	cue, err := p.AddCue(id, requested, duration, priority)
	if err != nil {
		t.Fatalf("AddCue(%s, %d, %d, %d) error = %v", id, requested, duration, priority, err)
	}
	return cue
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	cases := []impl.CueConfig{
		{SegmentMs: 0, MinGapMs: 1000, MaxCueMs: 8000, DailyBudgetMs: 120000},
		{SegmentMs: 6000, MinGapMs: 0, MaxCueMs: 8000, DailyBudgetMs: 120000},
		{SegmentMs: 6000, MinGapMs: 1000, MaxCueMs: 0, DailyBudgetMs: 120000},
		{SegmentMs: 6000, MinGapMs: 1000, MaxCueMs: 8000, DailyBudgetMs: 0},
	}
	for i, cfg := range cases {
		if _, err := impl.NewSpliceCuePlanner(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
}

func TestAlignRoundsUpToSegment(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	cases := []struct {
		input int64
		want  int64
	}{
		{0, 0},
		{1, 6000},
		{5999, 6000},
		{6000, 6000},
		{6001, 12000},
		{18000, 18000},
	}
	for _, c := range cases {
		if got := p.Align(c.input); got != c.want {
			t.Fatalf("Align(%d) = %d, want %d", c.input, got, c.want)
		}
	}
}

func TestAddCueRejectsInvalidInput(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	if _, err := p.AddCue("  ", 0, 3000, 1); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("blank cue id error = %v, want ErrInvalidCue", err)
	}
	if _, err := p.AddCue("zero", 0, 0, 1); !errors.Is(err, impl.ErrInvalidDuration) {
		t.Fatalf("zero duration error = %v, want ErrInvalidDuration", err)
	}
	if _, err := p.AddCue("negative", -1, 3000, 1); !errors.Is(err, impl.ErrNegativeTime) {
		t.Fatalf("negative position error = %v, want ErrNegativeTime", err)
	}
}

func TestAddCueRejectsDuplicateID(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	addCue(t, p, "cue-a", 0, 3000, 5)

	if _, err := p.AddCue("cue-a", 6000, 3000, 5); !errors.Is(err, impl.ErrDuplicateCue) {
		t.Fatalf("duplicate cue error = %v, want ErrDuplicateCue", err)
	}
	if got := len(p.Cues()); got != 1 {
		t.Fatalf("cue count = %d, want 1 after rejected duplicate", got)
	}
}

func TestAddCueRejectsTooLongDuration(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	if _, err := p.AddCue("long", 0, 8001, 5); !errors.Is(err, impl.ErrCueTooLong) {
		t.Fatalf("oversized duration error = %v, want ErrCueTooLong", err)
	}
	if got := len(p.Cues()); got != 0 {
		t.Fatalf("cue count = %d, want 0 after rejected duration", got)
	}
}

func TestAddCueRejectsNegativePriority(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	if _, err := p.AddCue("neg", 0, 3000, -1); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("negative priority error = %v, want ErrInvalidPriority", err)
	}
}

func TestAddCueAlignsStartToSegment(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	cue := addCue(t, p, "align-me", 10001, 3000, 5)
	if cue.StartMs != 12000 {
		t.Fatalf("start = %d, want 12000", cue.StartMs)
	}
	if cue.EndMs != 15000 {
		t.Fatalf("end = %d, want 15000", cue.EndMs)
	}
	if cue.RequestedMs != 10001 {
		t.Fatalf("requested position = %d, want 10001", cue.RequestedMs)
	}
	if cue.State != impl.CuePending {
		t.Fatalf("state = %q, want %q", cue.State, impl.CuePending)
	}
	if cue.DurationMs != 3000 {
		t.Fatalf("duration = %d, want 3000", cue.DurationMs)
	}
}

func TestAddCueKeepsHigherPriorityAndDefersLower(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	high := addCue(t, p, "high", 0, 12000, 9)

	low, err := p.AddCue("low", 6000, 3000, 1)
	if err != nil {
		t.Fatalf("AddCue lower priority error = %v, want deferred success", err)
	}
	if low.StartMs < high.EndMs+cueConfig().MinGapMs {
		t.Fatalf("deferred start = %d, want at least %d", low.StartMs, high.EndMs+cueConfig().MinGapMs)
	}
	if low.Priority != 1 {
		t.Fatalf("deferred priority = %d, want 1", low.Priority)
	}
	cues := p.Cues()
	if len(cues) != 2 {
		t.Fatalf("cue count = %d, want 2", len(cues))
	}
	if cues[0].ID != "high" || cues[0].StartMs != 0 || cues[0].EndMs != 12000 {
		t.Fatalf("high priority cue mutated: %+v", cues[0])
	}
}

func TestDailyBudgetRejectsWholeBatch(t *testing.T) {
	cfg := cueConfig()
	cfg.DailyBudgetMs = 20000
	p := mustPlanner(t, cfg)

	addCue(t, p, "first", 0, 8000, 5)
	addCue(t, p, "second", 12000, 8000, 5)
	before := p.Cues()

	if _, err := p.AddCue("third", 24000, 8000, 5); !errors.Is(err, impl.ErrDailyBudgetExceeded) {
		t.Fatalf("over budget error = %v, want ErrDailyBudgetExceeded", err)
	}
	after := p.Cues()
	if len(after) != len(before) {
		t.Fatalf("cue count = %d, want %d after over budget rejection", len(after), len(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].StartMs != before[i].StartMs {
			t.Fatalf("cue %d changed after rejection: %+v vs %+v", i, before[i], after[i])
		}
	}
}

func TestCommitFreezesPlan(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	addCue(t, p, "locked", 0, 3000, 5)

	if err := p.Commit(); err != nil {
		t.Fatalf("Commit error = %v", err)
	}
	if cues := p.Cues(); len(cues) != 1 || cues[0].State != impl.CueCommitted {
		t.Fatalf("committed cues = %+v, want one committed cue", cues)
	}
	if _, err := p.AddCue("late", 12000, 3000, 5); !errors.Is(err, impl.ErrPlannerCommitted) {
		t.Fatalf("AddCue after Commit error = %v, want ErrPlannerCommitted", err)
	}
	if err := p.SetPriority("locked", 9); !errors.Is(err, impl.ErrPlannerCommitted) {
		t.Fatalf("SetPriority after Commit error = %v, want ErrPlannerCommitted", err)
	}
	if err := p.Commit(); err != nil {
		t.Fatalf("repeat Commit error = %v, want nil", err)
	}
}

func TestCancelBeforeStartReleasesBudget(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	addCue(t, p, "waiting", 6000, 3000, 5)

	used, err := p.Budget(0)
	if err != nil {
		t.Fatalf("Budget before cancel error = %v", err)
	}
	if used != 3000 {
		t.Fatalf("budget before cancel = %d, want 3000", used)
	}

	if err := p.Cancel("waiting", 100); err != nil {
		t.Fatalf("Cancel before start error = %v", err)
	}
	cues := p.Cues()
	if len(cues) != 1 || cues[0].State != impl.CueCanceled {
		t.Fatalf("cues after cancel = %+v, want one canceled cue", cues)
	}
	released, err := p.Budget(0)
	if err != nil {
		t.Fatalf("Budget after cancel error = %v", err)
	}
	if released != 0 {
		t.Fatalf("budget after cancel = %d, want 0", released)
	}
}

func TestCancelUnknownCue(t *testing.T) {
	p := mustPlanner(t, cueConfig())

	if err := p.Cancel("ghost", 0); !errors.Is(err, impl.ErrCueNotFound) {
		t.Fatalf("unknown Cancel error = %v, want ErrCueNotFound", err)
	}
}

func TestWindowReturnsSortedCues(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	addCue(t, p, "late", 25000, 3000, 5)
	addCue(t, p, "early", 100, 3000, 5)
	addCue(t, p, "middle", 13000, 3000, 5)

	window, err := p.Window(0, 40000)
	if err != nil {
		t.Fatalf("Window error = %v", err)
	}
	wantOrder := []string{"early", "middle", "late"}
	if len(window) != len(wantOrder) {
		t.Fatalf("window size = %d, want %d", len(window), len(wantOrder))
	}
	for i, want := range wantOrder {
		if window[i].ID != want {
			t.Fatalf("window[%d] = %s, want %s", i, window[i].ID, want)
		}
	}
}

func TestValidateAndWindowRejectBadInput(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	addCue(t, p, "ok", 0, 3000, 5)

	if err := p.Validate(); err != nil {
		t.Fatalf("Validate error = %v, want nil", err)
	}
	if _, err := p.Window(6000, 6000); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("empty window error = %v, want ErrInvalidWindow", err)
	}
	if _, err := p.Window(9000, 3000); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("inverted window error = %v, want ErrInvalidWindow", err)
	}
}

func TestSnapshotRestoreKeepsCues(t *testing.T) {
	p := mustPlanner(t, cueConfig())
	cue := addCue(t, p, "snap", 7000, 3000, 4)

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := mustPlanner(t, cueConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore(valid) error = %v", err)
	}
	cues := restored.Cues()
	if len(cues) != 1 {
		t.Fatalf("restored cue count = %d, want 1", len(cues))
	}
	if cues[0].ID != cue.ID || cues[0].StartMs != cue.StartMs || cues[0].Priority != 4 {
		t.Fatalf("restored cue = %+v, want start %d priority 4", cues[0], cue.StartMs)
	}

	if err := restored.Restore([]byte(`nope`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
	if got := len(restored.Cues()); got != 1 {
		t.Fatalf("corrupt Restore changed cue count to %d, want 1", got)
	}
}
