package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	SpecialStripedRow = "striped_row"
	SpecialStripedCol = "striped_col"
	SpecialBurst      = "burst"
)

var (
	ErrInvalidBoard = errors.New("invalid board")
	ErrOutOfBounds  = errors.New("cell out of bounds")
	ErrNotAdjacent  = errors.New("cells are not orthogonally adjacent")
	ErrNoMatch      = errors.New("swap produces no match")
	ErrMoveBudget   = errors.New("move budget exhausted")
	ErrNoUndo       = errors.New("no swap to undo")
	ErrBadSnapshot  = errors.New("invalid board snapshot")
)

type Coord struct {
	Row int
	Col int
}

type BoardConfig struct {
	Width      int
	Height     int
	Colors     int
	MoveBudget int
	MaxCascade int
	Seed       uint64
}

type MatchGroup struct {
	Cells      []Coord
	Horizontal bool
	Vertical   bool
}

type SpecialTile struct {
	At   Coord
	Kind string
}

type StepResult struct {
	Cleared  int
	Score    int
	Cascades int
	Specials []SpecialTile
}

type Match3CascadeResolver struct {
	cfg BoardConfig
}

func NewMatch3CascadeResolver(cfg BoardConfig, tiles []int) (*Match3CascadeResolver, error) {
	return &Match3CascadeResolver{cfg: cfg}, nil
}

func (m *Match3CascadeResolver) Board() [][]int { return nil }

func (m *Match3CascadeResolver) Cell(c Coord) (int, error) { return 0, errNotImplemented }

func (m *Match3CascadeResolver) TrySwap(a, b Coord) (StepResult, error) {
	return StepResult{}, errNotImplemented
}

func (m *Match3CascadeResolver) FindMatches() []MatchGroup { return nil }

func (m *Match3CascadeResolver) ClearMatches() (int, error) { return 0, errNotImplemented }

func (m *Match3CascadeResolver) Gravity() int { return 0 }

func (m *Match3CascadeResolver) Refill() (int, error) { return 0, errNotImplemented }

func (m *Match3CascadeResolver) Resolve() (StepResult, error) { return StepResult{}, errNotImplemented }

func (m *Match3CascadeResolver) SetRefillQueue(vals []int) error { return errNotImplemented }

func (m *Match3CascadeResolver) QueueRemaining() int { return 0 }

func (m *Match3CascadeResolver) Undo() error { return errNotImplemented }

func (m *Match3CascadeResolver) MovesLeft() int { return 0 }

func (m *Match3CascadeResolver) Score() int { return 0 }

func (m *Match3CascadeResolver) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (m *Match3CascadeResolver) Restore(data []byte) error { return errNotImplemented }
