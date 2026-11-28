package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidIssuer    = errors.New("invalid issuer")
	ErrInvalidPolicy    = errors.New("invalid issuer policy")
	ErrIssuerExists     = errors.New("issuer already registered")
	ErrIssuerQuota      = errors.New("issuer quota exceeded")
	ErrUnknownIssuer    = errors.New("issuer not registered")
	ErrUnknownKey       = errors.New("signing key not known for issuer")
	ErrInvalidAssertion = errors.New("invalid assertion")
	ErrBadSnapshot      = errors.New("malformed snapshot payload")
)

const (
	ReasonAccepted      = "accepted"
	ReasonExpired       = "expired"
	ReasonNotYetValid   = "not_yet_valid"
	ReasonWindowInvalid = "window_invalid"

	KeyActive  = "active"
	KeyGrace   = "grace"
	KeyRetired = "retired"
)

// ArbiterConfig sets the retired-key grace window and the issuer capacity.
type ArbiterConfig struct {
	GraceWindow time.Duration
	MaxIssuers  int
}

// IssuerPolicy is the per-issuer time policy.
type IssuerPolicy struct {
	MaxTTL         time.Duration
	ClockTolerance time.Duration
	MaxSkewStep    time.Duration
	MaxSamples     int
}

// Assertion is one federation login statement together with its receive time.
type Assertion struct {
	Issuer       string
	Subject      string
	KeyID        string
	IssuedAt     time.Time
	NotBefore    time.Time
	NotOnOrAfter time.Time
	ReceivedAt   time.Time
}

// Verdict is the time decision for one assertion.
type Verdict struct {
	Accepted           bool
	Reason             string
	EffectiveNotBefore time.Time
	EffectiveNotAfter  time.Time
}

// KeyGen describes one signing key generation of an issuer.
type KeyGen struct {
	KeyID     string
	NotBefore time.Time
	NotAfter  time.Time
	RetiredAt time.Time
	State     string
}

type AssertionTimeArbiter struct {
	cfg ArbiterConfig
}

func NewAssertionTimeArbiter(cfg ArbiterConfig) *AssertionTimeArbiter {
	return &AssertionTimeArbiter{cfg: cfg}
}

func (a *AssertionTimeArbiter) SetNow(now time.Time) {
}

func (a *AssertionTimeArbiter) RegisterIssuer(issuer string, policy IssuerPolicy) error {
	return errNotImplemented
}

func (a *AssertionTimeArbiter) Policy(issuer string) (IssuerPolicy, bool) {
	return IssuerPolicy{}, false
}

func (a *AssertionTimeArbiter) ObserveClock(issuer string, issuedAt time.Time) error {
	return errNotImplemented
}

func (a *AssertionTimeArbiter) Skew(issuer string) time.Duration {
	return 0
}

func (a *AssertionTimeArbiter) SampleCount(issuer string) int {
	return 0
}

func (a *AssertionTimeArbiter) RegisterKey(issuer, keyID string, notBefore, notAfter time.Time) error {
	return errNotImplemented
}

func (a *AssertionTimeArbiter) Admit(assertion Assertion) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (a *AssertionTimeArbiter) KeyState(issuer, keyID string, at time.Time) (KeyGen, error) {
	return KeyGen{}, errNotImplemented
}

func (a *AssertionTimeArbiter) RetireKey(issuer, keyID string, at time.Time) error {
	return errNotImplemented
}

func (a *AssertionTimeArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *AssertionTimeArbiter) Restore(data []byte) error {
	return errNotImplemented
}
