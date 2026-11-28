package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidConfig       = errors.New("invalid cue config")
	ErrInvalidCue          = errors.New("invalid cue")
	ErrNegativeTime        = errors.New("negative timeline position")
	ErrDuplicateCue        = errors.New("cue already exists")
	ErrCueNotFound         = errors.New("cue not found")
	ErrInvalidDuration     = errors.New("invalid cue duration")
	ErrCueTooLong          = errors.New("cue duration exceeds maximum")
	ErrInvalidPriority     = errors.New("invalid cue priority")
	ErrNoSlot              = errors.New("no free cue slot")
	ErrInvalidWindow       = errors.New("invalid query window")
	ErrDailyBudgetExceeded = errors.New("daily splice budget exceeded")
	ErrPlannerCommitted    = errors.New("cue plan is committed")
	ErrBadSnapshot         = errors.New("invalid cue snapshot")
)

// Cue lifecycle states.
const (
	CuePending   = "pending"
	CueCommitted = "committed"
	CueCanceled  = "canceled"
	CueEffective = "effective"
)

// CueConfig fixes the segment grid and the scheduling limits.
type CueConfig struct {
	SegmentMs     int64
	MinGapMs      int64
	MaxCueMs      int64
	DailyBudgetMs int64
}

// Cue is one splice insertion point on the live timeline.
type Cue struct {
	ID          string
	RequestedMs int64
	DurationMs  int64
	Priority    int
	StartMs     int64
	EndMs       int64
	DayStartMs  int64
	State       string
}

// SpliceCuePlanner schedules insertion cues on segment boundaries.
type SpliceCuePlanner struct {
	mu        sync.Mutex
	cfg       CueConfig
	cues      map[string]Cue
	order     []string
	committed bool
}

func NewSpliceCuePlanner(cfg CueConfig) (*SpliceCuePlanner, error) {
	return &SpliceCuePlanner{cfg: cfg, cues: map[string]Cue{}}, nil
}

func (p *SpliceCuePlanner) Align(atMs int64) int64 {
	return 0
}

func (p *SpliceCuePlanner) AddCue(id string, requestedMs, durationMs int64, priority int) (Cue, error) {
	return Cue{}, errNotImplemented
}

func (p *SpliceCuePlanner) SetPriority(id string, priority int) error {
	return errNotImplemented
}

func (p *SpliceCuePlanner) Validate() error {
	return errNotImplemented
}

func (p *SpliceCuePlanner) Window(fromMs, toMs int64) ([]Cue, error) {
	return nil, errNotImplemented
}

func (p *SpliceCuePlanner) Commit() error {
	return errNotImplemented
}

func (p *SpliceCuePlanner) Cancel(id string, atMs int64) error {
	return errNotImplemented
}

func (p *SpliceCuePlanner) Cues() []Cue {
	return nil
}

func (p *SpliceCuePlanner) Budget(dayStartMs int64) (int64, error) {
	return 0, errNotImplemented
}

func (p *SpliceCuePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *SpliceCuePlanner) Restore(data []byte) error {
	return errNotImplemented
}
