package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidClient     = errors.New("invalid client")
	ErrInvalidSubject    = errors.New("invalid subject")
	ErrInvalidRedirect   = errors.New("invalid redirect uri")
	ErrInvalidChallenge  = errors.New("invalid challenge")
	ErrUnsupportedMethod = errors.New("unsupported verifier method")
	ErrClientQuota       = errors.New("client unredeemed code quota exceeded")
	ErrCodeNotFound      = errors.New("authorization code not found")
	ErrCodeExpired       = errors.New("authorization code expired")
	ErrCodeRedeemed      = errors.New("authorization code already redeemed")
	ErrVerifierMismatch  = errors.New("code verifier mismatch")
	ErrClientMismatch    = errors.New("authorization code belongs to another client")
	ErrBadSnapshot       = errors.New("malformed snapshot payload")
)

const (
	MethodS256  = "S256"
	MethodPlain = "plain"
)

// VaultConfig carries the per-client unredeemed quota and the single code TTL.
type VaultConfig struct {
	MaxUnredeemedPerClient int
	CodeTTL                time.Duration
}

// Code is one issued authorization code together with its binding data.
type Code struct {
	ID          string
	ClientID    string
	Subject     string
	RedirectURI string
	Challenge   string
	Method      string
	IssuedAt    time.Time
	ExpiresAt   time.Time
	Redeemed    bool
}

// Grant is the token bundle released by a successful redemption.
type Grant struct {
	CodeID    string
	ClientID  string
	Subject   string
	Token     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// ClientStats summarises one client ledger.
type ClientStats struct {
	ClientID   string
	Unredeemed int
	Redeemed   int
	Revoked    int
}

type PkceCodeVault struct {
	cfg VaultConfig
}

func NewPkceCodeVault(cfg VaultConfig) *PkceCodeVault {
	return &PkceCodeVault{cfg: cfg}
}

func (v *PkceCodeVault) SetNow(now time.Time) {
}

func (v *PkceCodeVault) RegisterClient(clientID, subject string) error {
	return errNotImplemented
}

func (v *PkceCodeVault) Issue(clientID, redirectURI, challenge, method string) (Code, error) {
	return Code{}, errNotImplemented
}

func (v *PkceCodeVault) Redeem(codeID, clientID, verifier, redirectURI string) (Grant, error) {
	return Grant{}, errNotImplemented
}

func (v *PkceCodeVault) Lookup(codeID string) (Code, bool) {
	return Code{}, false
}

func (v *PkceCodeVault) RevokeCode(codeID string) error {
	return errNotImplemented
}

func (v *PkceCodeVault) RevokeBySubject(subject string) int {
	return 0
}

func (v *PkceCodeVault) Expire(now time.Time) int {
	return 0
}

func (v *PkceCodeVault) PendingCount(clientID string) int {
	return 0
}

func (v *PkceCodeVault) Stats(clientID string) (ClientStats, error) {
	return ClientStats{}, errNotImplemented
}

func (v *PkceCodeVault) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (v *PkceCodeVault) Restore(data []byte) error {
	return errNotImplemented
}
