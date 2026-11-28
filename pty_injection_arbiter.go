package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// PTY states.
const (
	StateActive         = "active"
	StatePendingReclaim = "pending_reclaim"
	StateReleased       = "released"
)

var (
	ErrBlankOwner        = errors.New("owner is required")
	ErrBlankSession      = errors.New("session is required")
	ErrPTYLimit          = errors.New("per-user pty limit reached")
	ErrPTYNotFound       = errors.New("pty not found")
	ErrPTYReleased       = errors.New("pty is released")
	ErrPTYPendingReclaim = errors.New("pty is pending reclaim")
	ErrSessionHeld       = errors.New("controlling session is already attached")
	ErrNotAuthorized     = errors.New("session may not write to this pty")
	ErrWriteTooLarge     = errors.New("write exceeds the per-call limit")
	ErrBadTTL            = errors.New("ticket ttl must be positive")
	ErrTTLTooLong        = errors.New("ticket ttl exceeds the limit")
	ErrTicketLimit       = errors.New("per-pty injection ticket limit reached")
	ErrTicketNotFound    = errors.New("injection ticket not found")
	ErrBadSnapshot       = errors.New("invalid pty snapshot")
)

// Limits caps ptys per user, tickets per pty, ticket lifetime and write size.
type Limits struct {
	MaxPTYPerUser    int
	MaxTicketsPerPTY int
	MaxTicketTTL     time.Duration
	MaxWriteBytes    int
}

// PTY is one pseudo terminal allocated to an owner.
type PTY struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`
	Session   string    `json:"session"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// Ticket is one input injection grant.
type Ticket struct {
	ID        string    `json:"id"`
	PTYID     string    `json:"pty_id"`
	Session   string    `json:"session"`
	ExpiresAt time.Time `json:"expires_at"`
	Revoked   bool      `json:"revoked"`
}

// PtyInjectionArbiter owns pseudo terminals and their injection grants.
type PtyInjectionArbiter struct {
	mu      sync.Mutex
	limits  Limits
	now     time.Time
	session string
	ptys    map[string]*PTY
	tickets map[string]*Ticket
	seq     int64
}

func NewPtyInjectionArbiter(limits Limits) *PtyInjectionArbiter {
	return &PtyInjectionArbiter{
		limits:  limits,
		now:     time.Now(),
		ptys:    map[string]*PTY{},
		tickets: map[string]*Ticket{},
	}
}

func (a *PtyInjectionArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func (a *PtyInjectionArbiter) SetSession(session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.session = strings.TrimSpace(session)
}

func (a *PtyInjectionArbiter) Allocate(owner string) (PTY, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return PTY{}, ErrBlankOwner
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.livePTYCountLocked(owner) >= a.limits.MaxPTYPerUser {
		return PTY{}, ErrPTYLimit
	}

	pty := &PTY{
		ID:        a.nextIDLocked("pty"),
		Owner:     owner,
		State:     StateActive,
		CreatedAt: a.now,
	}
	a.ptys[pty.ID] = pty
	return *pty, nil
}

func (a *PtyInjectionArbiter) Attach(ptyID, session string) error {
	session = strings.TrimSpace(session)
	if session == "" {
		return ErrBlankSession
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok {
		return ErrPTYNotFound
	}
	switch pty.State {
	case StateReleased:
		return ErrPTYReleased
	case StatePendingReclaim:
		return ErrPTYPendingReclaim
	case StateActive:
	default:
		return ErrPTYNotFound
	}

	if pty.Session == "" {
		pty.Session = session
		return nil
	}
	if pty.Session == session {
		return nil
	}
	return ErrSessionHeld
}

func (a *PtyInjectionArbiter) EndSession(session string) []string {
	session = strings.TrimSpace(session)
	ids := make([]string, 0)
	if session == "" {
		return ids
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	for id, pty := range a.ptys {
		if pty.State == StateActive && pty.Session == session {
			pty.State = StatePendingReclaim
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (a *PtyInjectionArbiter) GrantInject(ptyID, to string, ttl time.Duration) (Ticket, error) {
	to = strings.TrimSpace(to)

	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok {
		return Ticket{}, ErrPTYNotFound
	}
	switch pty.State {
	case StateReleased:
		return Ticket{}, ErrPTYReleased
	case StatePendingReclaim:
		return Ticket{}, ErrPTYPendingReclaim
	case StateActive:
	default:
		return Ticket{}, ErrPTYNotFound
	}
	if to == "" {
		return Ticket{}, ErrBlankSession
	}
	if ttl <= 0 {
		return Ticket{}, ErrBadTTL
	}
	if ttl > a.limits.MaxTicketTTL {
		return Ticket{}, ErrTTLTooLong
	}
	if a.activeTicketCountLocked(ptyID) >= a.limits.MaxTicketsPerPTY {
		return Ticket{}, ErrTicketLimit
	}

	ticket := &Ticket{
		ID:        a.nextIDLocked("ticket"),
		PTYID:     ptyID,
		Session:   to,
		ExpiresAt: a.now.Add(ttl),
	}
	a.tickets[ticket.ID] = ticket
	return *ticket, nil
}

func (a *PtyInjectionArbiter) RevokeInject(ticket string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	t, ok := a.tickets[ticket]
	if !ok {
		return ErrTicketNotFound
	}
	t.Revoked = true
	return nil
}

func (a *PtyInjectionArbiter) CanInject(ptyID, from string) bool {
	from = strings.TrimSpace(from)
	if from == "" {
		return false
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok || pty.State != StateActive {
		return false
	}
	return a.canInjectLocked(pty, from)
}

func (a *PtyInjectionArbiter) Write(ptyID string, data []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok {
		return 0, ErrPTYNotFound
	}
	switch pty.State {
	case StateReleased:
		return 0, ErrPTYReleased
	case StatePendingReclaim:
		return 0, ErrPTYPendingReclaim
	case StateActive:
	default:
		return 0, ErrPTYNotFound
	}
	if len(data) > a.limits.MaxWriteBytes {
		return 0, ErrWriteTooLarge
	}
	if pty.Session == "" || a.session == "" {
		return 0, ErrNotAuthorized
	}
	if !a.canInjectLocked(pty, a.session) {
		return 0, ErrNotAuthorized
	}
	return len(data), nil
}

func (a *PtyInjectionArbiter) Release(ptyID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok {
		return ErrPTYNotFound
	}
	if pty.State == StateReleased {
		return nil
	}
	pty.State = StateReleased
	pty.Session = ""
	for _, t := range a.tickets {
		if t.PTYID == ptyID {
			t.Revoked = true
		}
	}
	return nil
}

func (a *PtyInjectionArbiter) PTYInfo(ptyID string) (PTY, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pty, ok := a.ptys[ptyID]
	if !ok {
		return PTY{}, false
	}
	return *pty, true
}

func (a *PtyInjectionArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snap := ptySnapshot{
		Version: ptySnapshotVersion,
		Now:     a.now,
		Session: a.session,
		Seq:     a.seq,
		PTYs:    make([]PTY, 0, len(a.ptys)),
		Tickets: make([]Ticket, 0, len(a.tickets)),
	}
	for _, pty := range a.ptys {
		snap.PTYs = append(snap.PTYs, *pty)
	}
	for _, ticket := range a.tickets {
		snap.Tickets = append(snap.Tickets, *ticket)
	}
	sort.Slice(snap.PTYs, func(i, j int) bool { return snap.PTYs[i].ID < snap.PTYs[j].ID })
	sort.Slice(snap.Tickets, func(i, j int) bool { return snap.Tickets[i].ID < snap.Tickets[j].ID })

	return json.Marshal(snap)
}

func (a *PtyInjectionArbiter) Restore(data []byte) error {
	var snap ptySnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != ptySnapshotVersion || snap.Seq < 0 || snap.PTYs == nil || snap.Tickets == nil {
		return ErrBadSnapshot
	}

	ptys := make(map[string]*PTY, len(snap.PTYs))
	liveByOwner := make(map[string]int)
	for _, src := range snap.PTYs {
		id := strings.TrimSpace(src.ID)
		owner := strings.TrimSpace(src.Owner)
		if id == "" || owner == "" || !validPTYState(src.State) {
			return ErrBadSnapshot
		}
		if _, exists := ptys[id]; exists {
			return ErrBadSnapshot
		}

		pty := src
		pty.ID = id
		pty.Owner = owner
		pty.Session = strings.TrimSpace(src.Session)
		if pty.State == StateReleased {
			pty.Session = ""
		} else {
			liveByOwner[owner]++
			if liveByOwner[owner] > a.limits.MaxPTYPerUser {
				return ErrBadSnapshot
			}
		}
		ptys[id] = &pty
	}

	tickets := make(map[string]*Ticket, len(snap.Tickets))
	activeByPTY := make(map[string]int)
	for _, src := range snap.Tickets {
		id := strings.TrimSpace(src.ID)
		ptyID := strings.TrimSpace(src.PTYID)
		session := strings.TrimSpace(src.Session)
		if id == "" || ptyID == "" || session == "" {
			return ErrBadSnapshot
		}
		if _, exists := tickets[id]; exists {
			return ErrBadSnapshot
		}
		if _, exists := ptys[ptyID]; !exists {
			return ErrBadSnapshot
		}

		ticket := src
		ticket.ID = id
		ticket.PTYID = ptyID
		ticket.Session = session
		tickets[id] = &ticket
		if ticketValidAt(&ticket, snap.Now) {
			activeByPTY[ptyID]++
			if activeByPTY[ptyID] > a.limits.MaxTicketsPerPTY {
				return ErrBadSnapshot
			}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = snap.Now
	a.session = strings.TrimSpace(snap.Session)
	a.seq = snap.Seq
	a.ptys = ptys
	a.tickets = tickets
	return nil
}

const ptySnapshotVersion = 1

type ptySnapshot struct {
	Version int       `json:"version"`
	Now     time.Time `json:"now"`
	Session string    `json:"session"`
	Seq     int64     `json:"seq"`
	PTYs    []PTY     `json:"ptys"`
	Tickets []Ticket  `json:"tickets"`
}

func validPTYState(state string) bool {
	switch state {
	case StateActive, StatePendingReclaim, StateReleased:
		return true
	default:
		return false
	}
}

func (a *PtyInjectionArbiter) livePTYCountLocked(owner string) int {
	count := 0
	for _, pty := range a.ptys {
		if pty.Owner == owner && pty.State != StateReleased {
			count++
		}
	}
	return count
}

func (a *PtyInjectionArbiter) nextIDLocked(prefix string) string {
	for {
		a.seq++
		id := fmt.Sprintf("%s-%020d", prefix, a.seq)
		switch prefix {
		case "pty":
			if _, exists := a.ptys[id]; !exists {
				return id
			}
		case "ticket":
			if _, exists := a.tickets[id]; !exists {
				return id
			}
		default:
			return id
		}
	}
}

func ticketValidAt(ticket *Ticket, now time.Time) bool {
	return ticket != nil && !ticket.Revoked && now.Before(ticket.ExpiresAt)
}

func (a *PtyInjectionArbiter) activeTicketCountLocked(ptyID string) int {
	count := 0
	for _, ticket := range a.tickets {
		if ticket.PTYID == ptyID && ticketValidAt(ticket, a.now) {
			count++
		}
	}
	return count
}

func (a *PtyInjectionArbiter) canInjectLocked(pty *PTY, from string) bool {
	if pty.Session == from {
		return true
	}
	for _, ticket := range a.tickets {
		if ticket.PTYID == pty.ID && ticket.Session == from && ticketValidAt(ticket, a.now) {
			return true
		}
	}
	return false
}
