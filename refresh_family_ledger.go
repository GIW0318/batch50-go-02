package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlankSubject     = errors.New("subject is required")
	ErrFamilyLimit      = errors.New("family limit reached for subject")
	ErrTokenUnknown     = errors.New("unknown family or token")
	ErrTokenExpired     = errors.New("refresh token expired")
	ErrReuseDetected    = errors.New("refresh token reuse detected")
	ErrFamilyRevoked    = errors.New("refresh token family revoked")
	ErrBadSnapshot      = errors.New("invalid family ledger snapshot")
	ErrFamilyTokenLimit = errors.New("token retention limit reached for family")
)

const snapshotVersion = 1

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

// tokenRecord is one generation of a family. Retired generations stay on the
// books so retries can be distinguished from replays.
type tokenRecord struct {
	value      string
	generation int
	issuedAt   time.Time
	expiresAt  time.Time
	retired    bool
	retiredAt  time.Time
	reused     bool
	replacedBy string
}

// familyRecord is the authoritative ledger entry for one token family.
type familyRecord struct {
	family     string
	subject    string
	generation int
	tokens     []*tokenRecord
	revoked    bool
	reused     bool
}

func (r *tokenRecord) token(family, subject string) Token {
	return Token{
		Family:     family,
		Value:      r.value,
		Subject:    subject,
		Generation: r.generation,
		IssuedAt:   r.issuedAt,
		ExpiresAt:  r.expiresAt,
	}
}

func (f *familyRecord) findToken(value string) *tokenRecord {
	for _, rec := range f.tokens {
		if rec.value == value {
			return rec
		}
	}
	return nil
}

// RefreshFamilyLedger keeps refresh token families per subject.
type RefreshFamilyLedger struct {
	cfg      FamilyConfig
	mu       sync.Mutex
	now      time.Time
	families map[string]*familyRecord
}

func NewRefreshFamilyLedger(cfg FamilyConfig) *RefreshFamilyLedger {
	return &RefreshFamilyLedger{
		cfg:      cfg,
		families: make(map[string]*familyRecord),
	}
}

func (l *RefreshFamilyLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

func (l *RefreshFamilyLedger) currentTime() time.Time {
	if l.now.IsZero() {
		return time.Now()
	}
	return l.now
}

func randomID(prefix string) string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(buf)
}

// uniqueFamilyID must be called while holding l.mu.
func (l *RefreshFamilyLedger) uniqueFamilyID() string {
	for {
		id := randomID("fam_")
		if _, exists := l.families[id]; !exists {
			return id
		}
	}
}

// uniqueTokenValue must be called while holding l.mu.
func (l *RefreshFamilyLedger) uniqueTokenValue(fam *familyRecord) string {
	for {
		value := randomID("tok_")
		if fam == nil || fam.findToken(value) == nil {
			return value
		}
	}
}

func (l *RefreshFamilyLedger) Issue(subject string) (Token, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return Token{}, ErrBlankSubject
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	onBook := 0
	for _, fam := range l.families {
		if fam.subject == subject {
			onBook++
		}
	}
	if onBook >= l.cfg.MaxFamiliesPerSubject {
		return Token{}, ErrFamilyLimit
	}

	now := l.currentTime()
	record := &tokenRecord{
		value:      l.uniqueTokenValue(nil),
		generation: 1,
		issuedAt:   now,
		expiresAt:  now.Add(l.cfg.TokenTTL),
	}
	fam := &familyRecord{
		family:     l.uniqueFamilyID(),
		subject:    subject,
		generation: 1,
		tokens:     []*tokenRecord{record},
	}
	l.families[fam.family] = fam
	return record.token(fam.family, fam.subject), nil
}

func (l *RefreshFamilyLedger) Rotate(family, token string) (Token, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	fam, ok := l.families[family]
	if !ok {
		return Token{}, ErrTokenUnknown
	}
	record := fam.findToken(token)
	if record == nil {
		return Token{}, ErrTokenUnknown
	}
	if fam.revoked {
		return Token{}, ErrFamilyRevoked
	}
	now := l.currentTime()

	if record.retired {
		// A retired token is a replay. Inside the grace window it is the
		// in-flight retry of the first rotation, so it gets the exact token
		// that rotation issued and leaves no tombstone.
		if now.Sub(record.retiredAt) <= l.cfg.GraceWindow {
			if replaced := fam.findToken(record.replacedBy); replaced != nil {
				return replaced.token(fam.family, fam.subject), nil
			}
		}
		record.reused = true
		fam.reused = true
		fam.revoked = true
		return Token{}, ErrReuseDetected
	}

	if now.After(record.expiresAt) {
		return Token{}, ErrTokenExpired
	}
	if len(fam.tokens) >= l.cfg.MaxLiveTokensPerFamily {
		return Token{}, ErrFamilyTokenLimit
	}

	record.retired = true
	record.retiredAt = now
	next := &tokenRecord{
		value:      l.uniqueTokenValue(fam),
		generation: fam.generation + 1,
		issuedAt:   now,
		expiresAt:  now.Add(l.cfg.TokenTTL),
	}
	record.replacedBy = next.value
	fam.tokens = append(fam.tokens, next)
	fam.generation = next.generation
	return next.token(fam.family, fam.subject), nil
}

func (l *RefreshFamilyLedger) RevokeFamily(family string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	fam, ok := l.families[family]
	if !ok || fam.revoked {
		return 0
	}
	fam.revoked = true
	return len(fam.tokens)
}

func (l *RefreshFamilyLedger) DetectReuse(family, token string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	fam, ok := l.families[family]
	if !ok {
		return false
	}
	record := fam.findToken(token)
	if record == nil {
		return false
	}
	if fam.revoked {
		return true
	}
	return record.reused
}

func (l *RefreshFamilyLedger) GC(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	reclaimed := 0
	for id, fam := range l.families {
		latest := fam.tokens[len(fam.tokens)-1]
		if now.After(latest.expiresAt) {
			delete(l.families, id)
			reclaimed++
		}
	}
	return reclaimed
}

func (l *RefreshFamilyLedger) Stats(family string) FamilyStat {
	l.mu.Lock()
	defer l.mu.Unlock()

	fam, ok := l.families[family]
	if !ok {
		return FamilyStat{}
	}
	stat := FamilyStat{
		Family:     fam.family,
		Subject:    fam.subject,
		Generation: fam.generation,
		Issued:     len(fam.tokens),
		Revoked:    fam.revoked,
		Reused:     fam.reused,
	}
	if !fam.revoked {
		for _, record := range fam.tokens {
			if !record.retired {
				stat.Live++
			}
		}
	}
	return stat
}

func (l *RefreshFamilyLedger) ActiveFamilyCount(subject string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	count := 0
	for _, fam := range l.families {
		if fam.subject == subject && !fam.revoked {
			count++
		}
	}
	return count
}

type snapshotToken struct {
	Value      string    `json:"value"`
	Generation int       `json:"generation"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Retired    bool      `json:"retired"`
	RetiredAt  time.Time `json:"retired_at,omitempty"`
	Reused     bool      `json:"reused"`
	ReplacedBy string    `json:"replaced_by,omitempty"`
}

type snapshotFamily struct {
	Family     string          `json:"family"`
	Subject    string          `json:"subject"`
	Generation int             `json:"generation"`
	Revoked    bool            `json:"revoked"`
	Reused     bool            `json:"reused"`
	Tokens     []snapshotToken `json:"tokens"`
}

type snapshotFile struct {
	Version  int              `json:"version"`
	Families []snapshotFamily `json:"families"`
}

func (l *RefreshFamilyLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	families := make([]snapshotFamily, 0, len(l.families))
	for _, fam := range l.families {
		entry := snapshotFamily{
			Family:     fam.family,
			Subject:    fam.subject,
			Generation: fam.generation,
			Revoked:    fam.revoked,
			Reused:     fam.reused,
			Tokens:     make([]snapshotToken, 0, len(fam.tokens)),
		}
		for _, record := range fam.tokens {
			entry.Tokens = append(entry.Tokens, snapshotToken{
				Value:      record.value,
				Generation: record.generation,
				IssuedAt:   record.issuedAt,
				ExpiresAt:  record.expiresAt,
				Retired:    record.retired,
				RetiredAt:  record.retiredAt,
				Reused:     record.reused,
				ReplacedBy: record.replacedBy,
			})
		}
		families = append(families, entry)
	}
	sort.Slice(families, func(i, j int) bool { return families[i].Family < families[j].Family })
	return json.Marshal(snapshotFile{Version: snapshotVersion, Families: families})
}

func (l *RefreshFamilyLedger) Restore(data []byte) error {
	var in snapshotFile
	if err := json.Unmarshal(data, &in); err != nil {
		return ErrBadSnapshot
	}
	if in.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	built := make(map[string]*familyRecord, len(in.Families))
	for _, entry := range in.Families {
		if entry.Family == "" || entry.Subject == "" || len(entry.Tokens) == 0 {
			return ErrBadSnapshot
		}
		if _, exists := built[entry.Family]; exists {
			return ErrBadSnapshot
		}
		if entry.Generation != len(entry.Tokens) {
			return ErrBadSnapshot
		}
		fam := &familyRecord{
			family:     entry.Family,
			subject:    entry.Subject,
			generation: entry.Generation,
			revoked:    entry.Revoked,
			reused:     entry.Reused,
		}
		seen := make(map[string]struct{}, len(entry.Tokens))
		live := 0
		for i, saved := range entry.Tokens {
			if saved.Value == "" || saved.Generation != i+1 {
				return ErrBadSnapshot
			}
			if _, dup := seen[saved.Value]; dup {
				return ErrBadSnapshot
			}
			seen[saved.Value] = struct{}{}
			if !saved.Retired {
				live++
			}
			fam.tokens = append(fam.tokens, &tokenRecord{
				value:      saved.Value,
				generation: saved.Generation,
				issuedAt:   saved.IssuedAt,
				expiresAt:  saved.ExpiresAt,
				retired:    saved.Retired,
				retiredAt:  saved.RetiredAt,
				reused:     saved.Reused,
				replacedBy: saved.ReplacedBy,
			})
		}
		if !entry.Revoked && live != 1 {
			return ErrBadSnapshot
		}
		for _, record := range fam.tokens {
			if record.replacedBy != "" && fam.findToken(record.replacedBy) == nil {
				return ErrBadSnapshot
			}
		}
		built[entry.Family] = fam
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.families = built
	return nil
}
