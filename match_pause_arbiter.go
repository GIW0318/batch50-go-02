package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// 对局状态。
const (
	MatchRunning  = "running"
	MatchPending  = "pending"
	MatchPaused   = "paused"
	MatchResuming = "resuming"
)

var (
	ErrInvalidMatch     = errors.New("invalid match id")
	ErrMatchExists      = errors.New("match already open")
	ErrMatchNotFound    = errors.New("match not found")
	ErrInvalidTeam      = errors.New("invalid team")
	ErrNoPausesLeft     = errors.New("pause count exhausted")
	ErrBudgetExhausted  = errors.New("pause budget exhausted")
	ErrDuplicateRequest = errors.New("pause request already pending")
	ErrPendingLimit     = errors.New("pending ticket limit reached")
	ErrTicketNotFound   = errors.New("pause ticket not found")
	ErrTicketExpired    = errors.New("pause ticket expired")
	ErrInvalidReason    = errors.New("reject reason required")
	ErrStateConflict    = errors.New("match state does not allow the operation")
	ErrPauseActive      = errors.New("pause still active")
	ErrCountdownActive  = errors.New("resume countdown still active")
	ErrBadSnapshot      = errors.New("invalid pause snapshot")
)

type PauseConfig struct {
	MaxPausesPerTeam   int           `json:"max_pauses_per_team"`
	MaxPauseDuration   time.Duration `json:"max_pause_duration"`
	TotalBudget        time.Duration `json:"total_budget"`
	ConfirmTimeout     time.Duration `json:"confirm_timeout"`
	ResumeCountdown    time.Duration `json:"resume_countdown"`
	MaxPendingPerMatch int           `json:"max_pending_per_match"`
}

type Ticket struct {
	ID          string    `json:"id"`
	Match       string    `json:"match"`
	Team        string    `json:"team"`
	RequestedAt time.Time `json:"requested_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type BudgetState struct {
	Match      string        `json:"match"`
	Team       string        `json:"team"`
	PausesLeft int           `json:"pauses_left"`
	BudgetLeft time.Duration `json:"budget_left"`
}

type PauseState struct {
	Match       string    `json:"match"`
	State       string    `json:"state"`
	Teams       []string  `json:"teams"`
	Ticket      string    `json:"ticket"`
	PausedTeam  string    `json:"paused_team"`
	PausedUntil time.Time `json:"paused_until"`
	ResumeAt    time.Time `json:"resume_at"`
}

type Input struct {
	Team   string `json:"team"`
	Frame  int64  `json:"frame"`
	Action string `json:"action"`
}

type matchRecord struct {
	id          string
	teams       []string
	state       string
	pending     []*Ticket
	pausedTeam  string
	pausedUntil time.Time
	resumeAt    time.Time
	pauses      map[string]int
	budget      map[string]time.Duration
	inputs      []Input
	seq         int64
}

type MatchPauseArbiter struct {
	mu      sync.Mutex
	cfg     PauseConfig
	now     time.Time
	matches map[string]*matchRecord
}

func NewMatchPauseArbiter(cfg PauseConfig) *MatchPauseArbiter {
	return &MatchPauseArbiter{cfg: cfg}
}

func (a *MatchPauseArbiter) SetNow(now time.Time) {
	a.now = now
}

func (a *MatchPauseArbiter) Open(match string, teams []string) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Finish(match string) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Request(match, team string, now time.Time) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (a *MatchPauseArbiter) Confirm(match, ticket string) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Reject(match, ticket string, reason string) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Resume(match string, now time.Time) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Budget(match, team string) BudgetState {
	return BudgetState{}
}

func (a *MatchPauseArbiter) Pending(match string) []Ticket {
	return nil
}

func (a *MatchPauseArbiter) State(match string) PauseState {
	return PauseState{}
}

func (a *MatchPauseArbiter) Abandon(match, team string) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Submit(match, team string, in Input) error {
	return errNotImplemented
}

func (a *MatchPauseArbiter) Inputs(match string) []Input {
	return nil
}

func (a *MatchPauseArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *MatchPauseArbiter) Restore(data []byte) error {
	return errNotImplemented
}
