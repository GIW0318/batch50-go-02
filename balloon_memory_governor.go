package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidLimit      = errors.New("invalid memory limit")
	ErrTargetOutOfRange  = errors.New("balloon target out of range")
	ErrReservedFloor     = errors.New("target would fall below the reserved floor")
	ErrBadPageCount      = errors.New("page count must be positive")
	ErrBadAck            = errors.New("invalid acknowledgement")
	ErrStaleGeneration   = errors.New("acknowledgement refers to an expired generation")
	ErrBadPolicy         = errors.New("invalid balloon policy")
	ErrInvalidNeed       = errors.New("reclaim need must be positive")
	ErrOversubLimit      = errors.New("oversubscription ratio exceeds the policy cap")
	ErrGuestUnresponsive = errors.New("guest did not acknowledge balloon deflation")
	ErrBadSnapshot       = errors.New("invalid balloon snapshot")
)

type Policy struct {
	PageSize        int           `json:"page_size"`
	MaxOversubRatio float64       `json:"max_oversub_ratio"`
	MaxUnacked      int           `json:"max_unacked"`
	AckTimeout      time.Duration `json:"ack_timeout"`
	HistoryLimit    int           `json:"history_limit"`
}

type Ack struct {
	Gen       int `json:"gen"`
	Requested int `json:"requested"`
	Accepted  int `json:"accepted"`
	Target    int `json:"target"`
	Actual    int `json:"actual"`
	Pending   int `json:"pending"`
}

type Usage struct {
	Total          int   `json:"total"`
	Reserved       int   `json:"reserved"`
	Target         int   `json:"target"`
	Actual         int   `json:"actual"`
	Pending        int   `json:"pending"`
	Reclaimed      int   `json:"reclaimed"`
	Gen            int   `json:"gen"`
	Unacked        int   `json:"unacked"`
	Uncooperative  bool  `json:"uncooperative"`
	AvailableBytes int64 `json:"available_bytes"`
	ReclaimedBytes int64 `json:"reclaimed_bytes"`
}

type Plan struct {
	Need           int   `json:"need"`
	Granted        int   `json:"granted"`
	Deficit        int   `json:"deficit"`
	Steps          []int `json:"steps"`
	Oversubscribed bool  `json:"oversubscribed"`
}

type Observation struct {
	Gen      int       `json:"gen"`
	Freed    int       `json:"freed"`
	Credited int       `json:"credited"`
	At       time.Time `json:"at"`
}

type BalloonMemoryGovernor struct {
	mu              sync.Mutex
	policy          Policy
	now             time.Time
	total           int
	reserved        int
	target          int
	actual          int
	pending         int
	reclaimed       int
	gen             int
	unacked         int
	uncooperative   bool
	lastAckedTarget int
	lastAckAt       time.Time
	history         []Observation
}

func NewBalloonMemoryGovernor(policy Policy) *BalloonMemoryGovernor {
	return &BalloonMemoryGovernor{policy: policy}
}

func (g *BalloonMemoryGovernor) SetNow(now time.Time) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) SetLimit(total, reserved int) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) SetTarget(target int) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) Inflate(pages int) (Ack, error) {
	return Ack{}, errNotImplemented
}

func (g *BalloonMemoryGovernor) Deflate(pages int) (Ack, error) {
	return Ack{}, errNotImplemented
}

func (g *BalloonMemoryGovernor) Ack(gen int, freed int) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) Usage() Usage {
	return Usage{}
}

func (g *BalloonMemoryGovernor) Reclaim(need int) (Plan, error) {
	return Plan{}, errNotImplemented
}

func (g *BalloonMemoryGovernor) SetPolicy(p Policy) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) Watchdog(now time.Time) error {
	return errNotImplemented
}

func (g *BalloonMemoryGovernor) History() []Observation {
	return nil
}

func (g *BalloonMemoryGovernor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *BalloonMemoryGovernor) Restore(data []byte) error {
	return errNotImplemented
}
