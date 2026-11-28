package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	CodeTokenReplay    = "token_replay"
	CodeTokenReuse     = "token_reuse"
	CodeQueryLeak      = "query_leak"
	CodeCookieScope    = "cookie_scope"
	CodeCookieSameSite = "cookie_samesite"
	CodeCookieHTTPOnly = "cookie_httponly"
	CodeCookieSecure   = "cookie_secure"
	CodeWeakEntropy    = "weak_entropy"
)

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

var (
	ErrBlankSession    = errors.New("session id is required")
	ErrBlankToken      = errors.New("token is required")
	ErrSampleLimit     = errors.New("sample limit reached")
	ErrUnknownSession  = errors.New("session not sampled")
	ErrBindingMismatch = errors.New("token does not match session")
	ErrBadSnapshot     = errors.New("invalid auditor snapshot")
)

type AuditConfig struct {
	MaxSamples     int
	MinTokenLength int
	MinEntropyBits int
}

type SessionID string

type Cookie struct {
	Name     string
	Domain   string
	SameSite string
	Secure   bool
	HTTPOnly bool
}

type Sample struct {
	Session    SessionID
	Token      string
	QueryToken string
	FormToken  string
	Cookie     Cookie
}

type TokenUse struct {
	Token     string
	Session   SessionID
	FromQuery bool
}

type Finding struct {
	Code     string
	Severity string
	Session  SessionID
	Detail   string
}

type Report struct {
	Samples  int
	Findings int
	Clean    bool
}

type CsrfTokenAuditor struct {
	mu       sync.RWMutex
	cfg      AuditConfig
	samples  map[SessionID]Sample
	order    []SessionID
	findings map[string]Finding
}

func NewCsrfTokenAuditor(cfg AuditConfig) *CsrfTokenAuditor {
	return &CsrfTokenAuditor{
		cfg:      cfg,
		samples:  make(map[SessionID]Sample),
		findings: make(map[string]Finding),
	}
}

func (a *CsrfTokenAuditor) AddSample(s Sample) error {
	if strings.TrimSpace(string(s.Session)) == "" {
		return ErrBlankSession
	}
	if strings.TrimSpace(s.Token) == "" {
		return ErrBlankToken
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureStateLocked()
	if _, exists := a.samples[s.Session]; exists {
		return nil
	}
	if len(a.samples) >= sampleLimit(a.cfg.MaxSamples) {
		return ErrSampleLimit
	}

	a.samples[s.Session] = s
	a.order = append(a.order, s.Session)
	return nil
}

func (a *CsrfTokenAuditor) SampleCount() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.samples)
}

func (a *CsrfTokenAuditor) Entropy(sess SessionID) int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	s, ok := a.samples[sess]
	if !ok {
		return 0
	}
	return tokenEntropy(s.Token)
}

func (a *CsrfTokenAuditor) EntropyTier(sess SessionID) string {
	a.mu.RLock()
	defer a.mu.RUnlock()

	s, ok := a.samples[sess]
	if !ok {
		return "weak"
	}

	length := utf8.RuneCountInString(s.Token)
	entropy := tokenEntropy(s.Token)
	if (a.cfg.MinTokenLength > 0 && length < a.cfg.MinTokenLength) ||
		entropy < a.cfg.MinEntropyBits {
		return "weak"
	}

	strongThreshold := strongEntropyThreshold(a.cfg.MinEntropyBits)
	if entropy < strongThreshold {
		return "medium"
	}
	return "strong"
}

func (a *CsrfTokenAuditor) CheckBinding(token string, sess SessionID) error {
	a.mu.RLock()
	defer a.mu.RUnlock()

	s, ok := a.samples[sess]
	if !ok {
		return ErrUnknownSession
	}
	if s.Token != token {
		return ErrBindingMismatch
	}
	return nil
}

func (a *CsrfTokenAuditor) CheckReuse(tokens []TokenUse) []Finding {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureStateLocked()

	type useStats struct {
		token        string
		sessionOrder []SessionID
		counts       map[SessionID]int
		queryUses    int
		bodyUses     int
	}

	stats := make(map[string]*useStats)
	order := make([]string, 0)
	for _, use := range tokens {
		if strings.TrimSpace(use.Token) == "" || strings.TrimSpace(string(use.Session)) == "" {
			continue
		}
		stat, ok := stats[use.Token]
		if !ok {
			stat = &useStats{
				token:  use.Token,
				counts: make(map[SessionID]int),
			}
			stats[use.Token] = stat
			order = append(order, use.Token)
		}
		if stat.counts[use.Session] == 0 {
			stat.sessionOrder = append(stat.sessionOrder, use.Session)
		}
		stat.counts[use.Session]++
		if use.FromQuery {
			stat.queryUses++
		} else {
			stat.bodyUses++
		}
	}

	formTokens := make(map[string]struct{})
	for _, sample := range a.samples {
		if strings.TrimSpace(sample.FormToken) != "" {
			formTokens[sample.FormToken] = struct{}{}
		}
	}

	var result []Finding
	seen := make(map[string]struct{})
	for _, token := range order {
		stat := stats[token]
		_, hasFormToken := formTokens[token]
		queryOnly := stat.queryUses > 0 && stat.bodyUses == 0 && !hasFormToken
		if queryOnly {
			sessions := append([]SessionID(nil), stat.sessionOrder...)
			sort.Slice(sessions, func(i, j int) bool { return sessions[i] < sessions[j] })
			finding := Finding{
				Code:     CodeQueryLeak,
				Severity: SeverityHigh,
				Session:  sessions[0],
				Detail:   "token " + quote(token) + " appeared only in the query string; sessions: " + sessionList(sessions),
			}
			key := "query-leak|" + token
			a.rememberLocked(key, finding)
			appendFinding(&result, seen, key, finding)
			continue
		}

		if len(stat.sessionOrder) > 1 {
			sessions := append([]SessionID(nil), stat.sessionOrder...)
			sort.Slice(sessions, func(i, j int) bool { return sessions[i] < sessions[j] })
			finding := Finding{
				Code:     CodeTokenReuse,
				Severity: SeverityCritical,
				Session:  sessions[0],
				Detail:   reuseDetail(token, sessions),
			}
			key := "reuse|" + token
			a.rememberLocked(key, finding)
			appendFinding(&result, seen, key, finding)
			continue
		}

		for _, session := range stat.sessionOrder {
			if stat.counts[session] < 2 {
				continue
			}
			finding := Finding{
				Code:     CodeTokenReplay,
				Severity: SeverityHigh,
				Session:  session,
				Detail:   "token " + quote(token) + " replayed within session " + quote(string(session)),
			}
			key := "replay|" + string(session) + "|" + token
			a.rememberLocked(key, finding)
			appendFinding(&result, seen, key, finding)
		}
	}

	return result
}

func (a *CsrfTokenAuditor) CheckCookie(s Sample) []Finding {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureStateLocked()

	var result []Finding
	seen := make(map[string]struct{})
	cookieName := s.Cookie.Name
	domain := normalizeDomain(s.Cookie.Domain)

	if strings.EqualFold(strings.TrimSpace(s.Cookie.SameSite), "None") && !s.Cookie.Secure {
		finding := Finding{
			Code:     CodeCookieSameSite,
			Severity: SeverityHigh,
			Session:  s.Session,
			Detail:   "cookie " + quote(cookieName) + " uses SameSite=None without Secure",
		}
		key := cookieFlagKey(finding.Code, s)
		a.rememberLocked(key, finding)
		appendFinding(&result, seen, key, finding)
	} else if !s.Cookie.Secure {
		finding := Finding{
			Code:     CodeCookieSecure,
			Severity: SeverityHigh,
			Session:  s.Session,
			Detail:   "cookie " + quote(cookieName) + " is missing the Secure attribute",
		}
		key := cookieFlagKey(finding.Code, s)
		a.rememberLocked(key, finding)
		appendFinding(&result, seen, key, finding)
	}

	if !s.Cookie.HTTPOnly {
		finding := Finding{
			Code:     CodeCookieHTTPOnly,
			Severity: SeverityMedium,
			Session:  s.Session,
			Detail:   "cookie " + quote(cookieName) + " is missing the HttpOnly attribute",
		}
		key := cookieFlagKey(finding.Code, s)
		a.rememberLocked(key, finding)
		appendFinding(&result, seen, key, finding)
	}

	if cookieName != "" && domain != "" {
		for _, other := range a.samples {
			otherDomain := normalizeDomain(other.Cookie.Domain)
			if other.Cookie.Name != cookieName || otherDomain == "" || otherDomain == domain {
				continue
			}

			parent, child := s, other
			parentDomain, childDomain := domain, otherDomain
			if isParentDomain(otherDomain, domain) {
				parent, child = other, s
				parentDomain, childDomain = otherDomain, domain
			} else if !isParentDomain(domain, otherDomain) {
				continue
			}

			finding := Finding{
				Code:     CodeCookieScope,
				Severity: SeverityHigh,
				Session:  parent.Session,
				Detail: "cookie " + quote(cookieName) + " on parent domain " + quote(parentDomain) +
					" (session " + quote(string(parent.Session)) + ") shadows strict-domain cookie " +
					quote(childDomain) + " (session " + quote(string(child.Session)) + ")",
			}
			key := "cookie-scope|" + cookieName + "|" + string(parent.Session) + "|" + parentDomain +
				"|" + string(child.Session) + "|" + childDomain
			a.rememberLocked(key, finding)
			appendFinding(&result, seen, key, finding)
		}
	}

	return result
}

func (a *CsrfTokenAuditor) PlanSessions(ids []SessionID) ([]SessionID, []SessionID) {
	limit := sampleLimit(a.cfg.MaxSamples)
	if limit >= len(ids) {
		return append([]SessionID(nil), ids...), nil
	}
	covered := append([]SessionID(nil), ids[:limit]...)
	uncovered := append([]SessionID(nil), ids[limit:]...)
	return covered, uncovered
}

func (a *CsrfTokenAuditor) Report() Report {
	a.mu.RLock()
	defer a.mu.RUnlock()

	findings := len(a.findings)
	return Report{
		Samples:  len(a.samples),
		Findings: findings,
		Clean:    findings == 0,
	}
}

func (a *CsrfTokenAuditor) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	samples := make([]Sample, 0, len(a.samples))
	seenSamples := make(map[SessionID]struct{}, len(a.samples))
	for _, session := range a.order {
		sample, ok := a.samples[session]
		if !ok {
			continue
		}
		samples = append(samples, sample)
		seenSamples[session] = struct{}{}
	}
	if len(samples) != len(a.samples) {
		missing := make([]SessionID, 0, len(a.samples)-len(samples))
		for session := range a.samples {
			if _, ok := seenSamples[session]; !ok {
				missing = append(missing, session)
			}
		}
		sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
		for _, session := range missing {
			samples = append(samples, a.samples[session])
		}
	}

	keys := make([]string, 0, len(a.findings))
	for key := range a.findings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	findings := make([]snapshotFinding, 0, len(keys))
	for _, key := range keys {
		findings = append(findings, snapshotFinding{Key: key, Finding: a.findings[key]})
	}

	state := snapshotState{
		Count:    len(a.samples),
		Samples:  samples,
		Findings: findings,
	}
	stateData, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(stateData)
	envelope := snapshotEnvelope{
		Version:  snapshotVersion,
		State:    stateData,
		Checksum: sum[:],
	}
	return json.Marshal(envelope)
}

func (a *CsrfTokenAuditor) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || len(envelope.State) == 0 || len(envelope.Checksum) != sha256.Size {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.State)
	if !bytes.Equal(sum[:], envelope.Checksum) {
		return ErrBadSnapshot
	}

	var state snapshotState
	decoder := json.NewDecoder(bytes.NewReader(envelope.State))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return ErrBadSnapshot
	}
	if state.Count != len(state.Samples) ||
		state.Count > sampleLimit(a.cfg.MaxSamples) {
		return ErrBadSnapshot
	}

	samples := make(map[SessionID]Sample, len(state.Samples))
	order := make([]SessionID, 0, len(state.Samples))
	for _, sample := range state.Samples {
		if strings.TrimSpace(string(sample.Session)) == "" || strings.TrimSpace(sample.Token) == "" {
			return ErrBadSnapshot
		}
		if _, exists := samples[sample.Session]; exists {
			return ErrBadSnapshot
		}
		samples[sample.Session] = sample
		order = append(order, sample.Session)
	}

	findings := make(map[string]Finding, len(state.Findings))
	for _, stored := range state.Findings {
		if stored.Key == "" || stored.Finding.Code == "" {
			return ErrBadSnapshot
		}
		if _, exists := findings[stored.Key]; exists {
			return ErrBadSnapshot
		}
		findings[stored.Key] = stored.Finding
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.samples = samples
	a.order = order
	a.findings = findings
	return nil
}

const snapshotVersion = 1

type snapshotEnvelope struct {
	Version  int    `json:"version"`
	State    []byte `json:"state"`
	Checksum []byte `json:"checksum"`
}

type snapshotState struct {
	Count    int               `json:"count"`
	Samples  []Sample          `json:"samples"`
	Findings []snapshotFinding `json:"findings"`
}

type snapshotFinding struct {
	Key     string  `json:"key"`
	Finding Finding `json:"finding"`
}

func (a *CsrfTokenAuditor) ensureStateLocked() {
	if a.samples == nil {
		a.samples = make(map[SessionID]Sample)
	}
	if a.findings == nil {
		a.findings = make(map[string]Finding)
	}
}

func (a *CsrfTokenAuditor) rememberLocked(key string, finding Finding) {
	a.ensureStateLocked()
	if existing, ok := a.findings[key]; ok {
		if severityRank(finding.Severity) >= severityRank(existing.Severity) {
			a.findings[key] = finding
		}
		return
	}
	a.findings[key] = finding
}

func appendFinding(result *[]Finding, seen map[string]struct{}, key string, finding Finding) {
	if _, exists := seen[key]; exists {
		return
	}
	seen[key] = struct{}{}
	*result = append(*result, finding)
}

func cookieFlagKey(code string, sample Sample) string {
	return code + "|" + string(sample.Session) + "|" + sample.Cookie.Name + "|" + normalizeDomain(sample.Cookie.Domain)
}

func reuseDetail(token string, sessions []SessionID) string {
	return "token " + quote(token) + " reused across sessions: " + sessionList(sessions)
}

func sessionList(sessions []SessionID) string {
	parts := make([]string, 0, len(sessions))
	for _, session := range sessions {
		parts = append(parts, quote(string(session)))
	}
	return strings.Join(parts, ", ")
}

func quote(value string) string {
	return `"` + value + `"`
}

func normalizeDomain(domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	domain = strings.TrimPrefix(domain, ".")
	domain = strings.TrimSuffix(domain, ".")
	return domain
}

func isParentDomain(parent, child string) bool {
	return parent != "" && child != "" && parent != child && strings.HasSuffix(child, "."+parent)
}

func sampleLimit(limit int) int {
	if limit < 0 {
		return 0
	}
	return limit
}

func strongEntropyThreshold(minimum int) int {
	if minimum <= 0 {
		return 0
	}
	maxInt := int(^uint(0) >> 1)
	if minimum > maxInt/2 {
		return maxInt
	}
	return minimum * 2
}

func tokenEntropy(token string) int {
	if token == "" {
		return 0
	}

	length := 0
	unique := make(map[rune]struct{})
	var lower, upper, digit, symbol bool
	for _, r := range token {
		length++
		unique[r] = struct{}{}
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			symbol = true
		}
	}
	if length == 0 || len(unique) <= 1 {
		return 0
	}

	poolSize := 0
	if lower {
		poolSize += 26
	}
	if upper {
		poolSize += 26
	}
	if digit {
		poolSize += 10
	}
	if symbol {
		poolSize += 32
	}
	if poolSize < 2 {
		return 0
	}

	bitsPerCharacter := 0
	for n := poolSize; n > 1; n >>= 1 {
		bitsPerCharacter++
	}
	if bitsPerCharacter == 0 {
		return 0
	}
	maxInt := int(^uint(0) >> 1)
	if length > maxInt/bitsPerCharacter {
		return maxInt
	}
	return length * bitsPerCharacter
}

func severityRank(severity string) int {
	switch severity {
	case SeverityCritical:
		return 3
	case SeverityHigh:
		return 2
	case SeverityMedium:
		return 1
	default:
		return 0
	}
}
