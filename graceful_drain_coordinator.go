package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	DrainPhaseAccepting = "accepting"
	DrainPhaseDraining  = "draining"
	DrainPhaseForced    = "forced"
	DrainPhaseStopped   = "stopped"
)

var (
	ErrBlankRequest      = errors.New("request id is required")
	ErrBlankTask         = errors.New("background task id is required")
	ErrDuplicateRequest  = errors.New("request already registered")
	ErrDuplicateTask     = errors.New("background task already started")
	ErrInflightLimit     = errors.New("in-flight request limit reached")
	ErrUnknownRequest    = errors.New("request not registered")
	ErrDraining          = errors.New("coordinator is draining")
	ErrBackgroundBlocked = errors.New("background task start blocked")
	ErrBackgroundLimit   = errors.New("background task limit reached")
	ErrUnknownTask       = errors.New("background task not found")
	ErrBadSnapshot       = errors.New("invalid drain snapshot")
)

type DrainConfig struct {
	GracePeriod        time.Duration
	ForcePeriod        time.Duration
	MaxInflight        int
	MaxBackgroundTasks int
}

type DrainState struct {
	Phase         string    `json:"phase"`
	InFlight      int       `json:"in_flight"`
	Background    int       `json:"background"`
	StartedAt     time.Time `json:"started_at"`
	DrainDeadline time.Time `json:"drain_deadline"`
	ForceDeadline time.Time `json:"force_deadline"`
	Unfinished    []string  `json:"unfinished"`
}

type GracefulDrainCoordinator struct {
	mu         sync.Mutex
	cfg        DrainConfig
	phase      string
	requests   map[string]bool
	order      []string
	background map[string]bool
	startedAt  time.Time
	drainAt    time.Time
	forceAt    time.Time
	unfinished []string
}

func NewGracefulDrainCoordinator(cfg DrainConfig) *GracefulDrainCoordinator {
	return &GracefulDrainCoordinator{cfg: cfg}
}

func (c *GracefulDrainCoordinator) Register(requestID string, now time.Time) error {
	return errNotImplemented
}

func (c *GracefulDrainCoordinator) Complete(requestID string, now time.Time) error {
	return errNotImplemented
}

func (c *GracefulDrainCoordinator) BeginDrain(now time.Time) error {
	return errNotImplemented
}

func (c *GracefulDrainCoordinator) Advance(now time.Time) (DrainState, error) {
	return DrainState{}, errNotImplemented
}

func (c *GracefulDrainCoordinator) State() DrainState {
	return DrainState{}
}

func (c *GracefulDrainCoordinator) Phase() string {
	return ""
}

func (c *GracefulDrainCoordinator) InFlight() int {
	return 0
}

func (c *GracefulDrainCoordinator) Unfinished() []string {
	return nil
}

func (c *GracefulDrainCoordinator) StartBackground(taskID string) error {
	return errNotImplemented
}

func (c *GracefulDrainCoordinator) FinishBackground(taskID string) error {
	return errNotImplemented
}

func (c *GracefulDrainCoordinator) PendingBackground() int {
	return 0
}

func (c *GracefulDrainCoordinator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *GracefulDrainCoordinator) Restore(data []byte) error {
	return errNotImplemented
}
