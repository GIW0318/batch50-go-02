package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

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
	mu        sync.RWMutex
	cfg       ScoreConfig
	points    map[string]*pointState
	order     []string
	scores    map[string]int
	remainder map[string]float64
	streaks   map[string]int
	sudden    bool
	winner    string
}

func NewControlPointScorer(cfg ScoreConfig) *ControlPointScorer {
	s := &ControlPointScorer{cfg: cfg}
	s.init()
	return s
}

func (s *ControlPointScorer) init() {
	s.points = make(map[string]*pointState)
	s.order = nil
	s.scores = make(map[string]int)
	s.remainder = make(map[string]float64)
	s.streaks = make(map[string]int)
	s.sudden = false
	s.winner = ""
}

func (s *ControlPointScorer) AddPoint(id string, pos Vec2, radius float64) error {
	if strings.TrimSpace(id) == "" {
		return ErrBlankIdentifier
	}
	if radius <= 0 || math.IsNaN(radius) {
		return ErrInvalidRadius
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.points[id]; ok {
		return ErrPointExists
	}
	if s.cfg.MaxPoints > 0 && len(s.points) >= s.cfg.MaxPoints {
		return ErrPointLimit
	}
	s.points[id] = &pointState{pos: pos, radius: radius}
	s.order = append(s.order, id)
	return nil
}

func (s *ControlPointScorer) SetOwner(pointID, team string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.points[pointID]
	if !ok {
		return ErrUnknownPoint
	}
	if strings.TrimSpace(team) == "" {
		return ErrBlankTeam
	}
	if p.owner == team {
		p.contests = nil
		return nil
	}
	p.owner = team
	p.contests = nil
	s.streaks[team]++
	for other := range s.streaks {
		if other != team {
			s.streaks[other] = 0
		}
	}
	s.addScoreLocked(team, s.cfg.CapturePoints)
	s.checkWinnerLocked()
	return nil
}

func (s *ControlPointScorer) Contest(pointID string, teams []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.points[pointID]
	if !ok {
		return ErrUnknownPoint
	}
	if len(teams) < 2 {
		return ErrContestTeams
	}
	seen := make(map[string]struct{}, len(teams))
	for _, team := range teams {
		if strings.TrimSpace(team) == "" {
			return ErrContestTeams
		}
		if _, dup := seen[team]; dup {
			return ErrContestTeams
		}
		seen[team] = struct{}{}
	}
	if s.cfg.MaxTeamsPerContest > 0 && len(teams) > s.cfg.MaxTeamsPerContest {
		return ErrContestLimit
	}
	contests := make([]string, len(teams))
	copy(contests, teams)
	p.contests = contests
	return nil
}

func (s *ControlPointScorer) Tick(dt float64) (ScoreDelta, error) {
	if dt <= 0 || math.IsNaN(dt) || math.IsInf(dt, 1) {
		return ScoreDelta{}, ErrBadDelta
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delta := ScoreDelta{Deltas: map[string]int{}, Totals: map[string]int{}}
	if s.winner != "" || s.sudden {
		return delta, nil
	}
	gains := make(map[string]float64)
	for _, id := range s.order {
		p := s.points[id]
		if p.owner == "" || len(p.contests) > 0 {
			continue
		}
		mult := 1.0
		if s.cfg.StreakThreshold > 0 && s.cfg.StreakFactor > 1 &&
			s.streaks[p.owner] >= s.cfg.StreakThreshold {
			mult = s.cfg.StreakFactor
		}
		gains[p.owner] += float64(s.cfg.PointsPerSecond) * mult * dt
	}
	teams := make([]string, 0, len(gains))
	for team := range gains {
		teams = append(teams, team)
	}
	sort.Strings(teams)
	for _, team := range teams {
		total := s.remainder[team] + gains[team]
		whole := int(total)
		s.remainder[team] = total - float64(whole)
		if whole <= 0 {
			continue
		}
		if s.cfg.MaxScore > 0 && s.scores[team]+whole > s.cfg.MaxScore {
			whole = s.cfg.MaxScore - s.scores[team]
			s.remainder[team] = 0
		}
		if whole <= 0 {
			continue
		}
		s.scores[team] += whole
		delta.Deltas[team] = whole
		delta.Totals[team] = s.scores[team]
	}
	s.checkWinnerLocked()
	return delta, nil
}

func (s *ControlPointScorer) Score(team string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.scores[team]
}

func (s *ControlPointScorer) SuddenDeath(enable bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !enable {
		s.sudden = false
		return nil
	}
	if len(s.scores) < 2 {
		return ErrNotTied
	}
	top := -1
	tied := 0
	for _, score := range s.scores {
		if score > top {
			top = score
			tied = 1
		} else if score == top {
			tied++
		}
	}
	if tied < 2 {
		return ErrNotTied
	}
	s.sudden = true
	return nil
}

func (s *ControlPointScorer) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	return nil
}

func (s *ControlPointScorer) Owner(pointID string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.points[pointID]
	if !ok || p.owner == "" {
		return "", false
	}
	return p.owner, true
}

func (s *ControlPointScorer) Contested(pointID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.points[pointID]
	return ok && len(p.contests) > 0
}

func (s *ControlPointScorer) Points() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.order))
	copy(out, s.order)
	return out
}

func (s *ControlPointScorer) Winner() (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.winner == "" {
		return "", false
	}
	return s.winner, true
}

func (s *ControlPointScorer) addScoreLocked(team string, pts int) {
	if pts <= 0 {
		return
	}
	if s.cfg.MaxScore > 0 && s.scores[team]+pts > s.cfg.MaxScore {
		pts = s.cfg.MaxScore - s.scores[team]
	}
	if pts <= 0 {
		return
	}
	s.scores[team] += pts
}

func (s *ControlPointScorer) checkWinnerLocked() {
	if s.winner != "" || s.cfg.TargetScore <= 0 {
		return
	}
	leader := ""
	top := -1
	tied := false
	for team, score := range s.scores {
		if score > top {
			leader, top, tied = team, score, false
		} else if score == top {
			tied = true
		}
	}
	if leader != "" && !tied && top >= s.cfg.TargetScore {
		s.winner = leader
	}
}

type snapshotPoint struct {
	ID       string   `json:"id"`
	Pos      Vec2     `json:"pos"`
	Radius   float64  `json:"radius"`
	Owner    string   `json:"owner,omitempty"`
	Contests []string `json:"contests,omitempty"`
}

type snapshotState struct {
	Points    []snapshotPoint    `json:"points"`
	Scores    map[string]int     `json:"scores"`
	Remainder map[string]float64 `json:"remainder"`
	Streaks   map[string]int     `json:"streaks"`
	Sudden    bool               `json:"sudden"`
	Winner    string             `json:"winner,omitempty"`
}

func (s *ControlPointScorer) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := snapshotState{
		Points:    make([]snapshotPoint, 0, len(s.order)),
		Scores:    make(map[string]int, len(s.scores)),
		Remainder: make(map[string]float64, len(s.remainder)),
		Streaks:   make(map[string]int, len(s.streaks)),
		Sudden:    s.sudden,
		Winner:    s.winner,
	}
	for _, id := range s.order {
		p := s.points[id]
		sp := snapshotPoint{ID: id, Pos: p.pos, Radius: p.radius, Owner: p.owner}
		if len(p.contests) > 0 {
			sp.Contests = make([]string, len(p.contests))
			copy(sp.Contests, p.contests)
		}
		snap.Points = append(snap.Points, sp)
	}
	for team, score := range s.scores {
		snap.Scores[team] = score
	}
	for team, rem := range s.remainder {
		snap.Remainder[team] = rem
	}
	for team, streak := range s.streaks {
		snap.Streaks[team] = streak
	}
	return json.Marshal(snap)
}

func (s *ControlPointScorer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotState
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if s.cfg.MaxPoints > 0 && len(snap.Points) > s.cfg.MaxPoints {
		return ErrBadSnapshot
	}
	points := make(map[string]*pointState, len(snap.Points))
	order := make([]string, 0, len(snap.Points))
	for _, sp := range snap.Points {
		if strings.TrimSpace(sp.ID) == "" || sp.Radius <= 0 || math.IsNaN(sp.Radius) {
			return ErrBadSnapshot
		}
		if _, dup := points[sp.ID]; dup {
			return ErrBadSnapshot
		}
		if s.cfg.MaxTeamsPerContest > 0 && len(sp.Contests) > s.cfg.MaxTeamsPerContest {
			return ErrBadSnapshot
		}
		seen := make(map[string]struct{}, len(sp.Contests))
		for _, team := range sp.Contests {
			if strings.TrimSpace(team) == "" {
				return ErrBadSnapshot
			}
			if _, dup := seen[team]; dup {
				return ErrBadSnapshot
			}
			seen[team] = struct{}{}
		}
		var contests []string
		if len(sp.Contests) > 0 {
			contests = make([]string, len(sp.Contests))
			copy(contests, sp.Contests)
		}
		points[sp.ID] = &pointState{pos: sp.Pos, radius: sp.Radius, owner: sp.Owner, contests: contests}
		order = append(order, sp.ID)
	}
	scores := make(map[string]int, len(snap.Scores))
	for team, score := range snap.Scores {
		if strings.TrimSpace(team) == "" || score < 0 || (s.cfg.MaxScore > 0 && score > s.cfg.MaxScore) {
			return ErrBadSnapshot
		}
		scores[team] = score
	}
	remainder := make(map[string]float64, len(snap.Remainder))
	for team, rem := range snap.Remainder {
		if strings.TrimSpace(team) == "" || rem < 0 || math.IsNaN(rem) || math.IsInf(rem, 0) {
			return ErrBadSnapshot
		}
		remainder[team] = rem
	}
	streaks := make(map[string]int, len(snap.Streaks))
	for team, streak := range snap.Streaks {
		if strings.TrimSpace(team) == "" || streak < 0 {
			return ErrBadSnapshot
		}
		streaks[team] = streak
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.points = points
	s.order = order
	s.scores = scores
	s.remainder = remainder
	s.streaks = streaks
	s.sudden = snap.Sudden
	s.winner = snap.Winner
	return nil
}
