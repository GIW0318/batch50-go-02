package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankIdentifier  = errors.New("identifier is required")
	ErrInvalidFOV       = errors.New("field of view out of range")
	ErrInvalidStealth   = errors.New("stealth factor out of range")
	ErrInvalidOcclusion = errors.New("occlusion factor out of range")
	ErrInvalidLoudness  = errors.New("noise loudness out of range")
	ErrObserverExists   = errors.New("observer already registered")
	ErrTargetExists     = errors.New("target already registered")
	ErrObserverLimit    = errors.New("observer limit reached")
	ErrTargetLimit      = errors.New("target limit reached")
	ErrUnknownEntity    = errors.New("entity not registered")
	ErrBadDelta         = errors.New("frame delta must be positive")
	ErrBadSnapshot      = errors.New("invalid perception snapshot")
)

type Vec3 struct {
	X float64
	Y float64
	Z float64
}

type Tier int

const (
	TierCalm Tier = iota
	TierSuspicious
	TierAlerted
)

type PerceptionConfig struct {
	ViewRange             float64
	PairsPerTick          int
	MaxObservers          int
	MaxTargetsPerObserver int
	MaxAlerts             int
	SuspiciousThreshold   float64
	AlertThreshold        float64
	DowngradeMargin       float64
	DecayRate             float64
}

type Alert struct {
	ObserverID string
	TargetID   string
	Tier       Tier
	Visibility float64
}

type observerState struct {
	pos    Vec3
	facing float64
	fov    float64
}

type targetState struct {
	pos     Vec3
	stealth float64
}

type StealthPerceptionTracker struct {
	mu         sync.Mutex
	cfg        PerceptionConfig
	observers  map[string]observerState
	targets    map[string]targetState
	visibility map[string]float64
	occlusion  map[string]float64
	noise      map[string]float64
	queue      []string
	tiers      map[string]Tier
	alerts     []Alert
	alerted    map[string]bool
}

func NewStealthPerceptionTracker(cfg PerceptionConfig) *StealthPerceptionTracker {
	return &StealthPerceptionTracker{cfg: cfg}
}

func (p *StealthPerceptionTracker) AddObserver(id string, pos Vec3, facing, fov float64) error {
	return errNotImplemented
}

func (p *StealthPerceptionTracker) AddTarget(id string, pos Vec3, stealth float64) error {
	return errNotImplemented
}

func (p *StealthPerceptionTracker) Move(id string, pos Vec3) error {
	return errNotImplemented
}

func (p *StealthPerceptionTracker) EmitNoise(targetID string, loudness float64) error {
	return errNotImplemented
}

func (p *StealthPerceptionTracker) SetOcclusion(observerID, targetID string, factor float64) error {
	return errNotImplemented
}

func (p *StealthPerceptionTracker) Tick(dt float64) ([]Alert, error) {
	return nil, errNotImplemented
}

func (p *StealthPerceptionTracker) Visibility(observerID, targetID string) float64 {
	return 0
}

func (p *StealthPerceptionTracker) Tier(observerID string) Tier {
	return TierCalm
}

func (p *StealthPerceptionTracker) VisibleTargets(observerID string) []string {
	return nil
}

func (p *StealthPerceptionTracker) Alerts() []Alert {
	return nil
}

func (p *StealthPerceptionTracker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *StealthPerceptionTracker) Restore(data []byte) error {
	return errNotImplemented
}
