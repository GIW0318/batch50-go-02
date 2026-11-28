package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidUser     = errors.New("invalid user")
	ErrInvalidReason   = errors.New("invalid rotation reason")
	ErrInvalidOp       = errors.New("unknown operation")
	ErrSessionNotFound = errors.New("session not found")
	ErrSessionClosed   = errors.New("session closed")
	ErrQuotaExceeded   = errors.New("session quota exceeded")
	ErrBadSnapshot     = errors.New("malformed snapshot payload")
)

const (
	SessionActive   = "active"
	SessionDraining = "draining"
	SessionClosed   = "closed"
	SessionRevoked  = "revoked"

	OpRead  = "read"
	OpWrite = "write"

	ReasonPrivilegeChange = "privilege_change"
	ReasonPasswordChange  = "password_change"
	ReasonRevoked         = "revoked"

	DenyWriteForbidden   = "write_forbidden"
	DenySessionClosed    = "session_closed"
	DenyUnknownOperation = "unknown_operation"

	snapshotVersion = 1
)

type Attrs struct {
	Roles      []string
	Privileged bool
}

type Session struct {
	ID         string
	UserID     string
	Generation int
	State      string
	Attrs      Attrs
	CreatedAt  time.Time
	RotatedAt  time.Time
}

type Decision struct {
	Allowed    bool
	Reason     string
	SessionID  string
	AuditID    string
	Generation int
}

type Drain struct {
	SessionID string
	UserID    string
	StartedAt time.Time
	Until     time.Time
	Completed bool
	ReadOnly  bool
}

type FenceConfig struct {
	MaxActivePerUser int
	DrainWindow      time.Duration
}

type sessionRecord struct {
	ID             string
	UserID         string
	Generation     int
	State          string
	Attrs          Attrs
	CreatedAt      time.Time
	RotatedAt      time.Time
	DrainStart     time.Time
	DrainUntil     time.Time
	DrainCompleted bool
	Successor      string
}

type SessionRotationFence struct {
	mu      sync.Mutex
	cfg     FenceConfig
	now     time.Time
	seq     int
	records map[string]*sessionRecord
}

func NewSessionRotationFence(cfg FenceConfig) *SessionRotationFence {
	return &SessionRotationFence{
		cfg:     cfg,
		now:     time.Now(),
		records: make(map[string]*sessionRecord),
	}
}

func (f *SessionRotationFence) SetNow(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

func (f *SessionRotationFence) Create(userID string, attrs Attrs) (Session, error) {
	if strings.TrimSpace(userID) == "" {
		return Session{}, ErrInvalidUser
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.activeCountLocked(userID) >= f.cfg.MaxActivePerUser {
		return Session{}, ErrQuotaExceeded
	}

	record := &sessionRecord{
		ID:         f.nextIDLocked(),
		UserID:     userID,
		Generation: 1,
		State:      SessionActive,
		Attrs:      cloneAttrs(attrs),
		CreatedAt:  f.now,
	}
	f.records[record.ID] = record
	return record.toSession(), nil
}

func (f *SessionRotationFence) Rotate(sessionID, reason string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.records[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return Session{}, ErrInvalidReason
	}

	if record.State != SessionActive {
		if record.Successor != "" {
			if successor, exists := f.records[record.Successor]; exists {
				return successor.toSession(), ErrSessionClosed
			}
		}
		return record.toSession(), ErrSessionClosed
	}

	activeOthers := f.activeCountLocked(record.UserID) - 1
	if activeOthers+1 > f.cfg.MaxActivePerUser {
		return Session{}, ErrQuotaExceeded
	}

	newRecord := &sessionRecord{
		ID:         f.nextIDLocked(),
		UserID:     record.UserID,
		Generation: record.Generation + 1,
		State:      SessionActive,
		Attrs:      cloneAttrs(record.Attrs),
		CreatedAt:  f.now,
		RotatedAt:  f.now,
	}

	record.State = SessionDraining
	record.RotatedAt = f.now
	record.DrainStart = f.now
	record.DrainUntil = f.now.Add(f.cfg.DrainWindow)
	record.DrainCompleted = false
	record.Successor = newRecord.ID

	f.records[newRecord.ID] = newRecord
	return newRecord.toSession(), nil
}

func (f *SessionRotationFence) Authorize(sessionID, op string) (Decision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.records[sessionID]
	if !ok {
		return Decision{}, ErrSessionNotFound
	}

	decision := Decision{
		SessionID:  record.ID,
		AuditID:    record.ID,
		Generation: record.Generation,
	}

	if op != OpRead && op != OpWrite {
		decision.Allowed = false
		decision.Reason = DenyUnknownOperation
		return decision, ErrInvalidOp
	}

	if record.State == SessionDraining && !f.now.Before(record.DrainUntil) {
		record.State = SessionClosed
		record.DrainCompleted = true
	}

	switch record.State {
	case SessionActive:
		decision.Allowed = true
	case SessionDraining:
		if op == OpWrite {
			decision.Allowed = false
			decision.Reason = DenyWriteForbidden
		} else {
			decision.Allowed = true
		}
	default:
		decision.Allowed = false
		decision.Reason = DenySessionClosed
	}
	return decision, nil
}

func (f *SessionRotationFence) DrainState(sessionID string) (Drain, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.records[sessionID]
	if !ok {
		return Drain{}, ErrSessionNotFound
	}

	terminal := record.State == SessionClosed ||
		record.State == SessionRevoked ||
		record.DrainCompleted

	return Drain{
		SessionID: record.ID,
		UserID:    record.UserID,
		StartedAt: record.DrainStart,
		Until:     record.DrainUntil,
		Completed: terminal,
		ReadOnly:  record.State != SessionActive,
	}, nil
}

func (f *SessionRotationFence) CompleteDrain(sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.records[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if record.State == SessionDraining {
		record.State = SessionClosed
		record.DrainCompleted = true
	}
	return nil
}

func (f *SessionRotationFence) RevokeUser(userID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	revoked := 0
	for _, record := range f.records {
		if record.UserID != userID {
			continue
		}
		if record.State != SessionActive && record.State != SessionDraining {
			continue
		}
		record.State = SessionRevoked
		record.DrainCompleted = true
		revoked++
	}
	return revoked
}

func (f *SessionRotationFence) Lookup(sessionID string) (Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.records[sessionID]
	if !ok {
		return Session{}, false
	}
	return record.toSession(), true
}

func (f *SessionRotationFence) ActiveCount(userID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.activeCountLocked(userID)
}

func (f *SessionRotationFence) ExpireDrains() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	expired := 0
	for _, record := range f.records {
		if record.State != SessionDraining {
			continue
		}
		if !f.now.Before(record.DrainUntil) {
			record.State = SessionClosed
			record.DrainCompleted = true
			expired++
		}
	}
	return expired
}

type snapshotFile struct {
	Version  int               `json:"version"`
	Now      time.Time         `json:"now"`
	Seq      int               `json:"seq"`
	Sessions []snapshotSession `json:"sessions"`
}

type snapshotSession struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	Generation     int       `json:"generation"`
	State          string    `json:"state"`
	Attrs          Attrs     `json:"attrs"`
	CreatedAt      time.Time `json:"created_at"`
	RotatedAt      time.Time `json:"rotated_at"`
	DrainStart     time.Time `json:"drain_start"`
	DrainUntil     time.Time `json:"drain_until"`
	DrainCompleted bool      `json:"drain_completed"`
	Successor      string    `json:"successor"`
}

func (f *SessionRotationFence) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	payload := snapshotFile{
		Version:  snapshotVersion,
		Now:      f.now,
		Seq:      f.seq,
		Sessions: make([]snapshotSession, 0, len(f.records)),
	}
	for _, record := range f.records {
		payload.Sessions = append(payload.Sessions, snapshotSession{
			ID:             record.ID,
			UserID:         record.UserID,
			Generation:     record.Generation,
			State:          record.State,
			Attrs:          cloneAttrs(record.Attrs),
			CreatedAt:      record.CreatedAt,
			RotatedAt:      record.RotatedAt,
			DrainStart:     record.DrainStart,
			DrainUntil:     record.DrainUntil,
			DrainCompleted: record.DrainCompleted,
			Successor:      record.Successor,
		})
	}

	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (f *SessionRotationFence) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotFile
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion || payload.Now.IsZero() {
		return ErrBadSnapshot
	}

	restored := make(map[string]*sessionRecord, len(payload.Sessions))
	maxSeq := 0
	for _, entry := range payload.Sessions {
		if entry.ID == "" || entry.UserID == "" || entry.Generation < 1 {
			return ErrBadSnapshot
		}
		if !validState(entry.State) {
			return ErrBadSnapshot
		}
		if entry.CreatedAt.IsZero() {
			return ErrBadSnapshot
		}
		if _, exists := restored[entry.ID]; exists {
			return ErrBadSnapshot
		}
		if entry.Successor != "" {
			if _, referenced := findSnapshotSession(payload.Sessions, entry.Successor); !referenced {
				return ErrBadSnapshot
			}
		}
		restored[entry.ID] = &sessionRecord{
			ID:             entry.ID,
			UserID:         entry.UserID,
			Generation:     entry.Generation,
			State:          entry.State,
			Attrs:          cloneAttrs(entry.Attrs),
			CreatedAt:      entry.CreatedAt,
			RotatedAt:      entry.RotatedAt,
			DrainStart:     entry.DrainStart,
			DrainUntil:     entry.DrainUntil,
			DrainCompleted: entry.DrainCompleted,
			Successor:      entry.Successor,
		}
		if n := idSequence(entry.ID); n > maxSeq {
			maxSeq = n
		}
	}
	if payload.Seq > maxSeq {
		maxSeq = payload.Seq
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = payload.Now
	f.seq = maxSeq
	f.records = restored
	return nil
}

func (f *SessionRotationFence) activeCountLocked(userID string) int {
	count := 0
	for _, record := range f.records {
		if record.UserID == userID && record.State == SessionActive {
			count++
		}
	}
	return count
}

func (f *SessionRotationFence) nextIDLocked() string {
	f.seq++
	return fmt.Sprintf("sess-%d", f.seq)
}

func (r *sessionRecord) toSession() Session {
	return Session{
		ID:         r.ID,
		UserID:     r.UserID,
		Generation: r.Generation,
		State:      r.State,
		Attrs:      cloneAttrs(r.Attrs),
		CreatedAt:  r.CreatedAt,
		RotatedAt:  r.RotatedAt,
	}
}

func cloneAttrs(attrs Attrs) Attrs {
	roles := attrs.Roles
	if roles != nil {
		roles = append([]string(nil), roles...)
	}
	return Attrs{Roles: roles, Privileged: attrs.Privileged}
}

func validState(state string) bool {
	switch state {
	case SessionActive, SessionDraining, SessionClosed, SessionRevoked:
		return true
	default:
		return false
	}
}

func findSnapshotSession(sessions []snapshotSession, id string) (snapshotSession, bool) {
	for _, session := range sessions {
		if session.ID == id {
			return session, true
		}
	}
	return snapshotSession{}, false
}

func idSequence(id string) int {
	var seq int
	if _, err := fmt.Sscanf(id, "sess-%d", &seq); err != nil {
		return 0
	}
	return seq
}
