package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	DrainPhaseAccepting = "accepting"
	DrainPhaseDraining  = "draining"
	DrainPhaseForced    = "forced"
	DrainPhaseStopped   = "stopped"

	drainSnapshotVersion = 1
)

var drainSnapshotFields = []string{
	"version",
	"phase",
	"in_flight",
	"background",
	"started_at",
	"drain_deadline",
	"force_deadline",
	"requests",
	"background_tasks",
	"unfinished",
}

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

type drainSnapshot struct {
	Version         int       `json:"version"`
	Phase           string    `json:"phase"`
	InFlight        int       `json:"in_flight"`
	Background      int       `json:"background"`
	StartedAt       time.Time `json:"started_at"`
	DrainDeadline   time.Time `json:"drain_deadline"`
	ForceDeadline   time.Time `json:"force_deadline"`
	Requests        []string  `json:"requests"`
	BackgroundTasks []string  `json:"background_tasks"`
	Unfinished      []string  `json:"unfinished"`
}

func NewGracefulDrainCoordinator(cfg DrainConfig) *GracefulDrainCoordinator {
	return &GracefulDrainCoordinator{
		cfg:        cfg,
		phase:      DrainPhaseAccepting,
		requests:   make(map[string]bool),
		background: make(map[string]bool),
		unfinished: []string{},
	}
}

func (c *GracefulDrainCoordinator) Register(requestID string, now time.Time) error {
	if strings.TrimSpace(requestID) == "" {
		return ErrBlankRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.phase != DrainPhaseAccepting {
		return ErrDraining
	}
	if c.requests[requestID] {
		return ErrDuplicateRequest
	}
	if len(c.requests) >= c.cfg.MaxInflight {
		return ErrInflightLimit
	}

	c.requests[requestID] = true
	c.order = append(c.order, requestID)
	return nil
}

func (c *GracefulDrainCoordinator) Complete(requestID string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.requests[requestID] {
		return ErrUnknownRequest
	}

	delete(c.requests, requestID)
	c.removeOrderLocked(requestID)
	if c.phase == DrainPhaseForced {
		c.unfinished = removeString(c.unfinished, requestID)
	}
	return nil
}

func (c *GracefulDrainCoordinator) BeginDrain(now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.phase != DrainPhaseAccepting {
		return nil
	}

	c.phase = DrainPhaseDraining
	c.startedAt = now
	c.drainAt = now.Add(c.cfg.GracePeriod)
	c.forceAt = c.drainAt.Add(c.cfg.ForcePeriod)
	return nil
}

func (c *GracefulDrainCoordinator) Advance(now time.Time) (DrainState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.phase {
	case DrainPhaseDraining:
		if !now.Before(c.drainAt) {
			active := c.activeUnfinishedLocked()
			if len(active) == 0 {
				c.phase = DrainPhaseStopped
				c.unfinished = active
			} else if !now.Before(c.forceAt) {
				c.phase = DrainPhaseStopped
				c.unfinished = active
			} else {
				c.phase = DrainPhaseForced
				c.unfinished = active
			}
		}
	case DrainPhaseForced:
		active := c.activeUnfinishedLocked()
		if !now.Before(c.forceAt) {
			c.phase = DrainPhaseStopped
		}
		c.unfinished = active
	}

	return c.stateLocked(), nil
}

func (c *GracefulDrainCoordinator) State() DrainState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked()
}

func (c *GracefulDrainCoordinator) Phase() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase
}

func (c *GracefulDrainCoordinator) InFlight() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.requests)
}

func (c *GracefulDrainCoordinator) Unfinished() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneStrings(c.unfinished)
}

func (c *GracefulDrainCoordinator) StartBackground(taskID string) error {
	if strings.TrimSpace(taskID) == "" {
		return ErrBlankTask
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.phase != DrainPhaseAccepting {
		return ErrBackgroundBlocked
	}
	if c.background[taskID] {
		return ErrDuplicateTask
	}
	if len(c.background) >= c.cfg.MaxBackgroundTasks {
		return ErrBackgroundLimit
	}

	c.background[taskID] = true
	return nil
}

func (c *GracefulDrainCoordinator) FinishBackground(taskID string) error {
	if strings.TrimSpace(taskID) == "" {
		return ErrBlankTask
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.background[taskID] {
		return ErrUnknownTask
	}

	delete(c.background, taskID)
	return nil
}

func (c *GracefulDrainCoordinator) PendingBackground() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.background)
}

func (c *GracefulDrainCoordinator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	backgroundTasks := make([]string, 0, len(c.background))
	for taskID := range c.background {
		backgroundTasks = append(backgroundTasks, taskID)
	}
	sort.Strings(backgroundTasks)

	snapshot := drainSnapshot{
		Version:         drainSnapshotVersion,
		Phase:           c.phase,
		InFlight:        len(c.requests),
		Background:      len(c.background),
		StartedAt:       c.startedAt,
		DrainDeadline:   c.drainAt,
		ForceDeadline:   c.forceAt,
		Requests:        cloneStrings(c.order),
		BackgroundTasks: backgroundTasks,
		Unfinished:      cloneStrings(c.unfinished),
	}
	return json.Marshal(snapshot)
}

func (c *GracefulDrainCoordinator) Restore(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return ErrBadSnapshot
	}
	for _, field := range drainSnapshotFields {
		if _, ok := fields[field]; !ok {
			return ErrBadSnapshot
		}
	}

	var snapshot drainSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	requests := make(map[string]bool, len(snapshot.Requests))
	for _, requestID := range snapshot.Requests {
		requests[requestID] = true
	}
	background := make(map[string]bool, len(snapshot.BackgroundTasks))
	for _, taskID := range snapshot.BackgroundTasks {
		background[taskID] = true
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.phase = snapshot.Phase
	c.requests = requests
	c.order = cloneStrings(snapshot.Requests)
	c.background = background
	c.startedAt = snapshot.StartedAt
	c.drainAt = snapshot.DrainDeadline
	c.forceAt = snapshot.ForceDeadline
	c.unfinished = cloneStrings(snapshot.Unfinished)
	return nil
}

func (c *GracefulDrainCoordinator) stateLocked() DrainState {
	return DrainState{
		Phase:         c.phase,
		InFlight:      len(c.requests),
		Background:    len(c.background),
		StartedAt:     c.startedAt,
		DrainDeadline: c.drainAt,
		ForceDeadline: c.forceAt,
		Unfinished:    cloneStrings(c.unfinished),
	}
}

func (c *GracefulDrainCoordinator) activeUnfinishedLocked() []string {
	unfinished := make([]string, 0, len(c.requests))
	for _, requestID := range c.order {
		if c.requests[requestID] {
			unfinished = append(unfinished, requestID)
		}
	}
	return unfinished
}

func (c *GracefulDrainCoordinator) removeOrderLocked(requestID string) {
	for i, id := range c.order {
		if id == requestID {
			copy(c.order[i:], c.order[i+1:])
			c.order = c.order[:len(c.order)-1]
			return
		}
	}
}

func validateSnapshot(snapshot drainSnapshot) error {
	if snapshot.Version != drainSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Phase != DrainPhaseAccepting &&
		snapshot.Phase != DrainPhaseDraining &&
		snapshot.Phase != DrainPhaseForced &&
		snapshot.Phase != DrainPhaseStopped {
		return ErrBadSnapshot
	}
	if snapshot.InFlight != len(snapshot.Requests) || snapshot.Background != len(snapshot.BackgroundTasks) {
		return ErrBadSnapshot
	}
	if snapshot.InFlight < 0 || snapshot.Background < 0 {
		return ErrBadSnapshot
	}
	if hasBlankOrDuplicate(snapshot.Requests) || hasBlankOrDuplicate(snapshot.BackgroundTasks) || hasBlankOrDuplicate(snapshot.Unfinished) {
		return ErrBadSnapshot
	}
	if snapshot.DrainDeadline.Before(snapshot.StartedAt) || snapshot.ForceDeadline.Before(snapshot.DrainDeadline) {
		return ErrBadSnapshot
	}

	switch snapshot.Phase {
	case DrainPhaseAccepting:
		if len(snapshot.Unfinished) != 0 {
			return ErrBadSnapshot
		}
	case DrainPhaseDraining:
		if len(snapshot.Unfinished) != 0 {
			return ErrBadSnapshot
		}
	case DrainPhaseForced:
		if !sameStringSet(snapshot.Requests, snapshot.Unfinished) {
			return ErrBadSnapshot
		}
	}

	return nil
}

func hasBlankOrDuplicate(ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return true
		}
		seen[id] = true
	}
	return false
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	set := make(map[string]bool, len(left))
	for _, id := range left {
		set[id] = true
	}
	for _, id := range right {
		if !set[id] {
			return false
		}
	}
	return true
}

func removeString(values []string, target string) []string {
	for i, value := range values {
		if value == target {
			copy(values[i:], values[i+1:])
			return values[:len(values)-1]
		}
	}
	return values
}

func cloneStrings(values []string) []string {
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}
