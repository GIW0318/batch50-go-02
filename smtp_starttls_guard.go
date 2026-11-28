package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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
	return &SmtpStartTlsGuard{cfg: cfg, sessions: make(map[string]*SessionState)}
}

// Validate reports whether the limits and trusted issuers are usable.
func (c Config) Validate() error {
	if c.MaxSessions <= 0 || c.MaxCommandsPerSession <= 0 || c.MaxRecipientsPerMessage <= 0 {
		return ErrInvalidConfig
	}
	if len(c.TrustedIssuers) == 0 {
		return ErrInvalidConfig
	}
	return nil
}

// ParseCertChain parses the pipe separated certificate material.
func ParseCertChain(data []byte) ([]CertLink, error) {
	var links []CertLink
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			return nil, ErrBadCertBlob
		}
		subject := strings.TrimSpace(parts[0])
		issuer := strings.TrimSpace(parts[1])
		if subject == "" || issuer == "" {
			return nil, ErrBadCertBlob
		}
		var hosts []string
		for _, h := range strings.Split(parts[2], ",") {
			if h = strings.TrimSpace(h); h != "" {
				hosts = append(hosts, h)
			}
		}
		links = append(links, CertLink{Subject: subject, Issuer: issuer, Hosts: hosts})
	}
	if len(links) == 0 {
		return nil, ErrBadCertBlob
	}
	for i := 0; i+1 < len(links); i++ {
		if links[i].Issuer != links[i+1].Subject {
			return nil, ErrCertChainInvalid
		}
	}
	return links, nil
}

// Ehlo records the peer name and its announced capabilities.
func (g *SmtpStartTlsGuard) Ehlo(sessionID, host string, caps []string) error {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		g.noteRejected()
		return ErrBlankSessionID
	}
	host = strings.TrimSpace(host)
	if host == "" {
		g.noteRejected()
		return ErrBlankHost
	}
	normalized := normalizeCaps(caps)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		if g.totals.ActiveSessions >= g.cfg.MaxSessions {
			g.totals.Rejected++
			return ErrSessionLimit
		}
		s = &SessionState{ID: id, TlsState: TlsStatePlaintext}
		g.sessions[id] = s
		g.totals.ActiveSessions++
		g.totals.TotalSessions++
	} else if s.Closed {
		g.totals.Rejected++
		return ErrSessionClosed
	}
	if s.Commands >= g.cfg.MaxCommandsPerSession {
		g.totals.Rejected++
		return ErrCommandLimit
	}
	s.HeloHost = host
	s.Capabilities = normalized
	s.Commands++
	g.totals.Commands++
	return nil
}

// StartTls upgrades a session after certificate chain and host checks.
func (g *SmtpStartTlsGuard) StartTls(sessionID string, cert []byte) error {
	id := strings.TrimSpace(sessionID)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		g.totals.Rejected++
		return ErrNoEhlo
	}
	if s.Closed {
		g.totals.Rejected++
		return ErrSessionClosed
	}
	if s.Commands >= g.cfg.MaxCommandsPerSession {
		g.totals.Rejected++
		return ErrCommandLimit
	}
	switch s.TlsState {
	case TlsStateUpgraded:
		g.totals.Rejected++
		return ErrAlreadyUpgraded
	case TlsStateUnavailable:
		g.totals.Rejected++
		return ErrNoStartTlsOffer
	}
	if !hasCapability(s.Capabilities, "STARTTLS") {
		s.TlsState = TlsStateUnavailable
		g.totals.Rejected++
		return ErrNoStartTlsOffer
	}
	chain, err := ParseCertChain(cert)
	if err != nil {
		g.totals.Rejected++
		return err
	}
	if !g.chainTrusted(chain) {
		g.totals.Rejected++
		return ErrCertChainInvalid
	}
	if !sanCovers(chain[0].Hosts, s.HeloHost) {
		g.totals.Rejected++
		return ErrCertHostMismatch
	}
	s.TlsState = TlsStateUpgraded
	s.Capabilities = nil
	s.Commands++
	g.totals.Commands++
	g.totals.Upgraded++
	return nil
}

// Auth authenticates an account on an upgraded session.
func (g *SmtpStartTlsGuard) Auth(sessionID, user, pass string) error {
	id := strings.TrimSpace(sessionID)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		g.totals.Rejected++
		return ErrNoEhlo
	}
	if s.Closed {
		g.totals.Rejected++
		return ErrSessionClosed
	}
	if s.Commands >= g.cfg.MaxCommandsPerSession {
		g.totals.Rejected++
		return ErrCommandLimit
	}
	if s.TlsState != TlsStateUpgraded {
		g.totals.Rejected++
		return ErrTlsRequired
	}
	if !authOffered(s.Capabilities) {
		g.totals.Rejected++
		return ErrCapabilityMissing
	}
	if s.Authenticated {
		g.totals.Rejected++
		return ErrAlreadyAuthed
	}
	want, ok := g.cfg.Users[user]
	if !ok || want != pass {
		g.totals.Rejected++
		return ErrAuthFailed
	}
	s.User = user
	s.Authenticated = true
	s.Commands++
	g.totals.Commands++
	return nil
}

// Relay admits one message for the given sender and recipients.
func (g *SmtpStartTlsGuard) Relay(sessionID, from string, rcpt []string) error {
	id := strings.TrimSpace(sessionID)
	from = strings.TrimSpace(from)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		g.totals.Rejected++
		return ErrNoEhlo
	}
	if s.Closed {
		g.totals.Rejected++
		return ErrSessionClosed
	}
	if s.Commands >= g.cfg.MaxCommandsPerSession {
		g.totals.Rejected++
		return ErrCommandLimit
	}
	if !s.Authenticated {
		g.totals.Rejected++
		return ErrAuthRequired
	}
	if from == "" {
		g.totals.Rejected++
		return ErrBlankSender
	}
	if len(rcpt) == 0 {
		g.totals.Rejected++
		return ErrBadRecipient
	}
	for _, r := range rcpt {
		if !validRecipient(r) {
			g.totals.Rejected++
			return ErrBadRecipient
		}
	}
	if len(rcpt) > g.cfg.MaxRecipientsPerMessage {
		g.totals.Rejected++
		return ErrRecipientLimit
	}
	s.Messages++
	s.Recipients += len(rcpt)
	s.Commands++
	g.totals.Messages++
	g.totals.Recipients += len(rcpt)
	g.totals.Commands++
	return nil
}

// Close closes a session; repeated close is idempotent.
func (g *SmtpStartTlsGuard) Close(sessionID string) error {
	id := strings.TrimSpace(sessionID)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		g.totals.Rejected++
		return ErrSessionNotFound
	}
	if s.Closed {
		return nil
	}
	s.Closed = true
	g.totals.ActiveSessions--
	return nil
}

// Session returns a copy of the session state.
func (g *SmtpStartTlsGuard) Session(sessionID string) (SessionState, bool) {
	id := strings.TrimSpace(sessionID)

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return SessionState{}, false
	}
	cp := *s
	cp.Capabilities = append([]string(nil), s.Capabilities...)
	return cp, true
}

// guardSnapshot is the serialised form of the guard state.
type guardSnapshot struct {
	Sessions []SessionState `json:"sessions"`
	Stats    Stats          `json:"stats"`
}

// Snapshot serialises sessions and counters.
func (g *SmtpStartTlsGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := guardSnapshot{
		Sessions: make([]SessionState, 0, len(g.sessions)),
		Stats:    g.totals,
	}
	for _, s := range g.sessions {
		cp := *s
		cp.Capabilities = append([]string(nil), s.Capabilities...)
		snap.Sessions = append(snap.Sessions, cp)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool { return snap.Sessions[i].ID < snap.Sessions[j].ID })
	return json.Marshal(snap)
}

// Restore replaces sessions and counters from a snapshot.
func (g *SmtpStartTlsGuard) Restore(data []byte) error {
	var snap guardSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	stats := snap.Stats
	if stats.ActiveSessions < 0 || stats.TotalSessions < 0 || stats.Commands < 0 ||
		stats.Upgraded < 0 || stats.Rejected < 0 || stats.Messages < 0 || stats.Recipients < 0 {
		return ErrBadSnapshot
	}
	sessions := make(map[string]*SessionState, len(snap.Sessions))
	for i := range snap.Sessions {
		s := snap.Sessions[i]
		if strings.TrimSpace(s.ID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := sessions[s.ID]; dup {
			return ErrBadSnapshot
		}
		cp := s
		cp.Capabilities = append([]string(nil), s.Capabilities...)
		sessions[s.ID] = &cp
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.sessions = sessions
	g.totals = stats
	return nil
}

// Stats returns the guard wide counters.
func (g *SmtpStartTlsGuard) Stats() Stats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.totals
}

// noteRejected counts a rejection that happened before the session lock.
func (g *SmtpStartTlsGuard) noteRejected() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.totals.Rejected++
}

// normalizeCaps trims, uppercases, deduplicates and sorts the capability list.
func normalizeCaps(caps []string) []string {
	seen := make(map[string]struct{}, len(caps))
	out := make([]string, 0, len(caps))
	for _, c := range caps {
		c = strings.ToUpper(strings.Join(strings.Fields(c), " "))
		if c == "" {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// hasCapability reports whether caps contains the exact capability name.
func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

// authOffered reports whether any AUTH capability (for example AUTH PLAIN) is present.
func authOffered(caps []string) bool {
	for _, c := range caps {
		if c == "AUTH" || strings.HasPrefix(c, "AUTH ") {
			return true
		}
	}
	return false
}

// chainTrusted reports whether the chain terminates at a trusted issuer.
func (g *SmtpStartTlsGuard) chainTrusted(chain []CertLink) bool {
	if len(chain) == 0 {
		return false
	}
	trusted := make(map[string]struct{}, len(g.cfg.TrustedIssuers))
	for _, iss := range g.cfg.TrustedIssuers {
		trusted[strings.TrimSpace(iss)] = struct{}{}
	}
	for _, link := range chain {
		if _, ok := trusted[link.Issuer]; ok {
			return true
		}
	}
	_, ok := trusted[chain[len(chain)-1].Subject]
	return ok
}

// sanCovers reports whether the SAN list covers the EHLO host name.
func sanCovers(hosts []string, heloHost string) bool {
	host := strings.ToLower(strings.TrimSpace(heloHost))
	if host == "" {
		return false
	}
	for _, pattern := range hosts {
		if hostMatches(pattern, host) {
			return true
		}
	}
	return false
}

// hostMatches matches a SAN pattern against a host; a wildcard covers one label.
func hostMatches(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" {
		return false
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:]
		if !strings.HasSuffix(host, suffix) {
			return false
		}
		label := host[:len(host)-len(suffix)]
		return label != "" && !strings.Contains(label, ".")
	}
	return pattern == host
}

// validRecipient rejects blank, injected or path like recipient values.
func validRecipient(r string) bool {
	if strings.TrimSpace(r) == "" {
		return false
	}
	if strings.ContainsAny(r, "\r\n|`") {
		return false
	}
	for _, seg := range strings.FieldsFunc(r, func(c rune) bool { return c == '/' || c == '\\' }) {
		if strings.Contains(seg, "..") {
			return false
		}
	}
	return true
}
