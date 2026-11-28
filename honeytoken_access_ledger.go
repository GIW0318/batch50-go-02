package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotFormat  = "honeytoken-access-ledger"
	snapshotVersion = 1
	hitKeySeparator = "\x00"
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
	mu sync.RWMutex

	cfg LedgerConfig

	nextSeq     uint64
	tokens      map[string]Token
	tokensByFP  map[string]string
	scopeTokens map[string]int
	suppressed  map[string]struct{}
	hits        []Hit
	hitsByKey   map[string]int
	stats       Stats
	alertCount  int
}

func NewHoneytokenAccessLedger(cfg LedgerConfig) *HoneytokenAccessLedger {
	return &HoneytokenAccessLedger{
		cfg:         cfg,
		tokens:      make(map[string]Token),
		tokensByFP:  make(map[string]string),
		scopeTokens: make(map[string]int),
		suppressed:  make(map[string]struct{}),
		hitsByKey:   make(map[string]int),
	}
}

func (l *HoneytokenAccessLedger) Plant(kind, scope string) (Token, error) {
	if strings.TrimSpace(kind) == "" {
		return Token{}, ErrBlankKind
	}
	if strings.TrimSpace(scope) == "" {
		return Token{}, ErrBlankScope
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.cfg.MaxTokens <= 0 || len(l.tokens) >= l.cfg.MaxTokens {
		return Token{}, ErrTokenLimit
	}
	if l.cfg.MaxTokensPerScope <= 0 || l.scopeTokens[scope] >= l.cfg.MaxTokensPerScope {
		return Token{}, ErrScopeLimit
	}

	seq := l.nextSeq
	for {
		id := tokenID(seq)
		fingerprint := tokenFingerprint(kind, scope, seq)
		_, idExists := l.tokens[id]
		_, fingerprintExists := l.tokensByFP[fingerprint]
		if !idExists && !fingerprintExists {
			break
		}
		seq++
	}
	fingerprint := tokenFingerprint(kind, scope, seq)

	now := time.Now().UTC()
	token := Token{
		ID:          tokenID(seq),
		Kind:        kind,
		Scope:       scope,
		Fingerprint: fingerprint,
		PlantedAt:   now,
	}

	l.nextSeq = seq + 1
	l.tokens[token.ID] = token
	l.tokensByFP[token.Fingerprint] = token.ID
	l.scopeTokens[scope]++

	return token, nil
}

func (l *HoneytokenAccessLedger) Retire(tokenID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	token, ok := l.tokens[tokenID]
	if !ok {
		return ErrUnknownToken
	}
	if token.Retired {
		return nil
	}

	token.Retired = true
	l.tokens[tokenID] = token
	return nil
}

func (l *HoneytokenAccessLedger) Active(tokenID string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()

	token, ok := l.tokens[tokenID]
	if !ok || token.Retired {
		return false
	}
	return token.ExpiresAt.IsZero() || time.Now().UTC().Before(token.ExpiresAt)
}

func (l *HoneytokenAccessLedger) Observe(ev Access) (Hit, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	id, planted := l.tokensByFP[ev.Fingerprint]
	if !planted {
		if _, suppressed := l.suppressed[ev.Source]; suppressed {
			return l.recordHitLocked("", ev, true)
		}
		return Hit{}, false
	}

	token := l.tokens[id]
	if token.Retired {
		return Hit{}, false
	}
	if !token.ExpiresAt.IsZero() && !ev.At.Before(token.ExpiresAt) {
		return Hit{}, false
	}

	_, suppressed := l.suppressed[ev.Source]
	return l.recordHitLocked(id, ev, suppressed)
}

func (l *HoneytokenAccessLedger) Suppress(source string) error {
	if strings.TrimSpace(source) == "" {
		return ErrBlankSource
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.suppressed[source]; exists {
		return nil
	}
	l.suppressed[source] = struct{}{}

	for i := range l.hits {
		if l.hits[i].Source != source || l.hits[i].Suppressed {
			continue
		}
		l.hits[i].Suppressed = true
		l.alertCount--
		l.stats.Suppressed += l.hits[i].Count
	}
	return nil
}

func (l *HoneytokenAccessLedger) IsSuppressed(source string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()

	_, ok := l.suppressed[source]
	return ok
}

func (l *HoneytokenAccessLedger) Correlate(tokenID string, window time.Duration) []Hit {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if _, ok := l.tokens[tokenID]; !ok {
		return nil
	}

	var latest time.Time
	haveLatest := false
	for _, hit := range l.hits {
		if hit.TokenID != tokenID {
			continue
		}
		if !haveLatest || hit.LastAt.After(latest) {
			latest = hit.LastAt
			haveLatest = true
		}
	}
	if !haveLatest {
		return nil
	}

	cutoff := latest.Add(-window)
	result := make([]Hit, 0)
	for _, hit := range l.hits {
		if hit.TokenID == tokenID && !hit.LastAt.Before(cutoff) {
			result = append(result, hit)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].FirstAt.Equal(result[j].FirstAt) {
			if result[i].LastAt.Equal(result[j].LastAt) {
				return result[i].Source < result[j].Source
			}
			return result[i].LastAt.Before(result[j].LastAt)
		}
		return result[i].FirstAt.Before(result[j].FirstAt)
	})
	if len(result) == 0 {
		return nil
	}
	return result
}

func (l *HoneytokenAccessLedger) Alerts() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.alertCount
}

func (l *HoneytokenAccessLedger) Coverage() Coverage {
	l.mu.RLock()
	defer l.mu.RUnlock()

	coverage := Coverage{
		Tokens:   len(l.tokens),
		Buffered: len(l.hits),
	}
	for _, token := range l.tokens {
		if token.Retired {
			coverage.Retired++
		} else {
			coverage.Active++
		}
	}
	return coverage
}

func (l *HoneytokenAccessLedger) Stats() Stats {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.stats
}

func (l *HoneytokenAccessLedger) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tokens := make([]Token, 0, len(l.tokens))
	for _, token := range l.tokens {
		tokens = append(tokens, token)
	}
	sort.Slice(tokens, func(i, j int) bool {
		return tokens[i].ID < tokens[j].ID
	})

	suppressed := make([]string, 0, len(l.suppressed))
	for source := range l.suppressed {
		suppressed = append(suppressed, source)
	}
	sort.Strings(suppressed)

	hits := append([]Hit(nil), l.hits...)
	snapshot := ledgerSnapshot{
		NextSeq:    l.nextSeq,
		Tokens:     tokens,
		Suppressed: suppressed,
		Hits:       hits,
		Stats:      l.stats,
		Alerts:     l.alertCount,
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := snapshotEnvelope{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payload,
	}
	return json.Marshal(envelope)
}

func (l *HoneytokenAccessLedger) Restore(data []byte) error {
	state, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.nextSeq = state.nextSeq
	l.tokens = state.tokens
	l.tokensByFP = state.tokensByFP
	l.scopeTokens = state.scopeTokens
	l.suppressed = state.suppressed
	l.hits = state.hits
	l.hitsByKey = state.hitsByKey
	l.stats = state.stats
	l.alertCount = state.alertCount
	return nil
}

type ledgerSnapshot struct {
	NextSeq    uint64   `json:"next_seq"`
	Tokens     []Token  `json:"tokens"`
	Suppressed []string `json:"suppressed"`
	Hits       []Hit    `json:"hits"`
	Stats      Stats    `json:"stats"`
	Alerts     int      `json:"alerts"`
}

type snapshotEnvelope struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type restoredState struct {
	nextSeq     uint64
	tokens      map[string]Token
	tokensByFP  map[string]string
	scopeTokens map[string]int
	suppressed  map[string]struct{}
	hits        []Hit
	hitsByKey   map[string]int
	stats       Stats
	alertCount  int
}

func (l *HoneytokenAccessLedger) recordHitLocked(id string, ev Access, suppressed bool) (Hit, bool) {
	key := hitKey(id, ev.Fingerprint, ev.Source)
	if idx, ok := l.hitsByKey[key]; ok {
		hit := l.hits[idx]
		if suppressed && !hit.Suppressed {
			hit.Suppressed = true
			l.alertCount--
			l.stats.Suppressed += hit.Count
		}
		if ev.At.Before(hit.FirstAt) {
			hit.FirstAt = ev.At
		}
		if ev.At.After(hit.LastAt) {
			hit.LastAt = ev.At
		}
		hit.Count++
		if hit.Count >= 2 {
			hit.Severity = SeverityCritical
		}
		l.hits[idx] = hit
		l.stats.Hits++
		if hit.Suppressed {
			l.stats.Suppressed++
		}
		return hit, true
	}

	if l.cfg.EventBuffer <= 0 || len(l.hits) >= l.cfg.EventBuffer {
		l.stats.Dropped++
		return Hit{}, false
	}

	hit := Hit{
		TokenID:     id,
		Fingerprint: ev.Fingerprint,
		Source:      ev.Source,
		Severity:    SeverityHigh,
		Suppressed:  suppressed,
		Count:       1,
		FirstAt:     ev.At,
		LastAt:      ev.At,
	}
	l.hitsByKey[key] = len(l.hits)
	l.hits = append(l.hits, hit)
	l.stats.Hits++
	if suppressed {
		l.stats.Suppressed++
	} else {
		l.alertCount++
	}
	return hit, true
}

func tokenID(seq uint64) string {
	return "honeytoken-" + strconv.FormatUint(seq, 10)
}

func tokenFingerprint(kind, scope string, seq uint64) string {
	raw := kind + hitKeySeparator + scope + hitKeySeparator + strconv.FormatUint(seq, 10)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func hitKey(tokenID, fingerprint, source string) string {
	return tokenID + hitKeySeparator + fingerprint + hitKeySeparator + source
}

func decodeSnapshot(data []byte) (restoredState, error) {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return restoredState{}, ErrBadSnapshot
	}
	if envelope.Format != snapshotFormat ||
		envelope.Version != snapshotVersion ||
		len(envelope.Payload) == 0 {
		return restoredState{}, ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if !strings.EqualFold(envelope.Checksum, hex.EncodeToString(sum[:])) {
		return restoredState{}, ErrBadSnapshot
	}

	var snapshot ledgerSnapshot
	if err := json.Unmarshal(envelope.Payload, &snapshot); err != nil {
		return restoredState{}, ErrBadSnapshot
	}

	state := restoredState{
		nextSeq:     snapshot.NextSeq,
		tokens:      make(map[string]Token, len(snapshot.Tokens)),
		tokensByFP:  make(map[string]string, len(snapshot.Tokens)),
		scopeTokens: make(map[string]int),
		suppressed:  make(map[string]struct{}, len(snapshot.Suppressed)),
		hits:        make([]Hit, 0, len(snapshot.Hits)),
		hitsByKey:   make(map[string]int, len(snapshot.Hits)),
	}

	var maxSeq uint64
	var haveSeq bool
	for _, token := range snapshot.Tokens {
		if token.ID == "" || token.Kind == "" || token.Scope == "" || token.Fingerprint == "" {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.tokens[token.ID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.tokensByFP[token.Fingerprint]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.tokens[token.ID] = token
		state.tokensByFP[token.Fingerprint] = token.ID
		state.scopeTokens[token.Scope]++

		if seq, ok := sequenceFromTokenID(token.ID); ok {
			if !haveSeq || seq > maxSeq {
				maxSeq = seq
				haveSeq = true
			}
		}
	}

	for _, source := range snapshot.Suppressed {
		if strings.TrimSpace(source) == "" {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.suppressed[source]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.suppressed[source] = struct{}{}
	}

	for _, hit := range snapshot.Hits {
		if hit.Count <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if hit.Severity != SeverityHigh &&
			hit.Severity != SeverityCritical &&
			hit.Severity != SeverityMedium {
			return restoredState{}, ErrBadSnapshot
		}
		if hit.LastAt.Before(hit.FirstAt) {
			return restoredState{}, ErrBadSnapshot
		}
		if hit.TokenID != "" {
			token, exists := state.tokens[hit.TokenID]
			if !exists || token.Fingerprint != hit.Fingerprint {
				return restoredState{}, ErrBadSnapshot
			}
		}
		key := hitKey(hit.TokenID, hit.Fingerprint, hit.Source)
		if _, exists := state.hitsByKey[key]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.hitsByKey[key] = len(state.hits)
		state.hits = append(state.hits, hit)
	}

	state.stats.Dropped = snapshot.Stats.Dropped
	if state.stats.Dropped < 0 {
		return restoredState{}, ErrBadSnapshot
	}
	for _, hit := range state.hits {
		state.stats.Hits += hit.Count
		if hit.Suppressed {
			state.stats.Suppressed += hit.Count
		} else {
			state.alertCount++
		}
	}

	if haveSeq && state.nextSeq <= maxSeq {
		state.nextSeq = maxSeq + 1
	}
	return state, nil
}

func sequenceFromTokenID(id string) (uint64, bool) {
	const prefix = "honeytoken-"
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	seq, err := strconv.ParseUint(strings.TrimPrefix(id, prefix), 10, 64)
	if err != nil {
		return 0, false
	}
	return seq, true
}
