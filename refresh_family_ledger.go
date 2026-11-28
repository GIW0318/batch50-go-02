package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankSubject  = errors.New("subject is required")
	ErrFamilyLimit   = errors.New("family limit reached for subject")
	ErrTokenUnknown  = errors.New("unknown family or token")
	ErrTokenExpired  = errors.New("refresh token expired")
	ErrReuseDetected = errors.New("refresh token reuse detected")
	ErrFamilyRevoked = errors.New("refresh token family revoked")
	ErrBadSnapshot   = errors.New("invalid family ledger snapshot")
)

// FamilyConfig carries the hard caps of the ledger.
type FamilyConfig struct {
	MaxFamiliesPerSubject  int
	MaxLiveTokensPerFamily int
	GraceWindow            time.Duration
	TokenTTL               time.Duration
}

// Token is a refresh token bound to one family generation.
type Token struct {
	Family     string
	Value      string
	Subject    string
	Generation int
	IssuedAt   time.Time
	ExpiresAt  time.Time
}

// FamilyStat is the read model of one family.
type FamilyStat struct {
	Family     string
	Subject    string
	Generation int
	Live       int
	Issued     int
	Revoked    bool
	Reused     bool
}

// RefreshFamilyLedger keeps refresh token families per subject.
type RefreshFamilyLedger struct {
	cfg FamilyConfig
	mu  sync.Mutex
	now time.Time
}

func NewRefreshFamilyLedger(cfg FamilyConfig) *RefreshFamilyLedger {
	return &RefreshFamilyLedger{cfg: cfg}
}

func (l *RefreshFamilyLedger) SetNow(now time.Time) {
	l.now = now
}

func (l *RefreshFamilyLedger) Issue(subject string) (Token, error) {
	return Token{}, errNotImplemented
}

func (l *RefreshFamilyLedger) Rotate(family, token string) (Token, error) {
	return Token{}, errNotImplemented
}

func (l *RefreshFamilyLedger) RevokeFamily(family string) int {
	return 0
}

func (l *RefreshFamilyLedger) DetectReuse(family, token string) bool {
	return false
}

func (l *RefreshFamilyLedger) GC(now time.Time) int {
	return 0
}

func (l *RefreshFamilyLedger) Stats(family string) FamilyStat {
	return FamilyStat{}
}

func (l *RefreshFamilyLedger) ActiveFamilyCount(subject string) int {
	return 0
}

func (l *RefreshFamilyLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *RefreshFamilyLedger) Restore(data []byte) error {
	return errNotImplemented
}
