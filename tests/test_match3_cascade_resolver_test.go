package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other2-01"
)

var match3TilesA = []int{
	1, 2, 3, 4, 2,
	2, 3, 4, 1, 4,
	4, 4, 3, 3, 1,
	1, 3, 2, 4, 3,
	2, 1, 4, 2, 1,
}

var match3TilesB = []int{
	2, 3, 4, 1, 2,
	3, 4, 1, 2, 1,
	4, 1, 2, 1, 3,
	1, 2, 3, 4, 4,
	2, 4, 1, 2, 3,
}

func match3Config() impl.BoardConfig {
	return impl.BoardConfig{
		Width:      5,
		Height:     5,
		Colors:     4,
		MoveBudget: 5,
		MaxCascade: 4,
		Seed:       20261128,
	}
}

func newMatch3Board(t *testing.T, tiles []int) *impl.Match3CascadeResolver {
	t.Helper()
	resolver, err := impl.NewMatch3CascadeResolver(match3Config(), tiles)
	if err != nil {
		t.Fatalf("NewMatch3CascadeResolver: %v", err)
	}
	if resolver == nil {
		t.Fatal("NewMatch3CascadeResolver returned nil")
	}
	return resolver
}

func TestNewRejectsRaggedBoard(t *testing.T) {
	if _, err := impl.NewMatch3CascadeResolver(match3Config(), match3TilesA[:24]); !errors.Is(err, impl.ErrInvalidBoard) {
		t.Fatalf("ragged board error = %v, want ErrInvalidBoard", err)
	}
}

func TestNewRejectsTooFewColors(t *testing.T) {
	cfg := match3Config()
	cfg.Colors = 2
	if _, err := impl.NewMatch3CascadeResolver(cfg, match3TilesA); !errors.Is(err, impl.ErrInvalidBoard) {
		t.Fatalf("two-color board error = %v, want ErrInvalidBoard", err)
	}
}

func TestCellRejectsOutOfBounds(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.Cell(impl.Coord{Row: 5, Col: 0}); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("row 5 error = %v, want ErrOutOfBounds", err)
	}
	if _, err := resolver.Cell(impl.Coord{Row: 0, Col: -1}); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("col -1 error = %v, want ErrOutOfBounds", err)
	}
}

func TestTrySwapRejectsDiagonalNeighbor(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 0, Col: 0}, impl.Coord{Row: 1, Col: 1}); !errors.Is(err, impl.ErrNotAdjacent) {
		t.Fatalf("diagonal swap error = %v, want ErrNotAdjacent", err)
	}
	if _, err := resolver.TrySwap(impl.Coord{Row: 2, Col: 2}, impl.Coord{Row: 2, Col: 2}); !errors.Is(err, impl.ErrNotAdjacent) {
		t.Fatalf("self swap error = %v, want ErrNotAdjacent", err)
	}
}

func TestTrySwapWithoutMatchRestoresBoard(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 0, Col: 0}, impl.Coord{Row: 0, Col: 1}); !errors.Is(err, impl.ErrNoMatch) {
		t.Fatalf("no-match swap error = %v, want ErrNoMatch", err)
	}
	value, err := resolver.Cell(impl.Coord{Row: 0, Col: 0})
	if err != nil {
		t.Fatalf("Cell(0,0): %v", err)
	}
	if value != 1 {
		t.Fatalf("Cell(0,0) = %d, want original 1", value)
	}
	if got := resolver.MovesLeft(); got != 5 {
		t.Fatalf("moves left after rejected swap = %d, want 5", got)
	}
	if got := resolver.Score(); got != 0 {
		t.Fatalf("score after rejected swap = %d, want 0", got)
	}
}

func TestTrySwapAcceptedConsumesBudget(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap valid move: %v", err)
	}
	if got := resolver.MovesLeft(); got != 4 {
		t.Fatalf("moves left = %d, want 4", got)
	}
	value, err := resolver.Cell(impl.Coord{Row: 2, Col: 1})
	if err != nil {
		t.Fatalf("Cell(2,1): %v", err)
	}
	if value != 3 {
		t.Fatalf("Cell(2,1) = %d, want 3 after swap", value)
	}
}

func TestMoveBudgetExhaustedRejectsSwap(t *testing.T) {
	cfg := match3Config()
	cfg.MoveBudget = 1
	resolver, err := impl.NewMatch3CascadeResolver(cfg, match3TilesA)
	if err != nil {
		t.Fatalf("NewMatch3CascadeResolver: %v", err)
	}
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("first TrySwap: %v", err)
	}
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); !errors.Is(err, impl.ErrMoveBudget) {
		t.Fatalf("second TrySwap error = %v, want ErrMoveBudget", err)
	}
}

func TestFindMatchesDetectsHorizontalRun(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	groups := resolver.FindMatches()
	if len(groups) != 1 {
		t.Fatalf("match groups = %d, want 1", len(groups))
	}
	if !groups[0].Horizontal {
		t.Fatal("horizontal run not marked as horizontal")
	}
	if len(groups[0].Cells) != 3 {
		t.Fatalf("group cells = %d, want 3", len(groups[0].Cells))
	}
	if groups[0].Cells[0] != (impl.Coord{Row: 2, Col: 1}) {
		t.Fatalf("first cell = %+v, want {2 1}", groups[0].Cells[0])
	}
}

func TestFindMatchesDetectsVerticalRun(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesB)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 3}, impl.Coord{Row: 1, Col: 4}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	groups := resolver.FindMatches()
	if len(groups) != 1 {
		t.Fatalf("match groups = %d, want 1", len(groups))
	}
	if !groups[0].Vertical {
		t.Fatal("vertical run not marked as vertical")
	}
	if len(groups[0].Cells) != 3 {
		t.Fatalf("group cells = %d, want 3", len(groups[0].Cells))
	}
	if groups[0].Cells[0] != (impl.Coord{Row: 0, Col: 3}) {
		t.Fatalf("first cell = %+v, want {0 3}", groups[0].Cells[0])
	}
}

func TestClearMatchesLeavesHoles(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	cleared, err := resolver.ClearMatches()
	if err != nil {
		t.Fatalf("ClearMatches: %v", err)
	}
	if cleared != 3 {
		t.Fatalf("cleared = %d, want 3", cleared)
	}
	if got := len(resolver.FindMatches()); got != 0 {
		t.Fatalf("matches after clear = %d, want 0", got)
	}
	for col := 1; col <= 3; col++ {
		value, err := resolver.Cell(impl.Coord{Row: 2, Col: col})
		if err != nil {
			t.Fatalf("Cell(2,%d): %v", col, err)
		}
		if value != 0 {
			t.Fatalf("Cell(2,%d) = %d, want hole 0", col, value)
		}
	}
}

func TestGravityCollapsesHoles(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	if _, err := resolver.ClearMatches(); err != nil {
		t.Fatalf("ClearMatches: %v", err)
	}
	if got := resolver.Gravity(); got != 6 {
		t.Fatalf("gravity moved = %d, want 6", got)
	}
	top, err := resolver.Cell(impl.Coord{Row: 0, Col: 1})
	if err != nil {
		t.Fatalf("Cell(0,1): %v", err)
	}
	if top != 0 {
		t.Fatalf("Cell(0,1) = %d, want hole at top", top)
	}
	bottom, err := resolver.Cell(impl.Coord{Row: 4, Col: 1})
	if err != nil {
		t.Fatalf("Cell(4,1): %v", err)
	}
	if bottom != 1 {
		t.Fatalf("Cell(4,1) = %d, want 1", bottom)
	}
}

func TestRefillFillsEveryHole(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if err := resolver.SetRefillQueue([]int{1, 2, 3}); err != nil {
		t.Fatalf("SetRefillQueue: %v", err)
	}
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	if _, err := resolver.ClearMatches(); err != nil {
		t.Fatalf("ClearMatches: %v", err)
	}
	if got := resolver.Gravity(); got != 6 {
		t.Fatalf("gravity moved = %d, want 6", got)
	}
	filled, err := resolver.Refill()
	if err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if filled != 3 {
		t.Fatalf("filled = %d, want 3", filled)
	}
	want := map[int]int{1: 1, 2: 2, 3: 3}
	for col, expected := range want {
		value, err := resolver.Cell(impl.Coord{Row: 0, Col: col})
		if err != nil {
			t.Fatalf("Cell(0,%d): %v", col, err)
		}
		if value != expected {
			t.Fatalf("Cell(0,%d) = %d, want %d", col, value, expected)
		}
	}
}

func TestUndoRestoresPreSwapBoard(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	if _, err := resolver.ClearMatches(); err != nil {
		t.Fatalf("ClearMatches: %v", err)
	}
	_ = resolver.Gravity()
	if _, err := resolver.Refill(); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if err := resolver.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	value, err := resolver.Cell(impl.Coord{Row: 1, Col: 1})
	if err != nil {
		t.Fatalf("Cell(1,1): %v", err)
	}
	if value != 3 {
		t.Fatalf("Cell(1,1) = %d, want restored 3", value)
	}
	if got := resolver.MovesLeft(); got != 5 {
		t.Fatalf("moves left = %d, want restored 5", got)
	}
	if got := resolver.Score(); got != 0 {
		t.Fatalf("score = %d, want restored 0", got)
	}
}

func TestSnapshotRestoreKeepsBoardAndScore(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if _, err := resolver.TrySwap(impl.Coord{Row: 1, Col: 1}, impl.Coord{Row: 2, Col: 1}); err != nil {
		t.Fatalf("TrySwap: %v", err)
	}
	if _, err := resolver.ClearMatches(); err != nil {
		t.Fatalf("ClearMatches: %v", err)
	}
	data, err := resolver.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	_ = resolver.Gravity()
	if _, err := resolver.Refill(); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if err := resolver.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := resolver.MovesLeft(); got != 4 {
		t.Fatalf("moves left after restore = %d, want 4", got)
	}
	value, err := resolver.Cell(impl.Coord{Row: 2, Col: 1})
	if err != nil {
		t.Fatalf("Cell(2,1): %v", err)
	}
	if value != 0 {
		t.Fatalf("Cell(2,1) = %d, want snapshot hole 0", value)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	resolver := newMatch3Board(t, match3TilesA)
	if err := resolver.Restore([]byte("{not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if got := resolver.MovesLeft(); got != 5 {
		t.Fatalf("moves left after failed restore = %d, want 5", got)
	}
}
