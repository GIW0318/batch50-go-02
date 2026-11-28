package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"
)

const (
	MethodNoAuth   uint8 = 0x00
	MethodUserPass uint8 = 0x02
)

const (
	AssocConnect = "connect"
	AssocUDP     = "udp"
)

const (
	StatePending = "pending"
	StateActive  = "active"
	StatePaused  = "paused"
	StateClosed  = "closed"
)

const (
	addrIPv4   byte = 0x01
	addrDomain byte = 0x03
	addrIPv6   byte = 0x04

	maxDomainLength = 255
	snapshotVersion = 1

	closeExplicit = "explicit"
	closeExpired  = "expired"
)

var (
	ErrNoAcceptableMethod = errors.New("no acceptable authentication method")
	ErrHandshakeOrder     = errors.New("handshake step out of order")
	ErrAuthRejected       = errors.New("authentication rejected")
	ErrAddressInvalid     = errors.New("invalid address")
	ErrAddressType        = errors.New("unsupported address type")
	ErrAssociationLimit   = errors.New("association limit reached")
	ErrTargetLimit        = errors.New("udp target limit reached")
	ErrAssocNotFound      = errors.New("association not found")
	ErrAssocClosed        = errors.New("association closed")
	ErrAssocPaused        = errors.New("association paused")
	ErrAssocExpired       = errors.New("association lease expired")
	ErrNotUDPAssociation  = errors.New("association is not udp")
	ErrBadSnapshot        = errors.New("invalid snapshot")
)

type LedgerConfig struct {
	RequireAuth     bool
	Users           map[string]string
	MaxAssocPerUser int
	MaxUDPTargets   int
	LeaseTTL        time.Duration
}

type Method struct {
	Code uint8
	Name string
}

type Addr struct {
	Type byte
	Host string
	Port uint16
}

type Assoc struct {
	ID        string
	Kind      string
	State     string
	User      string
	Client    Addr
	Target    Addr
	ExpiresAt time.Time
}

type AssocState struct {
	ID        string
	Kind      string
	State     string
	Targets   int
	ExpiresAt time.Time
}

type LedgerStats struct {
	Users   int
	Connect int
	UDP     int
	Closed  int
}

type assocRecord struct {
	Assoc
	targets      map[string]struct{}
	closedReason string
}

type Socks5AssociationLedger struct {
	mu sync.Mutex

	cfg LedgerConfig
	now time.Time

	greeted       bool
	method        Method
	authenticated bool
	user          string

	assocs       map[string]*assocRecord
	activeByUser map[string]int
	seenUsers    map[string]struct{}
	stats        LedgerStats
	nextID       uint64
}

func NewSocks5AssociationLedger(cfg LedgerConfig) *Socks5AssociationLedger {
	if cfg.Users != nil {
		users := make(map[string]string, len(cfg.Users))
		for user, pass := range cfg.Users {
			users[user] = pass
		}
		cfg.Users = users
	}
	return &Socks5AssociationLedger{
		cfg:          cfg,
		assocs:       make(map[string]*assocRecord),
		activeByUser: make(map[string]int),
		seenUsers:    make(map[string]struct{}),
		nextID:       1,
	}
}

func (l *Socks5AssociationLedger) initLocked() {
	if l.assocs == nil {
		l.assocs = make(map[string]*assocRecord)
	}
	if l.activeByUser == nil {
		l.activeByUser = make(map[string]int)
	}
	if l.seenUsers == nil {
		l.seenUsers = make(map[string]struct{})
	}
	if l.nextID == 0 {
		l.nextID = 1
	}
}

func (l *Socks5AssociationLedger) clearSessionLocked() {
	l.greeted = false
	l.method = Method{}
	l.authenticated = false
	l.user = ""
}

func (l *Socks5AssociationLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

func (l *Socks5AssociationLedger) Greet(methods []byte) (Method, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	hasNoAuth := false
	hasUserPass := false
	for _, method := range methods {
		switch method {
		case MethodNoAuth:
			hasNoAuth = true
		case MethodUserPass:
			hasUserPass = true
		}
	}

	l.clearSessionLocked()
	switch {
	case !l.cfg.RequireAuth && hasNoAuth:
		l.greeted = true
		l.method = Method{Code: MethodNoAuth, Name: "no-auth"}
		l.authenticated = true
	case hasUserPass:
		l.greeted = true
		l.method = Method{Code: MethodUserPass, Name: "user-pass"}
	default:
		return Method{}, ErrNoAcceptableMethod
	}
	return l.method, nil
}

func (l *Socks5AssociationLedger) Authenticate(user, pass string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	if !l.greeted || l.method.Code != MethodUserPass {
		return ErrHandshakeOrder
	}

	expected, ok := l.cfg.Users[user]
	if !ok || expected != pass {
		l.authenticated = false
		l.user = ""
		return ErrAuthRejected
	}

	l.authenticated = true
	l.user = user
	return nil
}

func validateAddr(addr Addr) error {
	switch addr.Type {
	case addrIPv4, addrIPv6:
		if addr.Host == "" {
			return ErrAddressInvalid
		}
	case addrDomain:
		if addr.Host == "" {
			return ErrAddressInvalid
		}
		if len(addr.Host) > maxDomainLength {
			return ErrAddressType
		}
	default:
		return ErrAddressType
	}
	return nil
}

func (l *Socks5AssociationLedger) requireReadyLocked() error {
	if !l.greeted || !l.authenticated {
		return ErrHandshakeOrder
	}
	return nil
}

func (l *Socks5AssociationLedger) canCreateLocked() error {
	if l.cfg.MaxAssocPerUser <= 0 || l.activeByUser[l.user] >= l.cfg.MaxAssocPerUser {
		return ErrAssociationLimit
	}
	return nil
}

func (l *Socks5AssociationLedger) createLocked(kind string, target, client Addr) Assoc {
	id := fmt.Sprintf("assoc-%d", l.nextID)
	l.nextID++

	record := &assocRecord{
		Assoc: Assoc{
			ID:        id,
			Kind:      kind,
			State:     StateActive,
			User:      l.user,
			Client:    client,
			Target:    target,
			ExpiresAt: l.now.Add(l.cfg.LeaseTTL),
		},
		targets: make(map[string]struct{}),
	}
	l.assocs[id] = record
	l.activeByUser[l.user]++
	if _, seen := l.seenUsers[l.user]; !seen {
		l.seenUsers[l.user] = struct{}{}
		l.stats.Users++
	}
	if kind == AssocConnect {
		l.stats.Connect++
	} else {
		l.stats.UDP++
	}
	return record.Assoc
}

func (l *Socks5AssociationLedger) pauseChangedUDPClientsLocked(client Addr) {
	for _, record := range l.assocs {
		if record.User != l.user || record.Kind != AssocUDP || record.State != StateActive {
			continue
		}
		if record.Client != client {
			record.State = StatePaused
		}
	}
}

func (l *Socks5AssociationLedger) Connect(addr Addr) (Assoc, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	if err := l.requireReadyLocked(); err != nil {
		return Assoc{}, err
	}
	if err := validateAddr(addr); err != nil {
		return Assoc{}, err
	}
	if err := l.canCreateLocked(); err != nil {
		return Assoc{}, err
	}
	return l.createLocked(AssocConnect, addr, Addr{}), nil
}

func (l *Socks5AssociationLedger) AssociateUDP(addr Addr) (Assoc, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	if err := l.requireReadyLocked(); err != nil {
		return Assoc{}, err
	}
	if err := validateAddr(addr); err != nil {
		return Assoc{}, err
	}
	if err := l.canCreateLocked(); err != nil {
		return Assoc{}, err
	}

	l.pauseChangedUDPClientsLocked(addr)
	return l.createLocked(AssocUDP, Addr{}, addr), nil
}

func udpTargetKey(pkt []byte) string {
	if len(pkt) < 4 || pkt[0] != 0 || pkt[1] != 0 || pkt[2] != 0 {
		return string(pkt)
	}

	switch pkt[3] {
	case addrIPv4:
		if len(pkt) < 10 {
			return string(pkt)
		}
		host := net.IP(pkt[4:8]).String()
		port := binary.BigEndian.Uint16(pkt[8:10])
		return fmt.Sprintf("ipv4:%s:%d", host, port)
	case addrDomain:
		if len(pkt) < 5 {
			return string(pkt)
		}
		length := int(pkt[4])
		if len(pkt) < 5+length+2 {
			return string(pkt)
		}
		host := string(pkt[5 : 5+length])
		port := binary.BigEndian.Uint16(pkt[5+length : 5+length+2])
		return fmt.Sprintf("domain:%s:%d", host, port)
	case addrIPv6:
		if len(pkt) < 22 {
			return string(pkt)
		}
		host := net.IP(pkt[4:20]).String()
		port := binary.BigEndian.Uint16(pkt[20:22])
		return fmt.Sprintf("ipv6:%s:%d", host, port)
	default:
		return string(pkt)
	}
}

func (l *Socks5AssociationLedger) Forward(assocID string, pkt []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	record, ok := l.assocs[assocID]
	if !ok {
		return ErrAssocNotFound
	}
	if record.State == StateClosed {
		if record.closedReason == closeExpired {
			return ErrAssocExpired
		}
		return ErrAssocClosed
	}
	if record.Kind != AssocUDP {
		return ErrNotUDPAssociation
	}
	if !l.now.Before(record.ExpiresAt) {
		return ErrAssocExpired
	}
	if record.State == StatePaused {
		return ErrAssocPaused
	}

	if record.targets == nil {
		record.targets = make(map[string]struct{})
	}
	target := udpTargetKey(pkt)
	if _, exists := record.targets[target]; exists {
		return nil
	}
	if l.cfg.MaxUDPTargets <= 0 || len(record.targets) >= l.cfg.MaxUDPTargets {
		return ErrTargetLimit
	}
	record.targets[target] = struct{}{}
	return nil
}

func (l *Socks5AssociationLedger) closeLocked(record *assocRecord, reason string) {
	if record.State == StateClosed {
		return
	}
	record.State = StateClosed
	record.closedReason = reason
	if count := l.activeByUser[record.User]; count <= 1 {
		delete(l.activeByUser, record.User)
	} else {
		l.activeByUser[record.User] = count - 1
	}
	l.stats.Closed++
}

func (l *Socks5AssociationLedger) Close(assocID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	record, ok := l.assocs[assocID]
	if !ok {
		return ErrAssocNotFound
	}
	l.closeLocked(record, closeExplicit)
	return nil
}

func (l *Socks5AssociationLedger) State(assocID string) AssocState {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	record, ok := l.assocs[assocID]
	if !ok {
		return AssocState{}
	}
	return AssocState{
		ID:        record.ID,
		Kind:      record.Kind,
		State:     record.State,
		Targets:   len(record.targets),
		ExpiresAt: record.ExpiresAt,
	}
}

func (l *Socks5AssociationLedger) Reap(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	reaped := 0
	for _, record := range l.assocs {
		if record.State == StateClosed || now.Before(record.ExpiresAt) {
			continue
		}
		l.closeLocked(record, closeExpired)
		reaped++
	}
	return reaped
}

func (l *Socks5AssociationLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats
}

type snapshotEnvelope struct {
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	State    json.RawMessage `json:"state"`
}

type snapshotSession struct {
	Greeted       bool   `json:"greeted"`
	Method        Method `json:"method"`
	Authenticated bool   `json:"authenticated"`
	User          string `json:"user"`
}

type snapshotAssoc struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	State        string    `json:"state"`
	User         string    `json:"user"`
	Client       Addr      `json:"client"`
	Target       Addr      `json:"target"`
	ExpiresAt    time.Time `json:"expires_at"`
	Targets      []string  `json:"targets,omitempty"`
	ClosedReason string    `json:"closed_reason,omitempty"`
}

type ledgerSnapshot struct {
	Associations []snapshotAssoc `json:"associations"`
	Stats        LedgerStats     `json:"stats"`
	Session      snapshotSession `json:"session"`
	Now          time.Time       `json:"now"`
	NextID       uint64          `json:"next_id"`
}

func (l *Socks5AssociationLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	ids := make([]string, 0, len(l.assocs))
	for id := range l.assocs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	assocs := make([]snapshotAssoc, 0, len(ids))
	for _, id := range ids {
		record := l.assocs[id]
		targets := make([]string, 0, len(record.targets))
		for target := range record.targets {
			targets = append(targets, target)
		}
		sort.Strings(targets)
		assocs = append(assocs, snapshotAssoc{
			ID:           record.ID,
			Kind:         record.Kind,
			State:        record.State,
			User:         record.User,
			Client:       record.Client,
			Target:       record.Target,
			ExpiresAt:    record.ExpiresAt,
			Targets:      targets,
			ClosedReason: record.closedReason,
		})
	}

	state, err := json.Marshal(ledgerSnapshot{
		Associations: assocs,
		Stats:        l.stats,
		Session: snapshotSession{
			Greeted:       l.greeted,
			Method:        l.method,
			Authenticated: l.authenticated,
			User:          l.user,
		},
		Now:    l.now,
		NextID: l.nextID,
	})
	if err != nil {
		return nil, err
	}

	sum := sha256.Sum256(state)
	envelope, err := json.Marshal(snapshotEnvelope{
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		State:    state,
	})
	if err != nil {
		return nil, err
	}
	return envelope, nil
}

func validSnapshotState(state string) bool {
	switch state {
	case StatePending, StateActive, StatePaused, StateClosed:
		return true
	default:
		return false
	}
}

func (l *Socks5AssociationLedger) Restore(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.Version != snapshotVersion || len(envelope.State) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.State)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var snapshot ledgerSnapshot
	if err := json.Unmarshal(envelope.State, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.NextID == 0 {
		return ErrBadSnapshot
	}

	assocs := make(map[string]*assocRecord, len(snapshot.Associations))
	activeByUser := make(map[string]int)
	seenUsers := make(map[string]struct{})
	for _, saved := range snapshot.Associations {
		if saved.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := assocs[saved.ID]; exists {
			return ErrBadSnapshot
		}
		if saved.Kind != AssocConnect && saved.Kind != AssocUDP {
			return ErrBadSnapshot
		}
		if !validSnapshotState(saved.State) {
			return ErrBadSnapshot
		}
		if saved.State == StateClosed && saved.ClosedReason != closeExplicit && saved.ClosedReason != closeExpired {
			return ErrBadSnapshot
		}

		targets := make(map[string]struct{}, len(saved.Targets))
		for _, target := range saved.Targets {
			targets[target] = struct{}{}
		}
		record := &assocRecord{
			Assoc: Assoc{
				ID:        saved.ID,
				Kind:      saved.Kind,
				State:     saved.State,
				User:      saved.User,
				Client:    saved.Client,
				Target:    saved.Target,
				ExpiresAt: saved.ExpiresAt,
			},
			targets:      targets,
			closedReason: saved.ClosedReason,
		}
		assocs[record.ID] = record
		seenUsers[record.User] = struct{}{}
		if record.State != StateClosed {
			activeByUser[record.User]++
		}
	}

	l.assocs = assocs
	l.activeByUser = activeByUser
	l.seenUsers = seenUsers
	l.stats = snapshot.Stats
	l.now = snapshot.Now
	l.nextID = snapshot.NextID
	l.greeted = snapshot.Session.Greeted
	l.method = snapshot.Session.Method
	l.authenticated = snapshot.Session.Authenticated
	l.user = snapshot.Session.User
	return nil
}
