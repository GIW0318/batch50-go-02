package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

var (
	ErrBlankKind    = errors.New("token kind is required")
	ErrBlankScope   = errors.New("token scope is required")
	ErrBlankSource  = errors.New("access source is required")
	ErrTokenLimit   = errors.New("token limit reached")
	ErrScopeLimit   = errors.New("scope token limit reached")
	ErrUnknownToken = errors.New("token not found")
	ErrBadSnapshot  = errors.New("invalid ledger snapshot")
)

type LedgerConfig struct {
	MaxTokens         int
	MaxTokensPerScope int
	EventBuffer       int
}

type Token struct {
	ID          string
	Kind        string
	Scope       string
	Fingerprint string
	Retired     bool
	PlantedAt   time.Time
	ExpiresAt   time.Time
}

type Access struct {
	Source      string
	Fingerprint string
	Method      string
	At          time.Time
}

type Hit struct {
	TokenID     string
	Fingerprint string
	Source      string
	Severity    string
	Suppressed  bool
	Count       int
	FirstAt     time.Time
	LastAt      time.Time
}

type Coverage struct {
	Tokens   int
	Active   int
	Retired  int
	Buffered int
}

type Stats struct {
	Hits       int
	Suppressed int
	Dropped    int
}

type HoneytokenAccessLedger struct {
	cfg LedgerConfig
}

func NewHoneytokenAccessLedger(cfg LedgerConfig) *HoneytokenAccessLedger {
	return &HoneytokenAccessLedger{cfg: cfg}
}

func (l *HoneytokenAccessLedger) Plant(kind, scope string) (Token, error) {
	return Token{}, errNotImplemented
}

func (l *HoneytokenAccessLedger) Retire(tokenID string) error {
	return errNotImplemented
}

func (l *HoneytokenAccessLedger) Active(tokenID string) bool {
	return false
}

func (l *HoneytokenAccessLedger) Observe(ev Access) (Hit, bool) {
	return Hit{}, false
}

func (l *HoneytokenAccessLedger) Suppress(source string) error {
	return errNotImplemented
}

func (l *HoneytokenAccessLedger) IsSuppressed(source string) bool {
	return false
}

func (l *HoneytokenAccessLedger) Correlate(tokenID string, window time.Duration) []Hit {
	return nil
}

func (l *HoneytokenAccessLedger) Alerts() int {
	return 0
}

func (l *HoneytokenAccessLedger) Coverage() Coverage {
	return Coverage{}
}

func (l *HoneytokenAccessLedger) Stats() Stats {
	return Stats{}
}

func (l *HoneytokenAccessLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *HoneytokenAccessLedger) Restore(data []byte) error {
	return errNotImplemented
}
