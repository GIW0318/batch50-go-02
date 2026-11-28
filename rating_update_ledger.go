package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	StageProvisional = "provisional"
	StageTransition  = "transition"
	StageEstablished = "established"
)

var (
	ErrBlankPlayer     = errors.New("player id is required")
	ErrPlayerExists    = errors.New("player already registered")
	ErrPlayerLimit     = errors.New("player limit reached")
	ErrRatingRange     = errors.New("rating out of allowed range")
	ErrUnknownPlayer   = errors.New("player not registered")
	ErrBlankMatch      = errors.New("match id is required")
	ErrInvalidTeams    = errors.New("invalid team layout")
	ErrInvalidWinner   = errors.New("invalid winner index")
	ErrUnknownMatch    = errors.New("match not found")
	ErrMatchRolledBack = errors.New("match already rolled back")
	ErrUnknownStage    = errors.New("unknown k-factor stage")
	ErrInvalidK        = errors.New("k-factor must be positive")
	ErrBadSnapshot     = errors.New("invalid rating snapshot")
)

type Delta struct {
	PlayerID string
	Before   float64
	After    float64
	Change   float64
}

type RatingConfig struct {
	DefaultRating     float64
	MinRating         float64
	MaxRating         float64
	ProvisionalGames  int
	ProvisionalK      float64
	TransitionK       float64
	EstablishedK      float64
	MaxTeams          int
	MaxPlayersPerTeam int
	MaxPlayers        int
}

type playerState struct {
	rating         float64
	games          int
	matches        int
	provisionalEnd bool
}

type matchRecord struct {
	id         string
	deltas     []Delta
	rolledBack bool
}

type RatingUpdateLedger struct {
	mu      sync.Mutex
	cfg     RatingConfig
	players map[string]*playerState
	stages  map[string]float64
	matches map[string]*matchRecord
	order   []string
}

func NewRatingUpdateLedger(cfg RatingConfig) *RatingUpdateLedger {
	return &RatingUpdateLedger{cfg: cfg}
}

func (l *RatingUpdateLedger) Register(playerID string, rating float64) error {
	return errNotImplemented
}

func (l *RatingUpdateLedger) Preview(matchID string, teams [][]string, winner int) ([]Delta, error) {
	return nil, errNotImplemented
}

func (l *RatingUpdateLedger) Submit(matchID string, teams [][]string, winner int) ([]Delta, error) {
	return nil, errNotImplemented
}

func (l *RatingUpdateLedger) Rating(playerID string) float64 {
	return 0
}

func (l *RatingUpdateLedger) Provisional(playerID string) bool {
	return false
}

func (l *RatingUpdateLedger) SetKFactor(stage string, k float64) error {
	return errNotImplemented
}

func (l *RatingUpdateLedger) Rollback(matchID string) error {
	return errNotImplemented
}

func (l *RatingUpdateLedger) Matches(playerID string) int {
	return 0
}

func (l *RatingUpdateLedger) History(matchID string) ([]Delta, bool) {
	return nil, false
}

func (l *RatingUpdateLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *RatingUpdateLedger) Restore(data []byte) error {
	return errNotImplemented
}
