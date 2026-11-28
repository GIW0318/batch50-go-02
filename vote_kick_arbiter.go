package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
}

func NewVoteKickArbiter(cfg VoteConfig) *VoteKickArbiter {
	return &VoteKickArbiter{cfg: cfg}
}

func (a *VoteKickArbiter) SetNow(now time.Time) {
	a.now = now
}

func (a *VoteKickArbiter) JoinMatch(matchID, playerID string) error {
	return errNotImplemented
}

func (a *VoteKickArbiter) LeaveMatch(matchID, playerID string) error {
	return errNotImplemented
}

func (a *VoteKickArbiter) Online(matchID string) []string {
	return nil
}

func (a *VoteKickArbiter) OpenVote(matchID, targetID, initiatorID string, at time.Time) (Vote, error) {
	return Vote{}, errNotImplemented
}

func (a *VoteKickArbiter) Cast(voteID, voterID string, choice Choice) error {
	return errNotImplemented
}

func (a *VoteKickArbiter) Close(voteID string) (Outcome, error) {
	return Outcome{}, errNotImplemented
}

func (a *VoteKickArbiter) Cancel(voteID string) error {
	return errNotImplemented
}

func (a *VoteKickArbiter) Status(voteID string) (Vote, error) {
	return Vote{}, errNotImplemented
}

func (a *VoteKickArbiter) Cooldown(matchID, targetID string, at time.Time) (time.Duration, error) {
	return 0, errNotImplemented
}

func (a *VoteKickArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *VoteKickArbiter) Restore(data []byte) error {
	return errNotImplemented
}
