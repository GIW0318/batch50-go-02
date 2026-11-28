package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	PhaseIdle     = "idle"
	PhaseRunning  = "running"
	PhaseSwitched = "switched"
	PhaseAborted  = "aborted"
)

var (
	ErrBadMemory      = errors.New("invalid memory geometry")
	ErrPageLimit      = errors.New("page count exceeds limit")
	ErrPageRange      = errors.New("page range out of bounds")
	ErrBandwidth      = errors.New("invalid migration bandwidth")
	ErrUnexpectedPage = errors.New("page was not dirty in this round")
	ErrRoundMismatch  = errors.New("round does not match current round")
	ErrRoundLimit     = errors.New("round limit reached")
	ErrSourceSealed   = errors.New("source writes are sealed")
	ErrNotConverged   = errors.New("migration has not converged")
	ErrAborted        = errors.New("migration aborted")
	ErrBadSnapshot    = errors.New("invalid migration snapshot")
)

type Config struct {
	MaxPages      int           `json:"max_pages"`
	MaxRounds     int           `json:"max_rounds"`
	RoundLatency  time.Duration `json:"round_latency"`
	DowntimeLimit time.Duration `json:"downtime_limit"`
}

type Round struct {
	Index    int   `json:"index"`
	Budget   int   `json:"budget"`
	Dirty    []int `json:"dirty"`
	Assigned int   `json:"assigned"`
}

type Progress struct {
	Round     int `json:"round"`
	Copied    int `json:"copied"`
	Remaining int `json:"remaining"`
	Total     int `json:"total"`
	Bandwidth int `json:"bandwidth"`
}

type State struct {
	Phase       string        `json:"phase"`
	Pages       int           `json:"pages"`
	DirtyPages  int           `json:"dirty_pages"`
	RoundIndex  int           `json:"round_index"`
	Converged   bool          `json:"converged"`
	Downtime    time.Duration `json:"downtime"`
	SwitchedAt  time.Time     `json:"switched_at"`
	AbortReason string        `json:"abort_reason"`
}

type LiveMigrationTracker struct {
	mu           sync.Mutex
	cfg          Config
	pages        int
	pageSize     int
	phase        string
	roundIndex   int
	bandwidth    int
	dirty        map[int]bool
	lastNewDirty int
	current      Round
	switchedAt   time.Time
	abortReason  string
}

func NewLiveMigrationTracker(cfg Config) *LiveMigrationTracker {
	return &LiveMigrationTracker{
		cfg:   cfg,
		phase: PhaseIdle,
		dirty: map[int]bool{},
	}
}

func (m *LiveMigrationTracker) SetMemory(pages int, pageSize int) error {
	return errNotImplemented
}

func (m *LiveMigrationTracker) BitmapBytes() int {
	return 0
}

func (m *LiveMigrationTracker) Dirty(start, count int) error {
	return errNotImplemented
}

func (m *LiveMigrationTracker) BeginRound(bandwidth int) (Round, error) {
	return Round{}, errNotImplemented
}

func (m *LiveMigrationTracker) CompleteRound(r Round, copied []int) (Progress, error) {
	return Progress{}, errNotImplemented
}

func (m *LiveMigrationTracker) Converged() bool {
	return false
}

func (m *LiveMigrationTracker) EstimateDowntime() time.Duration {
	return 0
}

func (m *LiveMigrationTracker) SwitchOver(at time.Time) error {
	return errNotImplemented
}

func (m *LiveMigrationTracker) Abort(reason string) error {
	return errNotImplemented
}

func (m *LiveMigrationTracker) State() (State, error) {
	return State{}, errNotImplemented
}

func (m *LiveMigrationTracker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (m *LiveMigrationTracker) Restore(data []byte) error {
	return errNotImplemented
}
