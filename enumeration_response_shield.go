package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlankIdentifier = errors.New("identifier is required")
	ErrLatencyBudget   = errors.New("latency budget out of range")
	ErrBadSnapshot     = errors.New("invalid shield snapshot")
)

const (
	EntryRegister = "register"
	EntryReset    = "reset"
	EntryLogin    = "login"
)

const (
	ShieldStatusOK      = "ok"
	ShieldStatusInvalid = "invalid"
)

// Verdict is the single outward answer shared by every entry point.
type Verdict struct {
	Accepted          bool
	Status            string
	WorkUnits         int
	RetryAfterSeconds int
}

// AuditEntry is the internal record that never leaves the service.
type AuditEntry struct {
	Identifier string
	Entry      string
	Exists     bool
	Throttled  bool
	Failures   int
	Locked     bool
	WorkUnits  int
	At         time.Time
}

// ShieldConfig carries the window and tail limits.
type ShieldConfig struct {
	Window               time.Duration
	MaxRequestsPerWindow int
	MaxAuditTail         int
	BaseWorkUnits        int
	MaxWorkUnits         int
	MaxLoginFailures     int
}

type identifierState struct {
	registered  bool
	windowStart time.Time
	windowCount int
	failures    int
	locked      bool
}

// EnumerationResponseShield unifies register, reset and login responses.
type EnumerationResponseShield struct {
	cfg         ShieldConfig
	mu          sync.Mutex
	now         time.Time
	identifiers map[string]*identifierState
	audit       []AuditEntry
	budget      int
}

func NewEnumerationResponseShield(cfg ShieldConfig) *EnumerationResponseShield {
	return &EnumerationResponseShield{
		cfg:         cfg,
		now:         time.Now(),
		identifiers: make(map[string]*identifierState),
		budget:      cfg.BaseWorkUnits,
	}
}

func (s *EnumerationResponseShield) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

func (s *EnumerationResponseShield) RegisterIdentifier(identifier string) error {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return ErrBlankIdentifier
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stateLocked(identifier).registered = true
	return nil
}

func (s *EnumerationResponseShield) CheckRegister(identifier string) Verdict {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return invalidVerdict()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requestLocked(identifier, EntryRegister)
}

func (s *EnumerationResponseShield) RequestReset(identifier string) (Verdict, error) {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return Verdict{}, ErrBlankIdentifier
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requestLocked(identifier, EntryReset), nil
}

func (s *EnumerationResponseShield) ObserveLogin(identifier string, ok bool) error {
	identifier, valid := normalizeIdentifier(identifier)
	if !valid {
		return ErrBlankIdentifier
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.stateLocked(identifier)
	if ok {
		state.failures = 0
		state.locked = false
	} else {
		state.failures++
		if state.failures >= s.cfg.MaxLoginFailures {
			state.locked = true
		}
	}

	s.auditLocked(AuditEntry{
		Identifier: identifier,
		Entry:      EntryLogin,
		Exists:     state.registered,
		Failures:   state.failures,
		Locked:     state.locked,
		WorkUnits:  s.budget,
		At:         s.now,
	})
	return nil
}

func (s *EnumerationResponseShield) SetLatencyBudget(units int) error {
	if units <= 0 || units > s.cfg.MaxWorkUnits {
		return ErrLatencyBudget
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.budget = units
	return nil
}

func (s *EnumerationResponseShield) Throttle(identifier string) bool {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state, found := s.identifiers[identifier]
	if !found {
		return false
	}
	s.rollWindowLocked(state, s.now)
	return state.windowCount >= s.cfg.MaxRequestsPerWindow
}

func (s *EnumerationResponseShield) WindowCount(identifier string) int {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state, found := s.identifiers[identifier]
	if !found {
		return 0
	}
	s.rollWindowLocked(state, s.now)
	return state.windowCount
}

func (s *EnumerationResponseShield) Locked(identifier string) bool {
	identifier, ok := normalizeIdentifier(identifier)
	if !ok {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state, found := s.identifiers[identifier]
	return found && state.locked
}

func (s *EnumerationResponseShield) AuditTail(n int) []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()

	if n <= 0 {
		return []AuditEntry{}
	}
	if n > s.cfg.MaxAuditTail {
		n = s.cfg.MaxAuditTail
	}
	if n <= 0 {
		return []AuditEntry{}
	}
	if n > len(s.audit) {
		n = len(s.audit)
	}

	tail := make([]AuditEntry, n)
	for i := 0; i < n; i++ {
		tail[i] = s.audit[len(s.audit)-1-i]
	}
	return tail
}

func (s *EnumerationResponseShield) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := shieldSnapshotState{
		Budget:      s.budget,
		Identifiers: make(map[string]shieldSnapshotIdentifier, len(s.identifiers)),
		Audit:       append([]AuditEntry(nil), s.audit...),
	}
	for identifier, current := range s.identifiers {
		state.Identifiers[identifier] = shieldSnapshotIdentifier{
			Registered:  current.registered,
			WindowStart: current.windowStart,
			WindowCount: current.windowCount,
			Failures:    current.failures,
			Locked:      current.locked,
		}
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(payload)
	return json.Marshal(shieldSnapshotEnvelope{
		Version:  shieldSnapshotVersion,
		Payload:  payload,
		Checksum: hex.EncodeToString(digest[:]),
	})
}

func (s *EnumerationResponseShield) Restore(data []byte) error {
	var envelope shieldSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != shieldSnapshotVersion || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	expected, err := hex.DecodeString(envelope.Checksum)
	if err != nil || len(expected) != sha256.Size {
		return ErrBadSnapshot
	}
	actual := sha256.Sum256(envelope.Payload)
	if !bytes.Equal(expected, actual[:]) {
		return ErrBadSnapshot
	}

	var state shieldSnapshotState
	if err := json.Unmarshal(envelope.Payload, &state); err != nil {
		return ErrBadSnapshot
	}
	identifiers, audit, err := s.validateSnapshot(state)
	if err != nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.identifiers = identifiers
	s.audit = audit
	s.budget = state.Budget
	return nil
}

const shieldSnapshotVersion = 1

type shieldSnapshotEnvelope struct {
	Version  int             `json:"version"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

type shieldSnapshotState struct {
	Budget      int                                 `json:"budget"`
	Identifiers map[string]shieldSnapshotIdentifier `json:"identifiers"`
	Audit       []AuditEntry                        `json:"audit"`
}

type shieldSnapshotIdentifier struct {
	Registered  bool      `json:"registered"`
	WindowStart time.Time `json:"window_start"`
	WindowCount int       `json:"window_count"`
	Failures    int       `json:"failures"`
	Locked      bool      `json:"locked"`
}

func normalizeIdentifier(identifier string) (string, bool) {
	identifier = strings.TrimSpace(identifier)
	return identifier, identifier != ""
}

func invalidVerdict() Verdict {
	return Verdict{
		Accepted:          false,
		Status:            ShieldStatusInvalid,
		WorkUnits:         0,
		RetryAfterSeconds: 0,
	}
}

func uniformVerdict(workUnits int) Verdict {
	return Verdict{
		Accepted:          true,
		Status:            ShieldStatusOK,
		WorkUnits:         workUnits,
		RetryAfterSeconds: 0,
	}
}

func (s *EnumerationResponseShield) stateLocked(identifier string) *identifierState {
	state := s.identifiers[identifier]
	if state == nil {
		state = &identifierState{}
		s.identifiers[identifier] = state
	}
	return state
}

func (s *EnumerationResponseShield) requestLocked(identifier, entry string) Verdict {
	state := s.stateLocked(identifier)
	s.rollWindowLocked(state, s.now)

	throttled := false
	if state.windowCount >= s.cfg.MaxRequestsPerWindow {
		throttled = true
	} else {
		state.windowCount++
	}

	s.auditLocked(AuditEntry{
		Identifier: identifier,
		Entry:      entry,
		Exists:     state.registered,
		Throttled:  throttled,
		Failures:   state.failures,
		Locked:     state.locked,
		WorkUnits:  s.budget,
		At:         s.now,
	})
	return uniformVerdict(s.budget)
}

func (s *EnumerationResponseShield) rollWindowLocked(state *identifierState, now time.Time) {
	if state.windowStart.IsZero() || s.cfg.Window <= 0 || !now.Before(state.windowStart.Add(s.cfg.Window)) {
		state.windowStart = now
		state.windowCount = 0
	}
}

func (s *EnumerationResponseShield) auditLocked(entry AuditEntry) {
	limit := s.cfg.MaxAuditTail
	if limit <= 0 {
		s.audit = nil
		return
	}
	if len(s.audit) >= limit {
		s.audit = s.audit[len(s.audit)-limit+1:]
	}
	s.audit = append(s.audit, entry)
}

func (s *EnumerationResponseShield) validateSnapshot(state shieldSnapshotState) (map[string]*identifierState, []AuditEntry, error) {
	if state.Budget <= 0 || state.Budget > s.cfg.MaxWorkUnits {
		return nil, nil, ErrBadSnapshot
	}
	if s.cfg.MaxAuditTail <= 0 {
		if len(state.Audit) != 0 {
			return nil, nil, ErrBadSnapshot
		}
	} else if len(state.Audit) > s.cfg.MaxAuditTail {
		return nil, nil, ErrBadSnapshot
	}

	identifiers := make(map[string]*identifierState, len(state.Identifiers))
	for identifier, stored := range state.Identifiers {
		normalized, ok := normalizeIdentifier(identifier)
		if !ok || normalized != identifier {
			return nil, nil, ErrBadSnapshot
		}
		if stored.WindowCount < 0 || stored.Failures < 0 {
			return nil, nil, ErrBadSnapshot
		}
		if stored.WindowCount > s.cfg.MaxRequestsPerWindow {
			return nil, nil, ErrBadSnapshot
		}
		if stored.WindowCount > 0 && stored.WindowStart.IsZero() {
			return nil, nil, ErrBadSnapshot
		}
		if s.cfg.MaxLoginFailures > 0 && stored.Locked != (stored.Failures >= s.cfg.MaxLoginFailures) {
			return nil, nil, ErrBadSnapshot
		}
		identifiers[identifier] = &identifierState{
			registered:  stored.Registered,
			windowStart: stored.WindowStart,
			windowCount: stored.WindowCount,
			failures:    stored.Failures,
			locked:      stored.Locked,
		}
	}

	audit := make([]AuditEntry, len(state.Audit))
	copy(audit, state.Audit)
	for _, entry := range audit {
		normalized, ok := normalizeIdentifier(entry.Identifier)
		if !ok || normalized != entry.Identifier {
			return nil, nil, ErrBadSnapshot
		}
		switch entry.Entry {
		case EntryRegister, EntryReset, EntryLogin:
		default:
			return nil, nil, ErrBadSnapshot
		}
		if entry.Failures < 0 || entry.WorkUnits < 0 || entry.WorkUnits > s.cfg.MaxWorkUnits {
			return nil, nil, ErrBadSnapshot
		}
	}
	return identifiers, audit, nil
}
