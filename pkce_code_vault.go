package task

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidClient     = errors.New("invalid client")
	ErrInvalidSubject    = errors.New("invalid subject")
	ErrInvalidRedirect   = errors.New("invalid redirect uri")
	ErrInvalidChallenge  = errors.New("invalid challenge")
	ErrUnsupportedMethod = errors.New("unsupported verifier method")
	ErrClientQuota       = errors.New("client unredeemed code quota exceeded")
	ErrCodeNotFound      = errors.New("authorization code not found")
	ErrCodeExpired       = errors.New("authorization code expired")
	ErrCodeRedeemed      = errors.New("authorization code already redeemed")
	ErrVerifierMismatch  = errors.New("code verifier mismatch")
	ErrClientMismatch    = errors.New("authorization code belongs to another client")
	ErrBadSnapshot       = errors.New("malformed snapshot payload")
)

const (
	MethodS256  = "S256"
	MethodPlain = "plain"

	snapshotVersion = 1
)

// VaultConfig carries the per-client unredeemed quota and the single code TTL.
type VaultConfig struct {
	MaxUnredeemedPerClient int
	CodeTTL                time.Duration
}

// Code is one issued authorization code together with its binding data.
type Code struct {
	ID          string
	ClientID    string
	Subject     string
	RedirectURI string
	Challenge   string
	Method      string
	IssuedAt    time.Time
	ExpiresAt   time.Time
	Redeemed    bool
}

// Grant is the token bundle released by a successful redemption.
type Grant struct {
	CodeID    string
	ClientID  string
	Subject   string
	Token     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// ClientStats summarises one client ledger.
type ClientStats struct {
	ClientID   string
	Unredeemed int
	Redeemed   int
	Revoked    int
}

type clientLedger struct {
	subject  string
	pending  int
	redeemed int
	revoked  int
}

type codeRecord struct {
	code Code
}

type snapshotClient struct {
	Subject  string `json:"subject"`
	Pending  int    `json:"pending"`
	Redeemed int    `json:"redeemed"`
	Revoked  int    `json:"revoked"`
}

type snapshotPayload struct {
	Version int                       `json:"version"`
	Clients map[string]snapshotClient `json:"clients"`
	Codes   map[string]Code           `json:"codes"`
}

type PkceCodeVault struct {
	mu      sync.Mutex
	cfg     VaultConfig
	now     time.Time
	clients map[string]*clientLedger
	codes   map[string]*codeRecord
}

func NewPkceCodeVault(cfg VaultConfig) *PkceCodeVault {
	if cfg.MaxUnredeemedPerClient < 0 {
		cfg.MaxUnredeemedPerClient = 0
	}
	if cfg.CodeTTL < 0 {
		cfg.CodeTTL = 0
	}
	return &PkceCodeVault{
		cfg:     cfg,
		now:     time.Now(),
		clients: make(map[string]*clientLedger),
		codes:   make(map[string]*codeRecord),
	}
}

func (v *PkceCodeVault) SetNow(now time.Time) {
	v.mu.Lock()
	v.now = now
	v.mu.Unlock()
}

func (v *PkceCodeVault) RegisterClient(clientID, subject string) error {
	if strings.TrimSpace(clientID) == "" {
		return ErrInvalidClient
	}
	if strings.TrimSpace(subject) == "" {
		return ErrInvalidSubject
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if _, exists := v.clients[clientID]; !exists {
		v.clients[clientID] = &clientLedger{subject: subject}
	}
	return nil
}

func (v *PkceCodeVault) Issue(clientID, redirectURI, challenge, method string) (Code, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	ledger, ok := v.clients[clientID]
	if !ok {
		return Code{}, ErrInvalidClient
	}
	if strings.TrimSpace(redirectURI) == "" {
		return Code{}, ErrInvalidRedirect
	}
	if strings.TrimSpace(challenge) == "" {
		return Code{}, ErrInvalidChallenge
	}
	if method != MethodS256 && method != MethodPlain {
		return Code{}, ErrUnsupportedMethod
	}
	if ledger.pending >= v.cfg.MaxUnredeemedPerClient {
		return Code{}, ErrClientQuota
	}

	codeID, err := v.randomIDLocked()
	if err != nil {
		return Code{}, err
	}
	issuedAt := v.now
	code := Code{
		ID:          codeID,
		ClientID:    clientID,
		Subject:     ledger.subject,
		RedirectURI: redirectURI,
		Challenge:   challenge,
		Method:      method,
		IssuedAt:    issuedAt,
		ExpiresAt:   issuedAt.Add(v.cfg.CodeTTL),
	}
	v.codes[codeID] = &codeRecord{code: code}
	ledger.pending++
	return code, nil
}

func (v *PkceCodeVault) Redeem(codeID, clientID, verifier, redirectURI string) (Grant, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	record, ok := v.codes[codeID]
	if !ok {
		return Grant{}, ErrCodeNotFound
	}
	if !v.now.Before(record.code.ExpiresAt) {
		return Grant{}, ErrCodeExpired
	}
	if record.code.Redeemed {
		return Grant{}, ErrCodeRedeemed
	}
	if record.code.ClientID != clientID {
		return Grant{}, ErrClientMismatch
	}
	if record.code.RedirectURI != redirectURI {
		return Grant{}, ErrInvalidRedirect
	}
	if !verifierMatches(record.code.Method, record.code.Challenge, verifier) {
		return Grant{}, ErrVerifierMismatch
	}

	token, err := randomHex(32)
	if err != nil {
		return Grant{}, err
	}

	record.code.Redeemed = true
	ledger := v.clients[record.code.ClientID]
	ledger.pending--
	ledger.redeemed++

	return Grant{
		CodeID:    record.code.ID,
		ClientID:  record.code.ClientID,
		Subject:   record.code.Subject,
		Token:     token,
		IssuedAt:  v.now,
		ExpiresAt: record.code.ExpiresAt,
	}, nil
}

func (v *PkceCodeVault) Lookup(codeID string) (Code, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	record, ok := v.codes[codeID]
	if !ok {
		return Code{}, false
	}
	return record.code, true
}

func (v *PkceCodeVault) RevokeCode(codeID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	record, ok := v.codes[codeID]
	if !ok {
		return ErrCodeNotFound
	}
	if record.code.Redeemed {
		return ErrCodeRedeemed
	}

	delete(v.codes, codeID)
	ledger := v.clients[record.code.ClientID]
	ledger.pending--
	ledger.revoked++
	return nil
}

func (v *PkceCodeVault) RevokeBySubject(subject string) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	revoked := 0
	for codeID, record := range v.codes {
		if record.code.Redeemed || record.code.Subject != subject {
			continue
		}
		delete(v.codes, codeID)
		ledger := v.clients[record.code.ClientID]
		ledger.pending--
		ledger.revoked++
		revoked++
	}
	return revoked
}

func (v *PkceCodeVault) Expire(now time.Time) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	removed := 0
	for codeID, record := range v.codes {
		if now.Before(record.code.ExpiresAt) {
			continue
		}
		delete(v.codes, codeID)
		if !record.code.Redeemed {
			ledger := v.clients[record.code.ClientID]
			ledger.pending--
		}
		removed++
	}
	return removed
}

func (v *PkceCodeVault) PendingCount(clientID string) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	ledger, ok := v.clients[clientID]
	if !ok {
		return 0
	}
	return ledger.pending
}

func (v *PkceCodeVault) Stats(clientID string) (ClientStats, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	ledger, ok := v.clients[clientID]
	if !ok {
		return ClientStats{}, ErrInvalidClient
	}
	return ClientStats{
		ClientID:   clientID,
		Unredeemed: ledger.pending,
		Redeemed:   ledger.redeemed,
		Revoked:    ledger.revoked,
	}, nil
}

func (v *PkceCodeVault) Snapshot() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	payload := snapshotPayload{
		Version: snapshotVersion,
		Clients: make(map[string]snapshotClient, len(v.clients)),
		Codes:   make(map[string]Code, len(v.codes)),
	}
	for clientID, ledger := range v.clients {
		payload.Clients[clientID] = snapshotClient{
			Subject:  ledger.subject,
			Pending:  ledger.pending,
			Redeemed: ledger.redeemed,
			Revoked:  ledger.revoked,
		}
	}
	for codeID, record := range v.codes {
		payload.Codes[codeID] = record.code
	}
	return json.Marshal(payload)
}

func (v *PkceCodeVault) Restore(data []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Clients == nil {
		payload.Clients = make(map[string]snapshotClient)
	}
	if payload.Codes == nil {
		payload.Codes = make(map[string]Code)
	}

	pending := make(map[string]int)
	redeemed := make(map[string]int)
	for codeID, code := range payload.Codes {
		if codeID == "" || strings.TrimSpace(codeID) == "" {
			return ErrBadSnapshot
		}
		if code.ID != codeID || strings.TrimSpace(code.ClientID) == "" || strings.TrimSpace(code.Subject) == "" {
			return ErrBadSnapshot
		}
		if _, ok := payload.Clients[code.ClientID]; !ok {
			return ErrBadSnapshot
		}
		if strings.TrimSpace(code.RedirectURI) == "" || strings.TrimSpace(code.Challenge) == "" {
			return ErrBadSnapshot
		}
		if code.Method != MethodS256 && code.Method != MethodPlain {
			return ErrBadSnapshot
		}
		if code.ExpiresAt.Before(code.IssuedAt) {
			return ErrBadSnapshot
		}
		if code.ExpiresAt.Sub(code.IssuedAt) > v.cfg.CodeTTL {
			return ErrBadSnapshot
		}
		if code.Redeemed {
			redeemed[code.ClientID]++
		} else {
			pending[code.ClientID]++
		}
	}

	clients := make(map[string]*clientLedger, len(payload.Clients))
	for clientID, stored := range payload.Clients {
		if strings.TrimSpace(clientID) == "" || strings.TrimSpace(stored.Subject) == "" {
			return ErrBadSnapshot
		}
		if stored.Pending != pending[clientID] || stored.Pending < 0 || stored.Redeemed < redeemed[clientID] || stored.Revoked < 0 {
			return ErrBadSnapshot
		}
		if stored.Pending > v.cfg.MaxUnredeemedPerClient {
			return ErrBadSnapshot
		}
		clients[clientID] = &clientLedger{
			subject:  stored.Subject,
			pending:  stored.Pending,
			redeemed: stored.Redeemed,
			revoked:  stored.Revoked,
		}
	}

	codes := make(map[string]*codeRecord, len(payload.Codes))
	for codeID, code := range payload.Codes {
		codes[codeID] = &codeRecord{code: code}
	}
	v.clients = clients
	v.codes = codes
	return nil
}

func (v *PkceCodeVault) randomIDLocked() (string, error) {
	for {
		codeID, err := randomHex(32)
		if err != nil {
			return "", err
		}
		if _, exists := v.codes[codeID]; !exists {
			return codeID, nil
		}
	}
}

func randomHex(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func verifierMatches(method, challenge, verifier string) bool {
	switch method {
	case MethodPlain:
		return constantTimeEqual(challenge, verifier)
	case MethodS256:
		sum := sha256.Sum256([]byte(verifier))
		raw := base64.RawURLEncoding.EncodeToString(sum[:])
		padded := base64.URLEncoding.EncodeToString(sum[:])
		if constantTimeEqual(challenge, raw) || constantTimeEqual(challenge, padded) {
			return true
		}
		if looksLikeSHA256Challenge(challenge) {
			return false
		}
		return constantTimeEqual(challenge, verifier)
	default:
		return false
	}
}

func looksLikeSHA256Challenge(challenge string) bool {
	for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding} {
		decoded, err := encoding.DecodeString(challenge)
		if err == nil && len(decoded) == sha256.Size {
			return true
		}
	}
	return false
}

func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
