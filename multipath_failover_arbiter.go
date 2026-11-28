package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	PathActive  = "active"
	PathStandby = "standby"
	PathFailed  = "failed"
	PathProbing = "probing"
)

const (
	IOInFlight  = "in_flight"
	IORequeued  = "requeued"
	IOCompleted = "completed"
	IOFailed    = "failed"
)

var (
	ErrInvalidPath     = errors.New("path id and group are required")
	ErrInvalidPriority = errors.New("path priority must not be negative")
	ErrPathExists      = errors.New("path already registered")
	ErrPathLimit       = errors.New("path limit reached")
	ErrBadIO           = errors.New("invalid io request")
	ErrDuplicateIO     = errors.New("io is already in flight")
	ErrInFlightLimit   = errors.New("in-flight io limit reached")
	ErrNoPath          = errors.New("no healthy path available")
	ErrUnknownIO       = errors.New("io not found")
	ErrIOCompleted     = errors.New("io already completed")
	ErrRetryExhausted  = errors.New("io retry budget exhausted")
	ErrUnknownPath     = errors.New("path not found")
	ErrPathHealthy     = errors.New("path is not failed")
	ErrNotProbing      = errors.New("path is not probing")
	ErrBadPolicy       = errors.New("invalid multipath policy")
	ErrBadSnapshot     = errors.New("invalid multipath snapshot")
)

type Policy struct {
	MaxInFlight   int           `json:"max_in_flight"`
	MaxRetries    int           `json:"max_retries"`
	FailbackDelay time.Duration `json:"failback_delay"`
	MaxPaths      int           `json:"max_paths"`
}

type Path struct {
	ID       string `json:"id"`
	Group    string `json:"group"`
	Priority int    `json:"priority"`
	State    string `json:"state"`
}

type IO struct {
	ID       string `json:"io_id"`
	LBA      int64  `json:"lba"`
	Length   int64  `json:"length"`
	PathID   string `json:"path_id"`
	Attempts int    `json:"attempts"`
	State    string `json:"state"`
}

type Stats struct {
	Paths         int    `json:"paths"`
	InFlight      int    `json:"in_flight"`
	Completed     int    `json:"completed"`
	Failed        int    `json:"failed"`
	Retries       int    `json:"retries"`
	Failovers     int    `json:"failovers"`
	GroupSwitches int    `json:"group_switches"`
	ActiveGroup   string `json:"active_group"`
	ActivePath    string `json:"active_path"`
}

type MultipathFailoverArbiter struct {
	mu          sync.Mutex
	policy      Policy
	now         time.Time
	paths       map[string]Path
	order       []string
	reinstateAt map[string]time.Time
	probeOK     map[string]bool
	activeGroup string
	activePath  string
	inFlight    map[string]IO
	completed   map[string]bool
	failed      map[string]bool
	stats       Stats
}

func NewMultipathFailoverArbiter(policy Policy) *MultipathFailoverArbiter {
	return &MultipathFailoverArbiter{
		policy:      policy,
		paths:       map[string]Path{},
		reinstateAt: map[string]time.Time{},
		probeOK:     map[string]bool{},
		inFlight:    map[string]IO{},
		completed:   map[string]bool{},
		failed:      map[string]bool{},
	}
}

func (m *MultipathFailoverArbiter) SetNow(now time.Time) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) AddPath(id, group string, priority int) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Submit(ioID string, lba, length int64) (Path, error) {
	return Path{}, errNotImplemented
}

func (m *MultipathFailoverArbiter) Complete(ioID string, ok bool) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Fail(path string, reason string) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Reinstate(path string) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Probe(path string, at time.Time) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Failover(now time.Time) (Path, error) {
	return Path{}, errNotImplemented
}

func (m *MultipathFailoverArbiter) InFlight() []IO {
	return nil
}

func (m *MultipathFailoverArbiter) SetPolicy(p Policy) error {
	return errNotImplemented
}

func (m *MultipathFailoverArbiter) Stats() Stats {
	return Stats{}
}

func (m *MultipathFailoverArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (m *MultipathFailoverArbiter) Restore(data []byte) error {
	return errNotImplemented
}
