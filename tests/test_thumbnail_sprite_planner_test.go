package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-av2-01"
)

func spriteConfig() impl.SpriteConfig {
	return impl.SpriteConfig{
		TileWidth:        160,
		TileHeight:       90,
		Columns:          4,
		MaxTilesPerPage:  12,
		MaxPixelsPerPage: 12 * 160 * 90,
		TargetIntervalMs: 1000,
	}
}

func mustPlanner(t *testing.T, cfg impl.SpriteConfig) *impl.ThumbnailSpritePlanner {
	t.Helper()
	p, err := impl.NewThumbnailSpritePlanner(cfg)
	if err != nil {
		t.Fatalf("NewThumbnailSpritePlanner error = %v, want nil", err)
	}
	if p == nil {
		t.Fatal("NewThumbnailSpritePlanner returned nil planner")
	}
	return p
}

func plannedTiles(t *testing.T, p *impl.ThumbnailSpritePlanner, durationMs int64) impl.SpritePlan {
	t.Helper()
	plan, err := p.Plan(durationMs)
	if err != nil {
		t.Fatalf("Plan(%d) error = %v, want nil", durationMs, err)
	}
	return plan
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	cases := []impl.SpriteConfig{
		{TileWidth: 0, TileHeight: 90, Columns: 4, MaxTilesPerPage: 8, MaxPixelsPerPage: 100000, TargetIntervalMs: 1000},
		{TileWidth: 160, TileHeight: 0, Columns: 4, MaxTilesPerPage: 8, MaxPixelsPerPage: 100000, TargetIntervalMs: 1000},
		{TileWidth: 160, TileHeight: 90, Columns: 0, MaxTilesPerPage: 8, MaxPixelsPerPage: 100000, TargetIntervalMs: 1000},
		{TileWidth: 160, TileHeight: 90, Columns: 4, MaxTilesPerPage: 0, MaxPixelsPerPage: 100000, TargetIntervalMs: 1000},
		{TileWidth: 160, TileHeight: 90, Columns: 4, MaxTilesPerPage: 8, MaxPixelsPerPage: 0, TargetIntervalMs: 1000},
		{TileWidth: 160, TileHeight: 90, Columns: 4, MaxTilesPerPage: 8, MaxPixelsPerPage: 100000, TargetIntervalMs: 0},
	}
	for i, cfg := range cases {
		if _, err := impl.NewThumbnailSpritePlanner(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
}

func TestAddIntervalRejectsInvertedRange(t *testing.T) {
	p := mustPlanner(t, spriteConfig())

	if err := p.AddInterval(5000, 5000); !errors.Is(err, impl.ErrInvalidInterval) {
		t.Fatalf("zero-length interval error = %v, want ErrInvalidInterval", err)
	}
	if err := p.AddInterval(9000, 1000); !errors.Is(err, impl.ErrInvalidInterval) {
		t.Fatalf("inverted interval error = %v, want ErrInvalidInterval", err)
	}
	if err := p.AddInterval(-100, 200); !errors.Is(err, impl.ErrInvalidInterval) {
		t.Fatalf("negative start error = %v, want ErrInvalidInterval", err)
	}
}

func TestPlanRejectsNonPositiveDuration(t *testing.T) {
	p := mustPlanner(t, spriteConfig())

	if _, err := p.Plan(0); !errors.Is(err, impl.ErrInvalidDuration) {
		t.Fatalf("Plan(0) error = %v, want ErrInvalidDuration", err)
	}
	if _, err := p.Plan(-5000); !errors.Is(err, impl.ErrInvalidDuration) {
		t.Fatalf("Plan(-5000) error = %v, want ErrInvalidDuration", err)
	}
}

func TestPlanSamplesAtTargetInterval(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	plan := plannedTiles(t, p, 10000)

	if plan.Pages != 1 {
		t.Fatalf("pages = %d, want 1", plan.Pages)
	}
	if len(plan.Tiles) != 5 {
		t.Fatalf("tiles = %d, want 5", len(plan.Tiles))
	}
	if plan.Tiles[0].SampleMs != 0 || plan.Tiles[4].SampleMs != 8000 {
		t.Fatalf("sample times = %d..%d, want 0..8000", plan.Tiles[0].SampleMs, plan.Tiles[4].SampleMs)
	}
	if plan.DurationMs != 10000 {
		t.Fatalf("duration = %d, want 10000", plan.DurationMs)
	}
	if got := p.PageCount(); got != 1 {
		t.Fatalf("PageCount() = %d, want 1", got)
	}
}

func TestPlanSkipsExcludedIntervals(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	if err := p.AddInterval(0, 2500); err != nil {
		t.Fatalf("AddInterval lead-in error = %v", err)
	}
	if err := p.AddInterval(8000, 10000); err != nil {
		t.Fatalf("AddInterval tail error = %v", err)
	}

	plan := plannedTiles(t, p, 10000)
	if len(plan.Tiles) != 5 {
		t.Fatalf("tiles = %d, want 5 after exclusions", len(plan.Tiles))
	}
	if plan.Tiles[0].SampleMs != 3000 || plan.Tiles[4].SampleMs != 7000 {
		t.Fatalf("sample times = %d..%d, want 3000..7000", plan.Tiles[0].SampleMs, plan.Tiles[4].SampleMs)
	}
}

func TestPlanIsIdempotent(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	first := plannedTiles(t, p, 9000)
	second := plannedTiles(t, p, 9000)

	if first.Pages != second.Pages || len(first.Tiles) != len(second.Tiles) {
		t.Fatalf("plan shape changed between runs: pages %d/%d tiles %d/%d",
			first.Pages, second.Pages, len(first.Tiles), len(second.Tiles))
	}
	for i := range first.Tiles {
		a, b := first.Tiles[i], second.Tiles[i]
		if a.SampleMs != b.SampleMs || a.Page != b.Page || a.Row != b.Row || a.Col != b.Col {
			t.Fatalf("tile %d differs between runs: %+v vs %+v", i, a, b)
		}
	}
}

func TestPlanSplitsPagesByTileCount(t *testing.T) {
	cfg := spriteConfig()
	cfg.TileWidth = 100
	cfg.TileHeight = 100
	cfg.Columns = 2
	cfg.MaxTilesPerPage = 4
	cfg.MaxPixelsPerPage = 1000000
	p := mustPlanner(t, cfg)

	plan := plannedTiles(t, p, 10000)
	if plan.Pages != 3 {
		t.Fatalf("pages = %d, want 3", plan.Pages)
	}
	first, err := p.Grid(0)
	if err != nil {
		t.Fatalf("Grid(0) error = %v", err)
	}
	if first.Columns != 2 || first.Tiles != 4 || first.Rows != 2 {
		t.Fatalf("page 0 grid = %+v, want columns 2 tiles 4 rows 2", first)
	}
	second, err := p.Grid(1)
	if err != nil {
		t.Fatalf("Grid(1) error = %v", err)
	}
	if second.Tiles != 4 || second.Rows != 2 {
		t.Fatalf("page 1 grid = %+v, want tiles 4 rows 2", second)
	}
}

func TestPlanSplitsPagesByPixelBudget(t *testing.T) {
	cfg := spriteConfig()
	cfg.TileWidth = 100
	cfg.TileHeight = 50
	cfg.Columns = 4
	cfg.MaxTilesPerPage = 10
	cfg.MaxPixelsPerPage = 10000
	p := mustPlanner(t, cfg)

	plan := plannedTiles(t, p, 6000)
	if plan.Pages != 3 {
		t.Fatalf("pages = %d, want 3 under pixel budget", plan.Pages)
	}
	report, err := p.Budget()
	if err != nil {
		t.Fatalf("Budget() error = %v", err)
	}
	if report.Tiles != 6 || report.Pages != 3 {
		t.Fatalf("budget tiles/pages = %d/%d, want 6/3", report.Tiles, report.Pages)
	}
	if report.Pixels != 6*100*50 {
		t.Fatalf("budget pixels = %d, want %d", report.Pixels, 6*100*50)
	}
}

func TestGridRejectsPageOutOfRange(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	plannedTiles(t, p, 4000)

	if _, err := p.Grid(-1); !errors.Is(err, impl.ErrPageOutOfRange) {
		t.Fatalf("Grid(-1) error = %v, want ErrPageOutOfRange", err)
	}
	if _, err := p.Grid(3); !errors.Is(err, impl.ErrPageOutOfRange) {
		t.Fatalf("Grid(3) error = %v, want ErrPageOutOfRange", err)
	}
}

func TestTileAtReturnsRowMajorTile(t *testing.T) {
	cfg := spriteConfig()
	cfg.Columns = 2
	cfg.MaxTilesPerPage = 4
	p := mustPlanner(t, cfg)
	plannedTiles(t, p, 4000)

	origin, ok := p.TileAt(0, 0)
	if !ok {
		t.Fatal("TileAt(0,0) not found")
	}
	if origin.Row != 0 || origin.Col != 0 || origin.SampleMs != 0 || origin.Page != 0 {
		t.Fatalf("originating tile = %+v, want row 0 col 0 sample 0 page 0", origin)
	}
	wrapped, ok := p.TileAt(0, 2)
	if !ok {
		t.Fatal("TileAt(0,2) not found")
	}
	if wrapped.Row != 1 || wrapped.Col != 0 || wrapped.SampleMs != 2000 {
		t.Fatalf("wrapped tile = %+v, want row 1 col 0 sample 2000", wrapped)
	}
	last, ok := p.TileAt(0, 3)
	if !ok {
		t.Fatal("TileAt(0,3) not found")
	}
	if last.Row != 1 || last.Col != 1 {
		t.Fatalf("last tile = %+v, want row 1 col 1", last)
	}
}

func TestTileAtRejectsOutOfRange(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	plannedTiles(t, p, 4000)

	if _, ok := p.TileAt(0, 99); ok {
		t.Fatal("TileAt(0,99) reported a tile beyond the page")
	}
	if _, ok := p.TileAt(5, 0); ok {
		t.Fatal("TileAt(5,0) reported a tile on a missing page")
	}
}

func TestAddKeyframeRejectsOutOfOrder(t *testing.T) {
	p := mustPlanner(t, spriteConfig())

	if err := p.AddKeyframe(5000, "kf-5"); err != nil {
		t.Fatalf("AddKeyframe(5000) error = %v", err)
	}
	if err := p.AddKeyframe(3000, "kf-3"); !errors.Is(err, impl.ErrKeyframeOrder) {
		t.Fatalf("backward keyframe error = %v, want ErrKeyframeOrder", err)
	}
	if err := p.AddKeyframe(5000, "kf-dup"); !errors.Is(err, impl.ErrKeyframeOrder) {
		t.Fatalf("duplicate keyframe time error = %v, want ErrKeyframeOrder", err)
	}
	if err := p.AddKeyframe(6000, "  "); !errors.Is(err, impl.ErrInvalidKeyframe) {
		t.Fatalf("blank keyframe id error = %v, want ErrInvalidKeyframe", err)
	}
}

func TestCommitFreezesPlan(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	plannedTiles(t, p, 5000)

	if err := p.Commit(); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	if !p.Committed() {
		t.Fatal("Committed() = false after Commit")
	}
	if _, err := p.Plan(5000); !errors.Is(err, impl.ErrPlanCommitted) {
		t.Fatalf("Plan after Commit error = %v, want ErrPlanCommitted", err)
	}
	if err := p.AddInterval(0, 100); !errors.Is(err, impl.ErrPlanCommitted) {
		t.Fatalf("AddInterval after Commit error = %v, want ErrPlanCommitted", err)
	}
	if err := p.AddKeyframe(9000, "kf-9"); !errors.Is(err, impl.ErrPlanCommitted) {
		t.Fatalf("AddKeyframe after Commit error = %v, want ErrPlanCommitted", err)
	}
}

func TestCommitRequiresPlanAndIsIdempotent(t *testing.T) {
	p := mustPlanner(t, spriteConfig())

	if err := p.Commit(); !errors.Is(err, impl.ErrNoPlan) {
		t.Fatalf("Commit before Plan error = %v, want ErrNoPlan", err)
	}
	plannedTiles(t, p, 3000)
	if err := p.Commit(); err != nil {
		t.Fatalf("first Commit after Plan error = %v", err)
	}
	if err := p.Commit(); err != nil {
		t.Fatalf("second Commit error = %v, want nil", err)
	}
}

func TestSnapshotRestoreKeepsPlan(t *testing.T) {
	p := mustPlanner(t, spriteConfig())
	plannedTiles(t, p, 4000)
	if err := p.Commit(); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot() returned an empty payload")
	}

	restored := mustPlanner(t, spriteConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore(valid) error = %v", err)
	}
	if got := restored.PageCount(); got != p.PageCount() {
		t.Fatalf("restored PageCount() = %d, want %d", got, p.PageCount())
	}
	tile, ok := restored.TileAt(0, 1)
	if !ok {
		t.Fatal("restored TileAt(0,1) not found")
	}
	if tile.SampleMs != 1000 {
		t.Fatalf("restored tile sample = %d, want 1000", tile.SampleMs)
	}
	if !restored.Committed() {
		t.Fatal("restored planner lost the committed flag")
	}

	if err := restored.Restore([]byte(`{"pages":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.PageCount(); got != p.PageCount() {
		t.Fatalf("corrupt Restore changed PageCount() to %d, want %d", got, p.PageCount())
	}
}
