package task

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
)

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
	rating float64
	games  int
}

type matchRecord struct {
	deltas     []Delta
	rolledBack bool
}

type RatingUpdateLedger struct {
	mu      sync.Mutex
	cfg     RatingConfig
	players map[string]*playerState
	stages  map[string]float64
	matches map[string]*matchRecord
}

func NewRatingUpdateLedger(cfg RatingConfig) *RatingUpdateLedger {
	return &RatingUpdateLedger{
		cfg:     cfg,
		players: map[string]*playerState{},
		stages: map[string]float64{
			StageProvisional: cfg.ProvisionalK,
			StageTransition:  cfg.TransitionK,
			StageEstablished: cfg.EstablishedK,
		},
		matches: map[string]*matchRecord{},
	}
}

func (l *RatingUpdateLedger) Register(playerID string, rating float64) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if strings.TrimSpace(playerID) == "" {
		return ErrBlankPlayer
	}
	if rating < l.cfg.MinRating || rating > l.cfg.MaxRating {
		return ErrRatingRange
	}
	if _, ok := l.players[playerID]; ok {
		return ErrPlayerExists
	}
	if l.cfg.MaxPlayers > 0 && len(l.players) >= l.cfg.MaxPlayers {
		return ErrPlayerLimit
	}
	l.players[playerID] = &playerState{rating: rating}
	return nil
}

func (l *RatingUpdateLedger) Preview(matchID string, teams [][]string, winner int) ([]Delta, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if err := l.validateMatch(matchID, teams, winner); err != nil {
		return nil, err
	}
	return cloneDeltas(l.computeDeltas(teams, winner)), nil
}

func (l *RatingUpdateLedger) Submit(matchID string, teams [][]string, winner int) ([]Delta, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if rec, ok := l.matches[matchID]; ok {
		return cloneDeltas(rec.deltas), nil
	}
	if err := l.validateMatch(matchID, teams, winner); err != nil {
		return nil, err
	}

	deltas := l.computeDeltas(teams, winner)
	applied := make([]Delta, len(deltas))
	for i, d := range deltas {
		player := l.players[d.PlayerID]
		player.rating = d.After
		player.games++
		applied[i] = d
	}
	l.matches[matchID] = &matchRecord{deltas: applied}
	return cloneDeltas(applied), nil
}

func (l *RatingUpdateLedger) Rating(playerID string) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, ok := l.players[playerID]
	if !ok {
		return 0
	}
	return player.rating
}

func (l *RatingUpdateLedger) Provisional(playerID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, ok := l.players[playerID]
	if !ok {
		return false
	}
	return player.games < l.cfg.ProvisionalGames
}

func (l *RatingUpdateLedger) SetKFactor(stage string, k float64) error {
	switch stage {
	case StageProvisional, StageTransition, StageEstablished:
	default:
		return ErrUnknownStage
	}
	if k <= 0 {
		return ErrInvalidK
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.stages[stage] = k
	return nil
}

func (l *RatingUpdateLedger) Rollback(matchID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, ok := l.matches[matchID]
	if !ok {
		return ErrUnknownMatch
	}
	if rec.rolledBack {
		return ErrMatchRolledBack
	}

	for _, d := range rec.deltas {
		player, ok := l.players[d.PlayerID]
		if !ok {
			continue
		}
		player.rating -= d.Change
		if player.games > 0 {
			player.games--
		}
	}
	rec.rolledBack = true
	return nil
}

func (l *RatingUpdateLedger) Matches(playerID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, ok := l.players[playerID]
	if !ok {
		return 0
	}
	return player.games
}

func (l *RatingUpdateLedger) History(matchID string) ([]Delta, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, ok := l.matches[matchID]
	if !ok {
		return nil, false
	}
	return cloneDeltas(rec.deltas), true
}

type ledgerSnapshot struct {
	Version int                       `json:"version"`
	Players map[string]playerSnapshot `json:"players"`
	Stages  map[string]float64        `json:"stages"`
	Matches map[string]matchSnapshot  `json:"matches"`
}

type playerSnapshot struct {
	Rating float64 `json:"rating"`
	Games  int     `json:"games"`
}

type matchSnapshot struct {
	Deltas     []Delta `json:"deltas"`
	RolledBack bool    `json:"rolled_back"`
}

func (l *RatingUpdateLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := ledgerSnapshot{
		Version: 1,
		Players: make(map[string]playerSnapshot, len(l.players)),
		Stages:  make(map[string]float64, len(l.stages)),
		Matches: make(map[string]matchSnapshot, len(l.matches)),
	}
	for id, player := range l.players {
		snap.Players[id] = playerSnapshot{Rating: player.rating, Games: player.games}
	}
	for stage, k := range l.stages {
		snap.Stages[stage] = k
	}
	for id, rec := range l.matches {
		snap.Matches[id] = matchSnapshot{
			Deltas:     cloneDeltas(rec.deltas),
			RolledBack: rec.rolledBack,
		}
	}
	return json.Marshal(snap)
}

func (l *RatingUpdateLedger) Restore(data []byte) error {
	var snap ledgerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Players == nil || snap.Stages == nil || snap.Matches == nil {
		return ErrBadSnapshot
	}
	for stage, k := range snap.Stages {
		switch stage {
		case StageProvisional, StageTransition, StageEstablished:
		default:
			return ErrBadSnapshot
		}
		if k <= 0 {
			return ErrBadSnapshot
		}
	}
	for id, player := range snap.Players {
		if strings.TrimSpace(id) == "" || player.Games < 0 {
			return ErrBadSnapshot
		}
		if player.Rating < l.cfg.MinRating || player.Rating > l.cfg.MaxRating {
			return ErrBadSnapshot
		}
	}
	for id, rec := range snap.Matches {
		if strings.TrimSpace(id) == "" || len(rec.Deltas) == 0 {
			return ErrBadSnapshot
		}
	}

	players := make(map[string]*playerState, len(snap.Players))
	for id, player := range snap.Players {
		players[id] = &playerState{rating: player.Rating, games: player.Games}
	}
	stages := make(map[string]float64, len(snap.Stages))
	for stage, k := range snap.Stages {
		stages[stage] = k
	}
	matches := make(map[string]*matchRecord, len(snap.Matches))
	for id, rec := range snap.Matches {
		matches[id] = &matchRecord{
			deltas:     cloneDeltas(rec.Deltas),
			rolledBack: rec.RolledBack,
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.players = players
	l.stages = stages
	l.matches = matches
	return nil
}

func (l *RatingUpdateLedger) validateMatch(matchID string, teams [][]string, winner int) error {
	if strings.TrimSpace(matchID) == "" {
		return ErrBlankMatch
	}
	if len(teams) < 2 || (l.cfg.MaxTeams > 0 && len(teams) > l.cfg.MaxTeams) {
		return ErrInvalidTeams
	}
	for _, members := range teams {
		if len(members) < 1 || (l.cfg.MaxPlayersPerTeam > 0 && len(members) > l.cfg.MaxPlayersPerTeam) {
			return ErrInvalidTeams
		}
	}
	if winner != -1 && (winner < 0 || winner >= len(teams)) {
		return ErrInvalidWinner
	}
	for _, members := range teams {
		for _, id := range members {
			if _, ok := l.players[id]; !ok {
				return ErrUnknownPlayer
			}
		}
	}
	return nil
}

func (l *RatingUpdateLedger) computeDeltas(teams [][]string, winner int) []Delta {
	teamCount := len(teams)
	teamAverage := make([]float64, teamCount)
	for t, members := range teams {
		sum := 0.0
		for _, id := range members {
			sum += l.players[id].rating
		}
		teamAverage[t] = sum / float64(len(members))
	}

	deltas := make([]Delta, 0)
	for t, members := range teams {
		var score float64
		switch {
		case winner == -1:
			score = 0.5
		case t == winner:
			score = 1
		}
		for _, id := range members {
			player := l.players[id]
			k := l.kForGames(player.games)
			expect := 1.0 / (1.0 + math.Pow(10.0, (teamAverage[t]-player.rating)/400.0))
			change := k * (score - expect)
			after := player.rating + change
			if after > l.cfg.MaxRating {
				after = l.cfg.MaxRating
			}
			if after < l.cfg.MinRating {
				after = l.cfg.MinRating
			}
			deltas = append(deltas, Delta{
				PlayerID: id,
				Before:   player.rating,
				After:    after,
				Change:   after - player.rating,
			})
		}
	}
	return deltas
}

func (l *RatingUpdateLedger) kForGames(games int) float64 {
	switch {
	case games < l.cfg.ProvisionalGames:
		return l.stages[StageProvisional]
	case games == l.cfg.ProvisionalGames:
		return l.stages[StageTransition]
	default:
		return l.stages[StageEstablished]
	}
}

func cloneDeltas(in []Delta) []Delta {
	if len(in) == 0 {
		return nil
	}
	out := make([]Delta, len(in))
	copy(out, in)
	return out
}
