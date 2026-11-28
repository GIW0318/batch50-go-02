package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidClient    = errors.New("invalid client")
	ErrInvalidScope     = errors.New("invalid scope")
	ErrInvalidSubject   = errors.New("invalid subject")
	ErrDeviceNotFound   = errors.New("device code not found")
	ErrUserCodeInvalid  = errors.New("invalid user code format")
	ErrUserCodeNotFound = errors.New("user code not found")
	ErrFlowDecided      = errors.New("device flow already decided")
	ErrClientQuota      = errors.New("client pending device code quota exceeded")
	ErrReasonRequired   = errors.New("denial reason required")
	ErrBadSnapshot      = errors.New("malformed snapshot payload")
)

// UserCodeAlphabet omits the characters that are easy to confuse when a code
// is read off a screen: I, L, O, 0 and 1 are not part of it.
const UserCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

const (
	GrantPending  = "pending"
	GrantApproved = "approved"
	GrantConsumed = "consumed"
	GrantDenied   = "denied"
	GrantExpired  = "expired"

	PollPending  = "pending"
	PollSlowDown = "slow_down"
)

type GovernorConfig struct {
	DefaultInterval     time.Duration
	MaxPendingPerClient int
	DeviceCodeTTL       time.Duration
	UserCodeLength      int
}

type DeviceGrant struct {
	DeviceCode string
	UserCode   string
	ClientID   string
	Scope      string
	Status     string
	Interval   time.Duration
	IssuedAt   time.Time
	ExpiresAt  time.Time
}

type PollResult struct {
	Status   string
	Token    string
	Interval time.Duration
	Reason   string
}

type FlowStats struct {
	ClientID string
	Pending  int
	Approved int
	Consumed int
	Denied   int
}

type DeviceCodeFlowGovernor struct {
	cfg GovernorConfig
}

func NewDeviceCodeFlowGovernor(cfg GovernorConfig) *DeviceCodeFlowGovernor {
	return &DeviceCodeFlowGovernor{cfg: cfg}
}

func (g *DeviceCodeFlowGovernor) Begin(clientID, scope string) (DeviceGrant, error) {
	return DeviceGrant{}, errNotImplemented
}

func (g *DeviceCodeFlowGovernor) NormalizeUserCode(raw string) (string, error) {
	return "", errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Poll(deviceCode string) (PollResult, error) {
	return PollResult{}, errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Approve(userCode, subject string) error {
	return errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Deny(userCode, reason string) error {
	return errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Lookup(deviceCode string) (DeviceGrant, bool) {
	return DeviceGrant{}, false
}

func (g *DeviceCodeFlowGovernor) PendingCount(clientID string) int {
	return 0
}

func (g *DeviceCodeFlowGovernor) Stats(clientID string) (FlowStats, error) {
	return FlowStats{}, errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Expire(now time.Time) int {
	return 0
}

func (g *DeviceCodeFlowGovernor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *DeviceCodeFlowGovernor) Restore(data []byte) error {
	return errNotImplemented
}
