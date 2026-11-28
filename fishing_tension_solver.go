package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	StateIdle      = "idle"
	StateReeling   = "reeling"
	StateStalemate = "stalemate"
	StateBroken    = "broken"
	StateLanded    = "landed"
	StateAborted   = "aborted"
)

var (
	ErrInvalidConfig    = errors.New("invalid fishing config")
	ErrNotStarted       = errors.New("round has not started")
	ErrRoundOver        = errors.New("round is already over")
	ErrTickBudget       = errors.New("tick budget exhausted")
	ErrRodBroken        = errors.New("rod durability exhausted")
	ErrConflictingInput = errors.New("reel and slack inputs conflict")
	ErrBadSnapshot      = errors.New("invalid round snapshot")
)

type FishingConfig struct {
	MaxTicks     int
	BreakTension float64
	MaxTension   float64
	ReelStep     float64
	SlackRelief  float64
	StruggleStep float64
	StaminaStart float64
	StaminaDrain float64
}

type TickInput struct {
	Reel  bool
	Slack bool
}

type TickResult struct {
	Tick    int
	Tension float64
	Stamina float64
	LineLen float64
	State   string
	Broke   bool
	Landed  bool
}

type FishingTensionSolver struct {
	cfg FishingConfig
}

func NewFishingTensionSolver(cfg FishingConfig, durability int) (*FishingTensionSolver, error) {
	return &FishingTensionSolver{cfg: cfg}, nil
}

func (s *FishingTensionSolver) Start(seed uint64) error { return errNotImplemented }

func (s *FishingTensionSolver) Tick(in TickInput) (TickResult, error) {
	return TickResult{}, errNotImplemented
}

func (s *FishingTensionSolver) Tension() float64 { return 0 }

func (s *FishingTensionSolver) Stamina() float64 { return 0 }

func (s *FishingTensionSolver) LineLength() float64 { return 0 }

func (s *FishingTensionSolver) State() string { return "" }

func (s *FishingTensionSolver) Durability() int { return 0 }

func (s *FishingTensionSolver) TicksUsed() int { return 0 }

func (s *FishingTensionSolver) StruggleLevel() int { return 0 }

func (s *FishingTensionSolver) Abort() error { return errNotImplemented }

func (s *FishingTensionSolver) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (s *FishingTensionSolver) Restore(data []byte) error { return errNotImplemented }
