package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrInvalidTime     = errors.New("invalid timestamp")
	ErrLadderInvalid   = errors.New("invalid penalty ladder")
	ErrLadderLimit     = errors.New("penalty ladder exceeds the tier limit")
	ErrRecordLimit     = errors.New("player abandon records exceed the limit")
	ErrNoActivePenalty = errors.New("no active penalty")
	ErrPlayerNotFound  = errors.New("player not found")
	ErrInvalidReason   = errors.New("reason is required")
	ErrInvalidParty    = errors.New("invalid party roster")
	ErrBadSnapshot     = errors.New("invalid ledger snapshot")
)

// Tier is one rung of the abandon penalty ladder.
type Tier struct {
	Abandons    int   `json:"abandons"`
	CooldownSec int64 `json:"cooldown_sec"`
}

// Penalty is the externally visible penalty of one player.
type Penalty struct {
	Player   string `json:"player"`
	Tier     int    `json:"tier"`
	Abandons int    `json:"abandons"`
	Cooldown int64  `json:"cooldown_sec"`
	Until    int64  `json:"until"`
	Captain  bool   `json:"captain"`
	Forgiven bool   `json:"forgiven"`
}

// Stats summarizes the whole ledger.
type Stats struct {
	Players   int `json:"players"`
	Abandons  int `json:"abandons"`
	Completes int `json:"completes"`
	Forgiven  int `json:"forgiven"`
}

// LedgerConfig carries the hard limits of one ledger instance.
type LedgerConfig struct {
	WindowSec  int64
	MaxTiers   int
	MaxRecords int
}

type abandonRecord struct {
	MatchID string `json:"match_id"`
	At      int64  `json:"at"`
}

type playerState struct {
	Tier      int             `json:"tier"`
	Until     int64           `json:"until"`
	Captain   bool            `json:"captain"`
	Forgiven  bool            `json:"forgiven"`
	Records   []abandonRecord `json:"records"`
	Completes []string        `json:"completes"`
	Reasons   []string        `json:"reasons,omitempty"`
}

func newPlayerState() *playerState {
	return &playerState{}
}

func (ps *playerState) completed(matchID string) bool {
	for _, id := range ps.Completes {
		if id == matchID {
			return true
		}
	}
	return false
}

type party struct {
	Players []string `json:"players"`
	Captain string   `json:"captain"`
}

// AbandonPenaltyLedger records abandons, completions and party fallout.
type AbandonPenaltyLedger struct {
	mu        sync.Mutex
	cfg       LedgerConfig
	ladder    []Tier
	players   map[string]*playerState
	parties   map[string]party
	partyPen  map[string][]Penalty
	abandons  int
	completes int
	forgiven  int
}

func NewAbandonPenaltyLedger(cfg LedgerConfig) *AbandonPenaltyLedger {
	ladder := []Tier{
		{Abandons: 1, CooldownSec: 300},
		{Abandons: 2, CooldownSec: 900},
		{Abandons: 3, CooldownSec: 3600},
	}
	if cfg.MaxTiers > 0 && len(ladder) > cfg.MaxTiers {
		ladder = ladder[:cfg.MaxTiers]
	}
	return &AbandonPenaltyLedger{
		cfg:      cfg,
		ladder:   ladder,
		players:  make(map[string]*playerState),
		parties:  make(map[string]party),
		partyPen: make(map[string][]Penalty),
	}
}

func validateLadder(tiers []Tier, maxTiers int) error {
	if len(tiers) == 0 {
		return ErrLadderInvalid
	}
	if maxTiers > 0 && len(tiers) > maxTiers {
		return ErrLadderLimit
	}
	prevAbandons := 0
	var prevCooldown int64
	for i, t := range tiers {
		if t.Abandons <= 0 || t.CooldownSec <= 0 {
			return ErrLadderInvalid
		}
		if i > 0 && (t.Abandons <= prevAbandons || t.CooldownSec <= prevCooldown) {
			return ErrLadderInvalid
		}
		prevAbandons = t.Abandons
		prevCooldown = t.CooldownSec
	}
	return nil
}

// effectiveTierLocked reports the stored tier unless the cooldown has run out.
func effectiveTier(ps *playerState, at int64) int {
	if ps.Tier > 0 && at < ps.Until {
		return ps.Tier
	}
	return 0
}

func (l *AbandonPenaltyLedger) pruneLocked(ps *playerState, at int64) {
	if l.cfg.WindowSec <= 0 {
		return
	}
	kept := ps.Records[:0]
	for _, r := range ps.Records {
		if at-r.At < l.cfg.WindowSec {
			kept = append(kept, r)
		}
	}
	ps.Records = kept
}

func (l *AbandonPenaltyLedger) tierForCountLocked(count int) int {
	tier := 0
	for i, t := range l.ladder {
		if t.Abandons <= count {
			tier = i + 1
		} else {
			break
		}
	}
	if tier < 1 {
		tier = 1
	}
	if tier > len(l.ladder) {
		tier = len(l.ladder)
	}
	return tier
}

func (l *AbandonPenaltyLedger) penaltyLocked(player string, ps *playerState, at int64) Penalty {
	p := Penalty{
		Player:   player,
		Captain:  ps.Captain,
		Forgiven: ps.Forgiven,
		Abandons: len(ps.Records),
		Until:    ps.Until,
	}
	if tier := effectiveTier(ps, at); tier > 0 {
		p.Tier = tier
		p.Cooldown = ps.Until - at
	}
	return p
}

func (l *AbandonPenaltyLedger) RecordAbandon(matchID, player string, at int64) (Penalty, error) {
	if strings.TrimSpace(matchID) == "" || strings.TrimSpace(player) == "" {
		return Penalty{}, ErrInvalidInput
	}
	if at < 0 {
		return Penalty{}, ErrInvalidTime
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	ps := l.players[player]
	if ps == nil {
		ps = newPlayerState()
		l.players[player] = ps
	}
	for _, r := range ps.Records {
		if r.MatchID == matchID {
			l.pruneLocked(ps, at)
			return l.penaltyLocked(player, ps, at), nil
		}
	}
	l.pruneLocked(ps, at)
	if l.cfg.MaxRecords > 0 && len(ps.Records) >= l.cfg.MaxRecords {
		return Penalty{}, ErrRecordLimit
	}
	ps.Records = append(ps.Records, abandonRecord{MatchID: matchID, At: at})

	tier := l.tierForCountLocked(len(ps.Records))
	if eff := effectiveTier(ps, at); eff > tier {
		tier = eff
	}
	if tier > len(l.ladder) {
		tier = len(l.ladder)
	}
	cooldown := l.ladder[tier-1].CooldownSec
	until := at + cooldown
	if ps.Until > until {
		until = ps.Until
	}
	ps.Tier = tier
	ps.Until = until
	ps.Forgiven = false
	l.abandons++

	pen := Penalty{
		Player:   player,
		Tier:     tier,
		Abandons: len(ps.Records),
		Cooldown: cooldown,
		Until:    until,
		Captain:  ps.Captain,
	}
	l.applyPartyLocked(matchID, player, pen, at)
	return pen, nil
}

func (l *AbandonPenaltyLedger) applyPartyLocked(matchID, player string, pen Penalty, at int64) {
	p, ok := l.parties[matchID]
	if !ok {
		return
	}
	if player == p.Captain {
		pen.Captain = true
		if ps := l.players[player]; ps != nil {
			ps.Captain = true
		}
	}
	entries := []Penalty{pen}
	if p.Captain != player {
		cps := l.players[p.Captain]
		if cps == nil {
			cps = newPlayerState()
			l.players[p.Captain] = cps
		}
		cps.Captain = true
		capPen := l.penaltyLocked(p.Captain, cps, at)
		capPen.Captain = true
		entries = append(entries, capPen)
	}
	l.partyPen[matchID] = append(l.partyPen[matchID], entries...)
}

func (l *AbandonPenaltyLedger) RecordComplete(matchID, player string, at int64) (Penalty, error) {
	if strings.TrimSpace(matchID) == "" || strings.TrimSpace(player) == "" {
		return Penalty{}, ErrInvalidInput
	}
	if at < 0 {
		return Penalty{}, ErrInvalidTime
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	ps := l.players[player]
	if ps == nil {
		return Penalty{}, ErrNoActivePenalty
	}
	if ps.completed(matchID) {
		return l.penaltyLocked(player, ps, at), nil
	}
	if effectiveTier(ps, at) == 0 {
		return Penalty{}, ErrNoActivePenalty
	}
	ps.Completes = append(ps.Completes, matchID)
	ps.Tier--
	if ps.Tier <= 0 {
		ps.Tier = 0
		ps.Until = 0
	}
	l.completes++
	return l.penaltyLocked(player, ps, at), nil
}

func (l *AbandonPenaltyLedger) Current(player string, at int64) (Penalty, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ps := l.players[player]
	if ps == nil {
		return Penalty{}, ErrPlayerNotFound
	}
	l.pruneLocked(ps, at)
	return l.penaltyLocked(player, ps, at), nil
}

func (l *AbandonPenaltyLedger) Decay(player string, at int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	ps := l.players[player]
	if ps == nil {
		return 0
	}
	return effectiveTier(ps, at)
}

func (l *AbandonPenaltyLedger) SetLadder(tiers []Tier) error {
	if err := validateLadder(tiers, l.cfg.MaxTiers); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ladder = append([]Tier(nil), tiers...)
	return nil
}

func (l *AbandonPenaltyLedger) SetParty(matchID string, players []string, captain string) error {
	if strings.TrimSpace(matchID) == "" || len(players) == 0 || strings.TrimSpace(captain) == "" {
		return ErrInvalidParty
	}
	found := false
	for _, p := range players {
		if strings.TrimSpace(p) == "" {
			return ErrInvalidParty
		}
		if p == captain {
			found = true
		}
	}
	if !found {
		return ErrInvalidParty
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.parties[matchID] = party{Players: append([]string(nil), players...), Captain: captain}
	return nil
}

func (l *AbandonPenaltyLedger) PartyPenalty(matchID string) []Penalty {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := l.partyPen[matchID]
	if len(entries) == 0 {
		return nil
	}
	return append([]Penalty(nil), entries...)
}

func (l *AbandonPenaltyLedger) Forgive(player, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrInvalidReason
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ps := l.players[player]
	if ps == nil {
		return ErrPlayerNotFound
	}
	if ps.Tier == 0 {
		return ErrNoActivePenalty
	}
	ps.Tier = 0
	ps.Until = 0
	ps.Forgiven = true
	ps.Reasons = append(ps.Reasons, reason)
	l.forgiven++
	return nil
}

func (l *AbandonPenaltyLedger) Stats() Stats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return Stats{
		Players:   len(l.players),
		Abandons:  l.abandons,
		Completes: l.completes,
		Forgiven:  l.forgiven,
	}
}

type snapshot struct {
	Version        int                     `json:"version"`
	Ladder         []Tier                  `json:"ladder"`
	Players        map[string]*playerState `json:"players"`
	Parties        map[string]party        `json:"parties,omitempty"`
	PartyPenalties map[string][]Penalty    `json:"party_penalties,omitempty"`
	Abandons       int                     `json:"abandons"`
	Completes      int                     `json:"completes"`
	Forgiven       int                     `json:"forgiven"`
}

const snapshotVersion = 1

func (l *AbandonPenaltyLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	snap := snapshot{
		Version:        snapshotVersion,
		Ladder:         append([]Tier(nil), l.ladder...),
		Players:        make(map[string]*playerState, len(l.players)),
		Parties:        make(map[string]party, len(l.parties)),
		PartyPenalties: make(map[string][]Penalty, len(l.partyPen)),
		Abandons:       l.abandons,
		Completes:      l.completes,
		Forgiven:       l.forgiven,
	}
	for name, ps := range l.players {
		dup := *ps
		dup.Records = append([]abandonRecord(nil), ps.Records...)
		dup.Completes = append([]string(nil), ps.Completes...)
		dup.Reasons = append([]string(nil), ps.Reasons...)
		snap.Players[name] = &dup
	}
	for id, p := range l.parties {
		p.Players = append([]string(nil), p.Players...)
		snap.Parties[id] = p
	}
	for id, entries := range l.partyPen {
		snap.PartyPenalties[id] = append([]Penalty(nil), entries...)
	}
	return json.Marshal(snap)
}

func (l *AbandonPenaltyLedger) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateLadder(snap.Ladder, l.cfg.MaxTiers); err != nil {
		return ErrBadSnapshot
	}
	if snap.Abandons < 0 || snap.Completes < 0 || snap.Forgiven < 0 {
		return ErrBadSnapshot
	}
	players := make(map[string]*playerState, len(snap.Players))
	for name, ps := range snap.Players {
		if strings.TrimSpace(name) == "" || ps == nil || ps.Tier < 0 || ps.Until < 0 {
			return ErrBadSnapshot
		}
		if l.cfg.MaxTiers > 0 && ps.Tier > l.cfg.MaxTiers {
			return ErrBadSnapshot
		}
		if l.cfg.MaxRecords > 0 && len(ps.Records) > l.cfg.MaxRecords {
			return ErrBadSnapshot
		}
		for _, r := range ps.Records {
			if strings.TrimSpace(r.MatchID) == "" || r.At < 0 {
				return ErrBadSnapshot
			}
		}
		dup := *ps
		dup.Records = append([]abandonRecord(nil), ps.Records...)
		dup.Completes = append([]string(nil), ps.Completes...)
		dup.Reasons = append([]string(nil), ps.Reasons...)
		players[name] = &dup
	}
	parties := make(map[string]party, len(snap.Parties))
	for id, p := range snap.Parties {
		p.Players = append([]string(nil), p.Players...)
		parties[id] = p
	}
	partyPen := make(map[string][]Penalty, len(snap.PartyPenalties))
	for id, entries := range snap.PartyPenalties {
		partyPen[id] = append([]Penalty(nil), entries...)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.ladder = append([]Tier(nil), snap.Ladder...)
	l.players = players
	l.parties = parties
	l.partyPen = partyPen
	l.abandons = snap.Abandons
	l.completes = snap.Completes
	l.forgiven = snap.Forgiven
	return nil
}
