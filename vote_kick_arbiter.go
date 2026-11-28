package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type Choice int

const (
	ChoiceYes Choice = iota + 1
	ChoiceNo
	ChoiceAbstain
)

type VoteState string

const (
	VoteOpen      VoteState = "open"
	VotePassed    VoteState = "passed"
	VoteFailed    VoteState = "failed"
	VoteCancelled VoteState = "cancelled"
)

var (
	ErrBlankIdentifier  = errors.New("identifier is required")
	ErrAlreadyJoined    = errors.New("player already in match")
	ErrNotInMatch       = errors.New("player not in match")
	ErrMatchFull        = errors.New("match player limit reached")
	ErrUnknownPlayer    = errors.New("player not in this match")
	ErrSelfVote         = errors.New("cannot vote to kick yourself")
	ErrVoteLimit        = errors.New("open vote limit reached")
	ErrCooldown         = errors.New("target is in kick cooldown")
	ErrUnknownVote      = errors.New("vote not found")
	ErrVoteClosed       = errors.New("vote is already closed")
	ErrInvalidChoice    = errors.New("invalid vote choice")
	ErrTargetCannotVote = errors.New("target cannot vote")
	ErrBadSnapshot      = errors.New("invalid vote snapshot")
)

type Vote struct {
	ID          string
	MatchID     string
	TargetID    string
	InitiatorID string
	State       VoteState
	OpenedAt    time.Time
	Yes         int
	No          int
	Abstain     int
	Eligible    int
}

type Outcome struct {
	Passed  bool
	Yes     int
	No      int
	Abstain int
	Reason  string
}

type VoteConfig struct {
	Quorum             int
	Cooldown           time.Duration
	VoteTimeout        time.Duration
	MaxOpenPerMatch    int
	MaxPlayersPerMatch int
	MaxVotes           int
}

type voteRecord struct {
	vote     Vote
	choices  map[string]Choice
	closedAt time.Time
}

type VoteKickArbiter struct {
	mu       sync.Mutex
	cfg      VoteConfig
	now      time.Time
	matches  map[string]map[string]bool
	votes    map[string]*voteRecord
	order    []string
	cooldown map[string]time.Time
	seq      int
}

func NewVoteKickArbiter(cfg VoteConfig) *VoteKickArbiter {
	return &VoteKickArbiter{
		cfg:      cfg,
		matches:  make(map[string]map[string]bool),
		votes:    make(map[string]*voteRecord),
		cooldown: make(map[string]time.Time),
	}
}

func (a *VoteKickArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func isBlank(id string) bool {
	return strings.TrimSpace(id) == ""
}

func cooldownKey(matchID, targetID string) string {
	return matchID + "\x00" + targetID
}

func (a *VoteKickArbiter) JoinMatch(matchID, playerID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isBlank(matchID) || isBlank(playerID) {
		return ErrBlankIdentifier
	}
	members := a.matches[matchID]
	if members == nil {
		members = make(map[string]bool)
		a.matches[matchID] = members
	}
	if members[playerID] {
		return ErrAlreadyJoined
	}
	if a.cfg.MaxPlayersPerMatch > 0 && len(members) >= a.cfg.MaxPlayersPerMatch {
		return ErrMatchFull
	}
	members[playerID] = true
	return nil
}

func (a *VoteKickArbiter) LeaveMatch(matchID, playerID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isBlank(matchID) || isBlank(playerID) {
		return ErrBlankIdentifier
	}
	members := a.matches[matchID]
	if members == nil || !members[playerID] {
		return ErrNotInMatch
	}
	delete(members, playerID)
	return nil
}

func (a *VoteKickArbiter) Online(matchID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	members := a.matches[matchID]
	online := make([]string, 0, len(members))
	for id := range members {
		online = append(online, id)
	}
	sort.Strings(online)
	return online
}

func (a *VoteKickArbiter) cooldownRemainingLocked(matchID, targetID string, at time.Time) time.Duration {
	start, ok := a.cooldown[cooldownKey(matchID, targetID)]
	if !ok {
		return 0
	}
	remaining := start.Add(a.cfg.Cooldown).Sub(at)
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (a *VoteKickArbiter) OpenVote(matchID, targetID, initiatorID string, at time.Time) (Vote, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isBlank(matchID) || isBlank(targetID) || isBlank(initiatorID) {
		return Vote{}, ErrBlankIdentifier
	}
	if targetID == initiatorID {
		return Vote{}, ErrSelfVote
	}
	members := a.matches[matchID]
	if members == nil || !members[targetID] || !members[initiatorID] {
		return Vote{}, ErrUnknownPlayer
	}
	if a.cooldownRemainingLocked(matchID, targetID, at) > 0 {
		return Vote{}, ErrCooldown
	}
	openInMatch := 0
	for _, rec := range a.votes {
		if rec.vote.MatchID == matchID && rec.vote.State == VoteOpen {
			openInMatch++
		}
	}
	if a.cfg.MaxOpenPerMatch > 0 && openInMatch >= a.cfg.MaxOpenPerMatch {
		return Vote{}, ErrVoteLimit
	}
	if a.cfg.MaxVotes > 0 && len(a.votes) >= a.cfg.MaxVotes {
		return Vote{}, ErrVoteLimit
	}
	a.seq++
	vote := Vote{
		ID:          fmt.Sprintf("vote-%d", a.seq),
		MatchID:     matchID,
		TargetID:    targetID,
		InitiatorID: initiatorID,
		State:       VoteOpen,
		OpenedAt:    at,
		Eligible:    len(members) - 1,
	}
	a.votes[vote.ID] = &voteRecord{vote: vote, choices: make(map[string]Choice)}
	a.order = append(a.order, vote.ID)
	return vote, nil
}

func (a *VoteKickArbiter) Cast(voteID, voterID string, choice Choice) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isBlank(voteID) || isBlank(voterID) {
		return ErrBlankIdentifier
	}
	rec, ok := a.votes[voteID]
	if !ok {
		return ErrUnknownVote
	}
	if rec.vote.State != VoteOpen {
		return ErrVoteClosed
	}
	switch choice {
	case ChoiceYes, ChoiceNo, ChoiceAbstain:
	default:
		return ErrInvalidChoice
	}
	members := a.matches[rec.vote.MatchID]
	if members == nil || !members[voterID] {
		return ErrNotInMatch
	}
	if voterID == rec.vote.TargetID {
		return ErrTargetCannotVote
	}
	if prev, exists := rec.choices[voterID]; exists {
		a.decrementLocked(rec, prev)
	}
	rec.choices[voterID] = choice
	a.incrementLocked(rec, choice)
	return nil
}

func (a *VoteKickArbiter) incrementLocked(rec *voteRecord, choice Choice) {
	switch choice {
	case ChoiceYes:
		rec.vote.Yes++
	case ChoiceNo:
		rec.vote.No++
	case ChoiceAbstain:
		rec.vote.Abstain++
	}
}

func (a *VoteKickArbiter) decrementLocked(rec *voteRecord, choice Choice) {
	switch choice {
	case ChoiceYes:
		rec.vote.Yes--
	case ChoiceNo:
		rec.vote.No--
	case ChoiceAbstain:
		rec.vote.Abstain--
	}
}

func (a *VoteKickArbiter) Close(voteID string) (Outcome, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, ok := a.votes[voteID]
	if !ok {
		return Outcome{}, ErrUnknownVote
	}
	if rec.vote.State != VoteOpen {
		return Outcome{}, ErrVoteClosed
	}
	outcome := Outcome{
		Yes:     rec.vote.Yes,
		No:      rec.vote.No,
		Abstain: rec.vote.Abstain,
	}
	total := rec.vote.Yes + rec.vote.No + rec.vote.Abstain
	switch {
	case a.cfg.VoteTimeout > 0 && a.now.Sub(rec.vote.OpenedAt) > a.cfg.VoteTimeout:
		outcome.Reason = "timeout"
	case total < a.cfg.Quorum:
		outcome.Reason = "quorum"
	case rec.vote.Yes > rec.vote.No:
		outcome.Passed = true
	default:
		outcome.Reason = "tie"
	}
	if outcome.Passed {
		rec.vote.State = VotePassed
	} else {
		rec.vote.State = VoteFailed
	}
	rec.closedAt = a.now
	a.cooldown[cooldownKey(rec.vote.MatchID, rec.vote.TargetID)] = a.now
	return outcome, nil
}

func (a *VoteKickArbiter) Cancel(voteID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, ok := a.votes[voteID]
	if !ok {
		return ErrUnknownVote
	}
	if rec.vote.State != VoteOpen {
		return ErrVoteClosed
	}
	rec.vote.State = VoteCancelled
	rec.closedAt = a.now
	return nil
}

func (a *VoteKickArbiter) Status(voteID string) (Vote, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, ok := a.votes[voteID]
	if !ok {
		return Vote{}, ErrUnknownVote
	}
	return rec.vote, nil
}

func (a *VoteKickArbiter) Cooldown(matchID, targetID string, at time.Time) (time.Duration, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isBlank(matchID) || isBlank(targetID) {
		return 0, ErrBlankIdentifier
	}
	return a.cooldownRemainingLocked(matchID, targetID, at), nil
}

type snapshotVote struct {
	Vote     Vote
	Choices  map[string]Choice
	ClosedAt time.Time
}

type snapshotData struct {
	Now      time.Time
	Seq      int
	Matches  map[string][]string
	Votes    []snapshotVote
	Cooldown map[string]time.Time
}

func (a *VoteKickArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	data := snapshotData{
		Now:      a.now,
		Seq:      a.seq,
		Matches:  make(map[string][]string, len(a.matches)),
		Votes:    make([]snapshotVote, 0, len(a.order)),
		Cooldown: make(map[string]time.Time, len(a.cooldown)),
	}
	for matchID, members := range a.matches {
		ids := make([]string, 0, len(members))
		for id := range members {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		data.Matches[matchID] = ids
	}
	for _, id := range a.order {
		rec := a.votes[id]
		choices := make(map[string]Choice, len(rec.choices))
		for voter, choice := range rec.choices {
			choices[voter] = choice
		}
		data.Votes = append(data.Votes, snapshotVote{
			Vote:     rec.vote,
			Choices:  choices,
			ClosedAt: rec.closedAt,
		})
	}
	for key, at := range a.cooldown {
		data.Cooldown[key] = at
	}
	return json.Marshal(data)
}

func (a *VoteKickArbiter) Restore(data []byte) error {
	var parsed snapshotData
	if err := json.Unmarshal(data, &parsed); err != nil {
		return ErrBadSnapshot
	}
	if parsed.Matches == nil || parsed.Cooldown == nil {
		return ErrBadSnapshot
	}
	matches := make(map[string]map[string]bool, len(parsed.Matches))
	for matchID, ids := range parsed.Matches {
		members := make(map[string]bool, len(ids))
		for _, id := range ids {
			if isBlank(id) {
				return ErrBadSnapshot
			}
			members[id] = true
		}
		matches[matchID] = members
	}
	votes := make(map[string]*voteRecord, len(parsed.Votes))
	order := make([]string, 0, len(parsed.Votes))
	for _, sv := range parsed.Votes {
		if isBlank(sv.Vote.ID) || votes[sv.Vote.ID] != nil {
			return ErrBadSnapshot
		}
		choices := make(map[string]Choice, len(sv.Choices))
		for voter, choice := range sv.Choices {
			choices[voter] = choice
		}
		votes[sv.Vote.ID] = &voteRecord{
			vote:     sv.Vote,
			choices:  choices,
			closedAt: sv.ClosedAt,
		}
		order = append(order, sv.Vote.ID)
	}
	cooldown := make(map[string]time.Time, len(parsed.Cooldown))
	for key, at := range parsed.Cooldown {
		cooldown[key] = at
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = parsed.Now
	a.seq = parsed.Seq
	a.matches = matches
	a.votes = votes
	a.order = order
	a.cooldown = cooldown
	return nil
}
