package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankIdentifier = errors.New("identifier is required")
	ErrBlankTeam       = errors.New("team is required")
	ErrInvalidRadius   = errors.New("capture radius must be positive")
	ErrPointExists     = errors.New("control point already exists")
	ErrPointLimit      = errors.New("control point limit reached")
	ErrUnknownPoint    = errors.New("control point not registered")
	ErrContestTeams    = errors.New("contest requires two distinct teams")
	ErrContestLimit    = errors.New("contest team limit reached")
	ErrBadDelta        = errors.New("frame delta must be positive")
	ErrNotTied         = errors.New("scores are not tied")
	ErrBadSnapshot     = errors.New("invalid scoring snapshot")
)

type Vec2 struct {
	X float64
	Y float64
}

type ScoreConfig struct {
	PointsPerSecond    int
	CapturePoints      int
	TargetScore        int
	StreakThreshold    int
	StreakFactor       float64
	MaxScore           int
	MaxPoints          int
	MaxTeamsPerContest int
}

type ScoreDelta struct {
	Deltas map[string]int
	Totals map[string]int
}

type pointState struct {
	pos      Vec2
	radius   float64
	owner    string
	contests []string
}

type ControlPointScorer struct {
	mu        sync.Mutex
	cfg       ScoreConfig
	points    map[string]pointState
	order     []string
	scores    map[string]int
	remainder map[string]float64
	streaks   map[string]int
	sudden    bool
	winner    string
}

func NewControlPointScorer(cfg ScoreConfig) *ControlPointScorer {
	return &ControlPointScorer{cfg: cfg}
}

func (s *ControlPointScorer) AddPoint(id string, pos Vec2, radius float64) error {
	return errNotImplemented
}

func (s *ControlPointScorer) SetOwner(pointID, team string) error {
	return errNotImplemented
}

func (s *ControlPointScorer) Contest(pointID string, teams []string) error {
	return errNotImplemented
}

func (s *ControlPointScorer) Tick(dt float64) (ScoreDelta, error) {
	return ScoreDelta{}, errNotImplemented
}

func (s *ControlPointScorer) Score(team string) int {
	return 0
}

func (s *ControlPointScorer) SuddenDeath(enable bool) error {
	return errNotImplemented
}

func (s *ControlPointScorer) Reset() error {
	return errNotImplemented
}

func (s *ControlPointScorer) Owner(pointID string) (string, bool) {
	return "", false
}

func (s *ControlPointScorer) Contested(pointID string) bool {
	return false
}

func (s *ControlPointScorer) Points() []string {
	return nil
}

func (s *ControlPointScorer) Winner() (string, bool) {
	return "", false
}

func (s *ControlPointScorer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *ControlPointScorer) Restore(data []byte) error {
	return errNotImplemented
}
