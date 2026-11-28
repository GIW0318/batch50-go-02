package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrPolicyIDRequired    = errors.New("policy id is required")
	ErrInvalidPolicy       = errors.New("invalid escalation policy")
	ErrPolicyLimit         = errors.New("policy limit reached")
	ErrLevelLimit          = errors.New("escalation level limit reached")
	ErrNoPolicy            = errors.New("no matching escalation policy")
	ErrFingerprintRequired = errors.New("alert fingerprint is required")
	ErrAlertNotFound       = errors.New("alert not found")
	ErrActiveLimit         = errors.New("active alert limit reached")
	ErrSilenceWindow       = errors.New("invalid silence window")
	ErrBadSnapshot         = errors.New("invalid evaluator snapshot")
)

// EvaluatorConfig carries policy, level, alert and silence limits.
type EvaluatorConfig struct {
	MaxPolicies int
	MaxLevels   int
	MaxActive   int
	MaxSilence  time.Duration
}

// Level is one escalation step with its acknowledgement timeout.
type Level struct {
	Name       string
	AckTimeout time.Duration
}

// Policy routes alerts by severity and labels into ordered levels.
type Policy struct {
	ID       string
	Severity string
	Labels   map[string]string
	Levels   []Level
}

// Alert is one reported alert instance.
type Alert struct {
	ID          string
	Fingerprint string
	Severity    string
	Labels      map[string]string
	ReportedAt  time.Time
}

// AlertState is the visible projection of one alert.
type AlertState struct {
	ID            string
	Fingerprint   string
	PolicyID      string
	Severity      string
	Level         int
	LevelName     string
	ReportedAt    time.Time
	LevelDeadline time.Time
	Acknowledged  bool
	Resolved      bool
	ReportCount   int
	Silenced      bool
}

// EscalationEvent is one level transition emitted by Tick.
type EscalationEvent struct {
	AlertID   string
	FromLevel int
	ToLevel   int
	At        time.Time
	Reason    string
}

// EscalationPolicyEvaluator routes alerts, tracks acknowledgement deadlines
// and advances escalation levels monotonically.
type EscalationPolicyEvaluator struct {
	cfg EvaluatorConfig
	mu  sync.Mutex
}

func NewEscalationPolicyEvaluator(cfg EvaluatorConfig) *EscalationPolicyEvaluator {
	return &EscalationPolicyEvaluator{cfg: cfg}
}

func (e *EscalationPolicyEvaluator) PutPolicy(p Policy) error {
	return errNotImplemented
}

func (e *EscalationPolicyEvaluator) Route(a Alert) (string, error) {
	return "", errNotImplemented
}

func (e *EscalationPolicyEvaluator) Report(a Alert) (AlertState, error) {
	return AlertState{}, errNotImplemented
}

func (e *EscalationPolicyEvaluator) Acknowledge(alertID string, at time.Time) error {
	return errNotImplemented
}

func (e *EscalationPolicyEvaluator) Resolve(alertID string, at time.Time) error {
	return errNotImplemented
}

func (e *EscalationPolicyEvaluator) Tick(now time.Time) ([]EscalationEvent, error) {
	return nil, errNotImplemented
}

func (e *EscalationPolicyEvaluator) Silence(policyID string, from, to time.Time) error {
	return errNotImplemented
}

func (e *EscalationPolicyEvaluator) State(alertID string) (AlertState, error) {
	return AlertState{}, errNotImplemented
}

func (e *EscalationPolicyEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (e *EscalationPolicyEvaluator) Restore(data []byte) error {
	return errNotImplemented
}
