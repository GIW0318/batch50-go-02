package task

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidInput     = errors.New("invalid input")
	ErrBlankIdentity    = errors.New("device and user are required")
	ErrUnknownDevice    = errors.New("device has no shared secret")
	ErrUnknownUser      = errors.New("user has no credential")
	ErrSessionLimit     = errors.New("session limit reached")
	ErrSessionNotFound  = errors.New("session not found")
	ErrSessionClosed    = errors.New("session is closed")
	ErrNoSession        = errors.New("no session is bound to this connection")
	ErrOutOfSync        = errors.New("sequence out of sync")
	ErrBodyCorrupt      = errors.New("body failed authentication")
	ErrNotAuthenticated = errors.New("session is not authenticated")
	ErrNotAuthorized    = errors.New("session is not authorized")
	ErrSessionMismatch  = errors.New("packet does not belong to this session")
	ErrPhaseMismatch    = errors.New("packet does not match the session phase")
	ErrCommandLimit     = errors.New("device command limit reached")
	ErrAccountingFull   = errors.New("accounting buffer is full")
	ErrBadSnapshot      = errors.New("invalid session snapshot")
)

const (
	PhaseAuthenticating = "authenticating"
	PhaseAuthorizing    = "authorizing"
	PhaseAccounting     = "accounting"
	PhaseClosed         = "closed"
)

const (
	StatusPass = "pass"
	StatusFail = "fail"
)

const (
	ReasonGranted     = "granted"
	ReasonDefaultDeny = "default_deny"
)

const (
	packetAuth       = "auth"
	packetAuthorize  = "authorize"
	packetAccounting = "accounting"
)

const (
	snapshotMagic   = "tacacs-session-arbiter"
	snapshotVersion = 1
)

// ArbiterConfig carries the per-user and per-device caps.
type ArbiterConfig struct {
	MaxSessionsPerUser   int
	MaxCommandsPerDevice int
	MaxAccountingRecords int
}

// Session is the handle returned when a connection is opened.
type Session struct {
	ID      string
	Device  string
	User    string
	Phase   string
	NextSeq uint8
}

// Reply is the answer to an authentication packet.
type Reply struct {
	Seq           uint8
	Status        string
	Message       string
	Authenticated bool
}

// Command is one authorization request together with its sealed proof.
type Command struct {
	Name  string
	Args  []string
	Proof []byte
}

// Decision is the answer to an authorization packet.
type Decision struct {
	Seq     uint8
	Allowed bool
	Reason  string
}

// Record is one accounting entry.
type Record struct {
	Task  string
	Bytes int
}

// State is the read model of one session.
type State struct {
	ID         string
	Device     string
	User       string
	Phase      string
	NextSeq    uint8
	Closed     bool
	Reason     string
	AuthOK     bool
	Authorized bool
	Commands   int
	Accounting int
}

type cachedPacket struct {
	kind     string
	reply    Reply
	decision Decision
}

type sessionRecord struct {
	mu sync.Mutex

	id      string
	device  string
	user    string
	phase   string
	nextSeq uint8

	closed     bool
	reason     string
	authOK     bool
	authorized bool
	commands   int
	accounting []Record
	discarded  int
	cache      map[uint8]cachedPacket
}

// TacacsSessionArbiter keeps the AAA session ledger of one connection.
type TacacsSessionArbiter struct {
	cfg ArbiterConfig

	mu          sync.RWMutex
	secrets     map[string]string
	credentials map[string]string
	commands    map[string]map[string]bool
	sessions    map[string]*sessionRecord
	bound       string

	limitsMu   sync.Mutex
	openByUser map[string]int
}

func NewTacacsSessionArbiter(cfg ArbiterConfig) *TacacsSessionArbiter {
	return &TacacsSessionArbiter{
		cfg:         cfg,
		secrets:     make(map[string]string),
		credentials: make(map[string]string),
		commands:    make(map[string]map[string]bool),
		sessions:    make(map[string]*sessionRecord),
		openByUser:  make(map[string]int),
	}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (a *TacacsSessionArbiter) SetDeviceSecret(device, secret string) error {
	if isBlank(device) || isBlank(secret) {
		return ErrInvalidInput
	}
	a.mu.Lock()
	a.secrets[device] = secret
	a.mu.Unlock()
	return nil
}

func (a *TacacsSessionArbiter) SetCredential(user, password string) error {
	if isBlank(user) || isBlank(password) {
		return ErrInvalidInput
	}
	a.mu.Lock()
	a.credentials[user] = password
	a.mu.Unlock()
	return nil
}

func (a *TacacsSessionArbiter) Seal(device string, seq uint8, payload string) ([]byte, error) {
	if isBlank(device) || isBlank(payload) {
		return nil, ErrInvalidInput
	}
	a.mu.RLock()
	secret, ok := a.secrets[device]
	a.mu.RUnlock()
	if !ok {
		return nil, ErrUnknownDevice
	}
	return sealPayload(secret, seq, payload), nil
}

func sealPayload(secret string, seq uint8, payload string) []byte {
	plain := []byte(payload)
	stream := sealStream([]byte(secret), seq, len(plain))
	cipher := make([]byte, len(plain))
	for i := range plain {
		cipher[i] = plain[i] ^ stream[i]
	}
	tag := packetTag([]byte(secret), seq, cipher)
	body := make([]byte, 0, len(cipher)+len(tag))
	body = append(body, cipher...)
	body = append(body, tag...)
	return body
}

func openSealed(secret string, seq uint8, body []byte) ([]byte, bool) {
	if len(body) < sha256.Size {
		return nil, false
	}
	cipher := body[:len(body)-sha256.Size]
	tag := body[len(body)-sha256.Size:]
	expected := packetTag([]byte(secret), seq, cipher)
	if subtle.ConstantTimeCompare(tag, expected) != 1 {
		return nil, false
	}
	stream := sealStream([]byte(secret), seq, len(cipher))
	plain := make([]byte, len(cipher))
	for i := range cipher {
		plain[i] = cipher[i] ^ stream[i]
	}
	return plain, true
}

func sealStream(secret []byte, seq uint8, size int) []byte {
	stream := make([]byte, size)
	var counter uint32
	for offset := 0; offset < size; {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte("tacacs-keystream-v1"))
		mac.Write([]byte{seq})
		mac.Write([]byte{
			byte(counter >> 24),
			byte(counter >> 16),
			byte(counter >> 8),
			byte(counter),
		})
		block := mac.Sum(nil)
		n := copy(stream[offset:], block)
		offset += n
		counter++
	}
	return stream
}

func packetTag(secret []byte, seq uint8, cipher []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("tacacs-packet-v1"))
	mac.Write([]byte{seq})
	mac.Write(cipher)
	return mac.Sum(nil)
}

func (a *TacacsSessionArbiter) OpenSession(device, user string) (Session, error) {
	if isBlank(device) || isBlank(user) {
		return Session{}, ErrBlankIdentity
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.secrets[device]; !ok {
		return Session{}, ErrUnknownDevice
	}
	if _, ok := a.credentials[user]; !ok {
		return Session{}, ErrUnknownUser
	}

	a.limitsMu.Lock()
	defer a.limitsMu.Unlock()
	if a.cfg.MaxSessionsPerUser <= 0 || a.openByUser[user] >= a.cfg.MaxSessionsPerUser {
		return Session{}, ErrSessionLimit
	}

	id, err := a.newSessionIDLocked()
	if err != nil {
		return Session{}, err
	}
	rec := &sessionRecord{
		id:      id,
		device:  device,
		user:    user,
		phase:   PhaseAuthenticating,
		nextSeq: 1,
		cache:   make(map[uint8]cachedPacket),
	}
	a.sessions[id] = rec
	a.openByUser[user]++
	a.bound = id
	return Session{
		ID:      id,
		Device:  device,
		User:    user,
		Phase:   PhaseAuthenticating,
		NextSeq: 1,
	}, nil
}

func (a *TacacsSessionArbiter) newSessionIDLocked() (string, error) {
	for {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(raw[:])
		if _, exists := a.sessions[id]; !exists {
			return id, nil
		}
	}
}

func (a *TacacsSessionArbiter) BindSession(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	rec.mu.Lock()
	closed := rec.closed
	rec.mu.Unlock()
	if closed {
		return ErrSessionClosed
	}
	a.bound = id
	return nil
}

func (a *TacacsSessionArbiter) boundSessionLocked() (*sessionRecord, error) {
	if a.bound == "" {
		return nil, ErrNoSession
	}
	rec, ok := a.sessions[a.bound]
	if !ok {
		return nil, ErrNoSession
	}
	return rec, nil
}

func (a *TacacsSessionArbiter) Authenticate(seq uint8, body []byte) (Reply, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, err := a.boundSessionLocked()
	if err != nil {
		return Reply{}, err
	}
	secret, hasSecret := a.secrets[rec.device]
	password, hasCredential := a.credentials[rec.user]

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if rec.closed {
		rec.discarded++
		return Reply{}, ErrSessionClosed
	}
	if cached, ok := rec.cache[seq]; ok && seq != rec.nextSeq {
		if cached.kind != packetAuth {
			return Reply{}, ErrPhaseMismatch
		}
		return cached.reply, nil
	}
	if seq != rec.nextSeq {
		return Reply{}, ErrOutOfSync
	}
	if rec.phase != PhaseAuthenticating || rec.authOK || rec.nextSeq != 1 {
		return Reply{}, ErrPhaseMismatch
	}
	if !hasSecret {
		return Reply{}, ErrUnknownDevice
	}

	plain, ok := openSealed(secret, seq, body)
	if !ok {
		return Reply{}, ErrBodyCorrupt
	}
	fields, ok := parseFields(string(plain), "user", "pass")
	if !ok {
		return Reply{}, ErrBodyCorrupt
	}

	reply := Reply{Seq: seq, Status: StatusFail, Message: "authentication failed"}
	authenticated := hasCredential && fields["user"] == rec.user && fields["pass"] == password
	rec.nextSeq++
	if authenticated {
		reply.Status = StatusPass
		reply.Message = "authenticated"
		reply.Authenticated = true
		rec.authOK = true
		rec.phase = PhaseAuthorizing
	}
	rec.cache[seq] = cachedPacket{kind: packetAuth, reply: reply}
	return reply, nil
}

func (a *TacacsSessionArbiter) Authorize(seq uint8, cmd Command) (Decision, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, err := a.boundSessionLocked()
	if err != nil {
		return Decision{}, err
	}
	secret, hasSecret := a.secrets[rec.device]

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if rec.closed {
		rec.discarded++
		return Decision{}, ErrSessionClosed
	}
	if cached, ok := rec.cache[seq]; ok && seq != rec.nextSeq {
		if cached.kind != packetAuthorize {
			return Decision{}, ErrPhaseMismatch
		}
		return cached.decision, nil
	}
	if !rec.authOK || rec.phase == PhaseAuthenticating {
		return Decision{}, ErrNotAuthenticated
	}
	if seq != rec.nextSeq {
		return Decision{}, ErrOutOfSync
	}
	if !hasSecret {
		return Decision{}, ErrSessionMismatch
	}

	plain, ok := openSealed(secret, seq, cmd.Proof)
	if !ok {
		return Decision{}, ErrSessionMismatch
	}
	fields, ok := parseFields(string(plain), "cmd")
	if !ok || isBlank(fields["cmd"]) || cmd.Name != fields["cmd"] {
		return Decision{}, ErrBodyCorrupt
	}

	allowed := false
	if table := a.commands[rec.device]; table != nil {
		allowed = table[cmd.Name]
	}
	reason := ReasonDefaultDeny
	if allowed {
		reason = ReasonGranted
	}
	decision := Decision{Seq: seq, Allowed: allowed, Reason: reason}

	rec.nextSeq++
	rec.commands++
	rec.authorized = true
	rec.phase = PhaseAccounting
	rec.cache[seq] = cachedPacket{kind: packetAuthorize, decision: decision}
	return decision, nil
}

func (a *TacacsSessionArbiter) Account(seq uint8, accounting Record) error {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, err := a.boundSessionLocked()
	if err != nil {
		return err
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if rec.closed {
		rec.discarded++
		return ErrSessionClosed
	}
	if cached, ok := rec.cache[seq]; ok && seq != rec.nextSeq {
		if cached.kind != packetAccounting {
			return ErrPhaseMismatch
		}
		return nil
	}
	if rec.phase != PhaseAccounting || !rec.authOK || !rec.authorized {
		return ErrNotAuthorized
	}
	if seq != rec.nextSeq {
		return ErrOutOfSync
	}
	if a.cfg.MaxAccountingRecords <= 0 || len(rec.accounting) >= a.cfg.MaxAccountingRecords {
		return ErrAccountingFull
	}

	rec.accounting = append(rec.accounting, accounting)
	rec.nextSeq++
	rec.cache[seq] = cachedPacket{kind: packetAccounting}
	return nil
}

func (a *TacacsSessionArbiter) CloseSession(reason string) error {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, err := a.boundSessionLocked()
	if err != nil {
		return err
	}

	rec.mu.Lock()
	if rec.closed {
		rec.mu.Unlock()
		return ErrSessionClosed
	}
	rec.closed = true
	rec.reason = reason
	rec.phase = PhaseClosed
	rec.mu.Unlock()

	a.limitsMu.Lock()
	if a.openByUser[rec.user] <= 1 {
		delete(a.openByUser, rec.user)
	} else {
		a.openByUser[rec.user]--
	}
	a.limitsMu.Unlock()
	return nil
}

func (a *TacacsSessionArbiter) SessionState(id string) State {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, ok := a.sessions[id]
	if !ok {
		return State{}
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return State{
		ID:         rec.id,
		Device:     rec.device,
		User:       rec.user,
		Phase:      rec.phase,
		NextSeq:    rec.nextSeq,
		Closed:     rec.closed,
		Reason:     rec.reason,
		AuthOK:     rec.authOK,
		Authorized: rec.authorized,
		Commands:   rec.commands,
		Accounting: len(rec.accounting),
	}
}

func (a *TacacsSessionArbiter) GrantCommand(device, command string, allowed bool) error {
	if isBlank(device) || isBlank(command) {
		return ErrInvalidInput
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	table := a.commands[device]
	if _, exists := table[command]; exists {
		table[command] = allowed
		return nil
	}
	if a.cfg.MaxCommandsPerDevice <= 0 || len(table) >= a.cfg.MaxCommandsPerDevice {
		return ErrCommandLimit
	}
	if table == nil {
		table = make(map[string]bool)
		a.commands[device] = table
	}
	table[command] = allowed
	return nil
}

func (a *TacacsSessionArbiter) AccountingCount(id string) int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	rec, ok := a.sessions[id]
	if !ok {
		return 0
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return len(rec.accounting)
}

func parseFields(payload string, required ...string) (map[string]string, bool) {
	fields := make(map[string]string, len(required))
	parts := strings.Split(payload, ";")
	if len(parts) != len(required) {
		return nil, false
	}
	for _, part := range parts {
		key, value, ok := strings.Cut(part, "=")
		if !ok || key == "" {
			return nil, false
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, false
		}
		fields[key] = value
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return nil, false
		}
	}
	return fields, true
}

type snapshotPacket struct {
	Seq      uint8     `json:"seq"`
	Kind     string    `json:"kind"`
	Reply    *Reply    `json:"reply,omitempty"`
	Decision *Decision `json:"decision,omitempty"`
}

type snapshotSession struct {
	ID          string           `json:"id"`
	Device      string           `json:"device"`
	User        string           `json:"user"`
	Phase       string           `json:"phase"`
	NextSeq     uint8            `json:"next_seq"`
	Closed      bool             `json:"closed"`
	Reason      string           `json:"reason,omitempty"`
	AuthOK      bool             `json:"auth_ok"`
	Authorized  bool             `json:"authorized"`
	Commands    int              `json:"commands"`
	Accounting  []Record         `json:"accounting,omitempty"`
	Discarded   int              `json:"discarded,omitempty"`
	PacketCache []snapshotPacket `json:"packet_cache,omitempty"`
}

type snapshotLedger struct {
	Secrets     map[string]string          `json:"secrets"`
	Credentials map[string]string          `json:"credentials"`
	Commands    map[string]map[string]bool `json:"commands"`
	Sessions    []snapshotSession          `json:"sessions"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Data     json.RawMessage `json:"data"`
	Checksum string          `json:"checksum"`
}

func (a *TacacsSessionArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ledger := snapshotLedger{
		Secrets:     cloneStringMap(a.secrets),
		Credentials: cloneStringMap(a.credentials),
		Commands:    cloneCommandMap(a.commands),
		Sessions:    make([]snapshotSession, 0, len(a.sessions)),
	}

	ids := make([]string, 0, len(a.sessions))
	for id := range a.sessions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rec := a.sessions[id]
		rec.mu.Lock()
		item := snapshotSession{
			ID:          rec.id,
			Device:      rec.device,
			User:        rec.user,
			Phase:       rec.phase,
			NextSeq:     rec.nextSeq,
			Closed:      rec.closed,
			Reason:      rec.reason,
			AuthOK:      rec.authOK,
			Authorized:  rec.authorized,
			Commands:    rec.commands,
			Accounting:  append([]Record(nil), rec.accounting...),
			Discarded:   rec.discarded,
			PacketCache: make([]snapshotPacket, 0, len(rec.cache)),
		}
		seqs := make([]int, 0, len(rec.cache))
		for seq := range rec.cache {
			seqs = append(seqs, int(seq))
		}
		sort.Ints(seqs)
		for _, rawSeq := range seqs {
			seq := uint8(rawSeq)
			cached := rec.cache[seq]
			packet := snapshotPacket{Seq: seq, Kind: cached.kind}
			switch cached.kind {
			case packetAuth:
				reply := cached.reply
				packet.Reply = &reply
			case packetAuthorize:
				decision := cached.decision
				packet.Decision = &decision
			}
			item.PacketCache = append(item.PacketCache, packet)
		}
		rec.mu.Unlock()
		ledger.Sessions = append(ledger.Sessions, item)
	}

	encoded, err := json.Marshal(ledger)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Data:     encoded,
		Checksum: hex.EncodeToString(digest[:]),
	}
	return json.Marshal(envelope)
}

func (a *TacacsSessionArbiter) Restore(data []byte) error {
	ledger, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}
	newSecrets, newCredentials, newCommands, newSessions, newOpenByUser, err := a.buildRestoredState(ledger)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	a.secrets = newSecrets
	a.credentials = newCredentials
	a.commands = newCommands
	a.sessions = newSessions
	a.bound = ""
	a.limitsMu.Lock()
	a.openByUser = newOpenByUser
	a.limitsMu.Unlock()
	a.mu.Unlock()
	return nil
}

func decodeSnapshot(data []byte) (snapshotLedger, error) {
	var ledger snapshotLedger
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ledger, err
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion || len(envelope.Data) == 0 {
		return ledger, ErrBadSnapshot
	}
	checksum, err := hex.DecodeString(envelope.Checksum)
	if err != nil || len(checksum) != sha256.Size {
		return ledger, ErrBadSnapshot
	}
	digest := sha256.Sum256(envelope.Data)
	if subtle.ConstantTimeCompare(checksum, digest[:]) != 1 {
		return ledger, ErrBadSnapshot
	}
	if err := json.Unmarshal(envelope.Data, &ledger); err != nil {
		return ledger, err
	}
	return ledger, nil
}

func (a *TacacsSessionArbiter) buildRestoredState(ledger snapshotLedger) (
	map[string]string,
	map[string]string,
	map[string]map[string]bool,
	map[string]*sessionRecord,
	map[string]int,
	error,
) {
	secrets := make(map[string]string, len(ledger.Secrets))
	for device, secret := range ledger.Secrets {
		if isBlank(device) || isBlank(secret) {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		secrets[device] = secret
	}
	credentials := make(map[string]string, len(ledger.Credentials))
	for user, password := range ledger.Credentials {
		if isBlank(user) || isBlank(password) {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		credentials[user] = password
	}
	commands := make(map[string]map[string]bool, len(ledger.Commands))
	for device, table := range ledger.Commands {
		if isBlank(device) {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if a.cfg.MaxCommandsPerDevice <= 0 || len(table) > a.cfg.MaxCommandsPerDevice {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		cloned := make(map[string]bool, len(table))
		for command, allowed := range table {
			if isBlank(command) {
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
			cloned[command] = allowed
		}
		commands[device] = cloned
	}

	sessions := make(map[string]*sessionRecord, len(ledger.Sessions))
	openByUser := make(map[string]int)
	for _, item := range ledger.Sessions {
		if item.ID == "" || isBlank(item.Device) || isBlank(item.User) {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, duplicate := sessions[item.ID]; duplicate {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, ok := secrets[item.Device]; !ok {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, ok := credentials[item.User]; !ok {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if item.Closed != (item.Phase == PhaseClosed) {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		switch item.Phase {
		case PhaseAuthenticating:
			if item.AuthOK || item.Authorized {
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
		case PhaseAuthorizing:
			if !item.AuthOK || item.Authorized {
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
		case PhaseAccounting:
			if !item.AuthOK || !item.Authorized {
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
		case PhaseClosed:
		default:
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if item.Commands < 0 || item.Discarded < 0 || len(item.Accounting) > a.cfg.MaxAccountingRecords {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}

		rec := &sessionRecord{
			id:         item.ID,
			device:     item.Device,
			user:       item.User,
			phase:      item.Phase,
			nextSeq:    item.NextSeq,
			closed:     item.Closed,
			reason:     item.Reason,
			authOK:     item.AuthOK,
			authorized: item.Authorized,
			commands:   item.Commands,
			accounting: append([]Record(nil), item.Accounting...),
			discarded:  item.Discarded,
			cache:      make(map[uint8]cachedPacket, len(item.PacketCache)),
		}
		for _, packet := range item.PacketCache {
			if _, duplicate := rec.cache[packet.Seq]; duplicate {
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
			switch packet.Kind {
			case packetAuth:
				if packet.Reply == nil || packet.Reply.Seq != packet.Seq {
					return nil, nil, nil, nil, nil, ErrBadSnapshot
				}
				rec.cache[packet.Seq] = cachedPacket{kind: packet.Kind, reply: *packet.Reply}
			case packetAuthorize:
				if packet.Decision == nil || packet.Decision.Seq != packet.Seq {
					return nil, nil, nil, nil, nil, ErrBadSnapshot
				}
				rec.cache[packet.Seq] = cachedPacket{kind: packet.Kind, decision: *packet.Decision}
			case packetAccounting:
				rec.cache[packet.Seq] = cachedPacket{kind: packet.Kind}
			default:
				return nil, nil, nil, nil, nil, ErrBadSnapshot
			}
		}
		sessions[item.ID] = rec
		if !item.Closed {
			openByUser[item.User]++
		}
	}
	for _, count := range openByUser {
		if a.cfg.MaxSessionsPerUser <= 0 || count > a.cfg.MaxSessionsPerUser {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
	}
	return secrets, credentials, commands, sessions, openByUser, nil
}

func cloneStringMap(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneCommandMap(source map[string]map[string]bool) map[string]map[string]bool {
	cloned := make(map[string]map[string]bool, len(source))
	for device, table := range source {
		copied := make(map[string]bool, len(table))
		for command, allowed := range table {
			copied[command] = allowed
		}
		cloned[device] = copied
	}
	return cloned
}
