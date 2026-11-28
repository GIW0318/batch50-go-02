package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// 移动状态。
const (
	MoveWalk    = "walk"
	MoveClimb   = "climb"
	MoveVehicle = "vehicle"
	MoveAir     = "air"
)

// 违规代码。
const (
	ViolationOverspeed = "overspeed"
	ViolationAirborne  = "airborne"
	ViolationBlocked   = "blocked"
)

var (
	ErrInvalidSample   = errors.New("invalid movement sample")
	ErrUnknownPlayer   = errors.New("unknown player")
	ErrBelowThreshold  = errors.New("score below isolation threshold")
	ErrAlreadyIsolated = errors.New("player already isolated")
	ErrIsolateLimit    = errors.New("isolate limit reached")
	ErrNotIsolated     = errors.New("player not isolated")
	ErrBadSnapshot     = errors.New("invalid audit snapshot")
)

type Sample struct {
	Player   string    `json:"player"`
	Seq      int64     `json:"seq"`
	At       time.Time `json:"at"`
	X        float64   `json:"x"`
	Y        float64   `json:"y"`
	Z        float64   `json:"z"`
	Grounded bool      `json:"grounded"`
	State    string    `json:"state"`
}

type AuditConfig struct {
	MaxSpeed            float64       `json:"max_speed"`
	MaxVerticalSpeed    float64       `json:"max_vertical_speed"`
	MaxSamplesPerPlayer int           `json:"max_samples_per_player"`
	MaxIsolated         int           `json:"max_isolated"`
	RollbackWindow      time.Duration `json:"rollback_window"`
	SpeedPoints         int           `json:"speed_points"`
	AirbornePoints      int           `json:"airborne_points"`
	BlockedPoints       int           `json:"blocked_points"`
	DecayInterval       time.Duration `json:"decay_interval"`
	DecayPoints         int           `json:"decay_points"`
	IsolateThreshold    int           `json:"isolate_threshold"`
	BlockedCells        []string      `json:"blocked_cells"`
}

type Violation struct {
	Player string    `json:"player"`
	Seq    int64     `json:"seq"`
	Code   string    `json:"code"`
	Points int       `json:"points"`
	At     time.Time `json:"at"`
}

type PlayerState struct {
	Player   string    `json:"player"`
	Score    int       `json:"score"`
	Isolated bool      `json:"isolated"`
	Samples  int       `json:"samples"`
	LastSeq  int64     `json:"last_seq"`
	LastAt   time.Time `json:"last_at"`
}

type playerRecord struct {
	player     string
	samples    []Sample
	score      int
	isolated   bool
	firstAt    time.Time
	lastAt     time.Time
	lastSeq    int64
	violations []Violation
	decayed    int
}

type MovementIntegrityAuditor struct {
	mu      sync.Mutex
	cfg     AuditConfig
	now     time.Time
	players map[string]*playerRecord
	order   []string
}

func NewMovementIntegrityAuditor(cfg AuditConfig) *MovementIntegrityAuditor {
	return &MovementIntegrityAuditor{cfg: cfg}
}

func (a *MovementIntegrityAuditor) SetNow(now time.Time) {
	a.now = now
}

func (a *MovementIntegrityAuditor) Ingest(sample Sample) error {
	return errNotImplemented
}

func (a *MovementIntegrityAuditor) Score(player string) int {
	return 0
}

func (a *MovementIntegrityAuditor) State(player string) (PlayerState, bool) {
	return PlayerState{}, false
}

func (a *MovementIntegrityAuditor) Violations(player string) []Violation {
	return nil
}

func (a *MovementIntegrityAuditor) Window(player string, from, to time.Time) []Sample {
	return nil
}

func (a *MovementIntegrityAuditor) Isolate(player string) error {
	return errNotImplemented
}

func (a *MovementIntegrityAuditor) Release(player string) error {
	return errNotImplemented
}

func (a *MovementIntegrityAuditor) Decay(now time.Time) int {
	return 0
}

func (a *MovementIntegrityAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *MovementIntegrityAuditor) Restore(data []byte) error {
	return errNotImplemented
}
