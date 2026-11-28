package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Draft steps.
const (
	StepBan  = "ban"
	StepPick = "pick"
)

var (
	ErrPoolEmpty       = errors.New("hero pool is empty")
	ErrPoolBlank       = errors.New("hero pool contains a blank id")
	ErrPoolDuplicate   = errors.New("hero pool contains duplicate ids")
	ErrPoolUndefined   = errors.New("hero pool is not defined")
	ErrPoolTooLarge    = errors.New("hero pool exceeds the configured limit")
	ErrPoolTooSmall    = errors.New("hero pool cannot cover the draft")
	ErrSeatsOutOfRange = errors.New("seat count is out of range")
	ErrMatchExists     = errors.New("match already started")
	ErrMatchNotFound   = errors.New("match not found")
	ErrMatchLimit      = errors.New("match limit reached")
	ErrNotInPool       = errors.New("hero is not in the pool")
	ErrHeroUsed        = errors.New("hero is already banned or picked")
	ErrNotYourTurn     = errors.New("seat is not on the clock")
	ErrWrongStep       = errors.New("action does not match the current step")
	ErrPhaseComplete   = errors.New("draft phase is complete")
	ErrClockNil        = errors.New("clock function is nil")
	ErrBadSnapshot     = errors.New("invalid draft snapshot")
)

// DraftConfig carries the hard limits of one arbiter instance.
type DraftConfig struct {
	MaxSeats   int
	MaxMatches int
	MaxPool    int
	BanRounds  int
	PickRounds int
	TurnMs     int64
}

// Phase is the externally visible state of one match draft.
type Phase struct {
	MatchID   string   `json:"match_id"`
	Round     int      `json:"round"`
	Step      string   `json:"step"`
	Seat      string   `json:"seat"`
	Remaining int64    `json:"remaining_ms"`
	Done      bool     `json:"done"`
	Banned    []string `json:"banned"`
	Picked    []string `json:"picked"`
}

// DraftPhaseArbiter owns the per-match draft ledgers.
type DraftPhaseArbiter struct {
	cfg DraftConfig
}

func NewDraftPhaseArbiter(cfg DraftConfig) *DraftPhaseArbiter {
	return &DraftPhaseArbiter{cfg: cfg}
}

func (a *DraftPhaseArbiter) DefinePool(pool []string) error {
	return errNotImplemented
}

func (a *DraftPhaseArbiter) Start(matchID string, seats int) (Phase, error) {
	return Phase{}, errNotImplemented
}

func (a *DraftPhaseArbiter) Ban(matchID, seat, id string) error {
	return errNotImplemented
}

func (a *DraftPhaseArbiter) Pick(matchID, seat, id string) (Phase, error) {
	return Phase{}, errNotImplemented
}

func (a *DraftPhaseArbiter) Preselect(matchID, seat, id string) error {
	return errNotImplemented
}

func (a *DraftPhaseArbiter) Timeout(matchID string) (Phase, error) {
	return Phase{}, errNotImplemented
}

func (a *DraftPhaseArbiter) State(matchID string) (Phase, error) {
	return Phase{}, errNotImplemented
}

func (a *DraftPhaseArbiter) Resume(matchID string, at int64) (Phase, error) {
	return Phase{}, errNotImplemented
}

func (a *DraftPhaseArbiter) SetClock(now func() int64) error {
	return errNotImplemented
}

func (a *DraftPhaseArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *DraftPhaseArbiter) Restore(data []byte) error {
	return errNotImplemented
}
