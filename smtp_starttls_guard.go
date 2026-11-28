package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	TlsStatePlaintext   = "plaintext"
	TlsStateUpgraded    = "upgraded"
	TlsStateUnavailable = "unavailable"
)

var (
	ErrInvalidConfig     = errors.New("invalid guard config")
	ErrBlankSessionID    = errors.New("session id is required")
	ErrBlankHost         = errors.New("helo host is required")
	ErrSessionNotFound   = errors.New("session not found")
	ErrSessionClosed     = errors.New("session already closed")
	ErrSessionLimit      = errors.New("session limit reached")
	ErrCommandLimit      = errors.New("command limit reached")
	ErrNoEhlo            = errors.New("ehlo required before this command")
	ErrNoStartTlsOffer   = errors.New("starttls not offered by peer")
	ErrAlreadyUpgraded   = errors.New("session already upgraded")
	ErrCertChainInvalid  = errors.New("certificate chain not trusted")
	ErrCertHostMismatch  = errors.New("certificate host name mismatch")
	ErrBadCertBlob       = errors.New("malformed certificate material")
	ErrTlsRequired       = errors.New("starttls required before auth")
	ErrCapabilityMissing = errors.New("capability not offered")
	ErrAuthFailed        = errors.New("authentication failed")
	ErrAlreadyAuthed     = errors.New("session already authenticated")
	ErrAuthRequired      = errors.New("authentication required before relay")
	ErrBlankSender       = errors.New("sender is required")
	ErrBadRecipient      = errors.New("recipient rejected")
	ErrRecipientLimit    = errors.New("recipient limit reached")
	ErrBadSnapshot       = errors.New("invalid session snapshot")
)

// Config carries the relay admission limits and the trusted issuer names.
type Config struct {
	RequireStartTls         bool
	RefusePlaintextFallback bool
	MaxSessions             int
	MaxCommandsPerSession   int
	MaxRecipientsPerMessage int
	TrustedIssuers          []string
	Users                   map[string]string
}

// CertLink is one line of certificate material in chain order.
type CertLink struct {
	Subject string   `json:"subject"`
	Issuer  string   `json:"issuer"`
	Hosts   []string `json:"hosts"`
}

// SessionState is the observable state of one SMTP session.
type SessionState struct {
	ID            string   `json:"id"`
	HeloHost      string   `json:"helo_host"`
	Capabilities  []string `json:"capabilities"`
	TlsState      string   `json:"tls_state"`
	User          string   `json:"user"`
	Authenticated bool     `json:"authenticated"`
	Commands      int      `json:"commands"`
	Recipients    int      `json:"recipients"`
	Messages      int      `json:"messages"`
	Closed        bool     `json:"closed"`
}

// Stats is the guard wide counter set.
type Stats struct {
	ActiveSessions int `json:"active_sessions"`
	TotalSessions  int `json:"total_sessions"`
	Commands       int `json:"commands"`
	Upgraded       int `json:"upgraded"`
	Rejected       int `json:"rejected"`
	Messages       int `json:"messages"`
	Recipients     int `json:"recipients"`
}

// SmtpStartTlsGuard decides whether a session may upgrade, authenticate and relay.
type SmtpStartTlsGuard struct {
	mu       sync.Mutex
	cfg      Config
	sessions map[string]*SessionState
	totals   Stats
}

// NewSmtpStartTlsGuard returns an empty guard bound to cfg.
func NewSmtpStartTlsGuard(cfg Config) *SmtpStartTlsGuard {
	return &SmtpStartTlsGuard{cfg: cfg}
}

// Validate reports whether the limits and trusted issuers are usable.
func (c Config) Validate() error {
	return errNotImplemented
}

// ParseCertChain parses the pipe separated certificate material.
func ParseCertChain(data []byte) ([]CertLink, error) {
	return nil, errNotImplemented
}

// Ehlo records the peer name and its announced capabilities.
func (g *SmtpStartTlsGuard) Ehlo(sessionID, host string, caps []string) error {
	return errNotImplemented
}

// StartTls upgrades a session after certificate chain and host checks.
func (g *SmtpStartTlsGuard) StartTls(sessionID string, cert []byte) error {
	return errNotImplemented
}

// Auth authenticates an account on an upgraded session.
func (g *SmtpStartTlsGuard) Auth(sessionID, user, pass string) error {
	return errNotImplemented
}

// Relay admits one message for the given sender and recipients.
func (g *SmtpStartTlsGuard) Relay(sessionID, from string, rcpt []string) error {
	return errNotImplemented
}

// Close closes a session; repeated close is idempotent.
func (g *SmtpStartTlsGuard) Close(sessionID string) error {
	return errNotImplemented
}

// Session returns a copy of the session state.
func (g *SmtpStartTlsGuard) Session(sessionID string) (SessionState, bool) {
	return SessionState{}, false
}

// Snapshot serialises sessions and counters.
func (g *SmtpStartTlsGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces sessions and counters from a snapshot.
func (g *SmtpStartTlsGuard) Restore(data []byte) error {
	return errNotImplemented
}

// Stats returns the guard wide counters.
func (g *SmtpStartTlsGuard) Stats() Stats {
	return Stats{}
}
