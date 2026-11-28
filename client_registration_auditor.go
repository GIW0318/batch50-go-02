package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlankTenant      = errors.New("tenant is required")
	ErrBlankClientName  = errors.New("client name is required")
	ErrGrantMatrix      = errors.New("grant type and response type combination is not allowed")
	ErrRedirectURI      = errors.New("redirect uri is malformed")
	ErrRedirectHTTPS    = errors.New("redirect uri must use https or loopback http")
	ErrRedirectLimit    = errors.New("redirect uri limit reached")
	ErrRedirectUnknown  = errors.New("redirect uri is not registered")
	ErrEmptyRedirect    = errors.New("redirect uri list must not be empty")
	ErrTenantQuota      = errors.New("tenant client quota reached")
	ErrBadStatement     = errors.New("software statement is malformed")
	ErrSoftwareMismatch = errors.New("software statement issuer does not match software id")
	ErrSoftwareLimit    = errors.New("software registration limit reached")
	ErrClientNotFound   = errors.New("client not found")
	ErrClientRevoked    = errors.New("client is revoked")
	ErrBadSnapshot      = errors.New("invalid registration snapshot")
)

const (
	ClientActive  = "active"
	ClientRevoked = "revoked"
)

// RegistrationPolicy carries the admission caps of one tenant.
type RegistrationPolicy struct {
	MaxClientsPerTenant         int
	MaxRedirectURIsPerClient    int
	MaxRegistrationsPerSoftware int
}

// RegisterRequest is one self-service registration attempt.
type RegisterRequest struct {
	Tenant            string
	Name              string
	GrantType         string
	ResponseType      string
	RedirectURIs      []string
	SoftwareID        string
	SoftwareStatement string
	IdempotencyKey    string
	Public            bool
}

// UpdateRequest replaces the mutable metadata of a client.
type UpdateRequest struct {
	Name         string
	GrantType    string
	ResponseType string
	RedirectURIs []string
}

// Client is the stored registration record.
type Client struct {
	ID           string
	Secret       string
	Tenant       string
	Name         string
	GrantType    string
	ResponseType string
	RedirectURIs []string
	SoftwareID   string
	State        string
	Version      int
	CreatedAt    time.Time
}

// QuotaState is the tenant level admission view.
type QuotaState struct {
	Tenant    string
	Clients   int
	Limit     int
	Remaining int
}

type clientRecord struct {
	client Client
	public bool
}

type snapshotRecord struct {
	Client Client `json:"client"`
	Public bool   `json:"public"`
}

type snapshot struct {
	Clients     []snapshotRecord  `json:"clients"`
	Idempotency map[string]string `json:"idempotency"`
}

// ClientRegistrationAuditor audits self-service client registrations.
type ClientRegistrationAuditor struct {
	policy      RegistrationPolicy
	mu          sync.Mutex
	now         time.Time
	clients     map[string]*clientRecord
	idempotency map[string]string
}

func NewClientRegistrationAuditor(policy RegistrationPolicy) *ClientRegistrationAuditor {
	return &ClientRegistrationAuditor{
		policy:      policy,
		clients:     make(map[string]*clientRecord),
		idempotency: make(map[string]string),
	}
}

func (a *ClientRegistrationAuditor) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func (a *ClientRegistrationAuditor) clock() time.Time {
	if a.now.IsZero() {
		return time.Now()
	}
	return a.now
}

func copyClient(c Client) Client {
	out := c
	if c.RedirectURIs != nil {
		out.RedirectURIs = append([]string(nil), c.RedirectURIs...)
	}
	return out
}

func checkGrantMatrix(grantType, responseType string) error {
	switch grantType {
	case "authorization_code":
		if responseType == "code" {
			return nil
		}
	case "implicit":
		if responseType == "token" || responseType == "id_token" {
			return nil
		}
	case "client_credentials", "refresh_token":
		if responseType == "" {
			return nil
		}
	}
	return ErrGrantMatrix
}

func (a *ClientRegistrationAuditor) CheckGrantMatrix(grantType, responseType string) error {
	return checkGrantMatrix(grantType, responseType)
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

func validateRedirectURI(uri string) error {
	u, err := url.Parse(uri)
	if err != nil {
		return ErrRedirectURI
	}
	if !u.IsAbs() || u.Hostname() == "" {
		return ErrRedirectURI
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return ErrRedirectURI
	}
	if u.User != nil {
		return ErrRedirectURI
	}
	if strings.Contains(u.Host, "*") {
		return ErrRedirectURI
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
		return ErrRedirectHTTPS
	default:
		return ErrRedirectHTTPS
	}
}

func (a *ClientRegistrationAuditor) validateRedirectList(uris []string) error {
	if len(uris) == 0 {
		return ErrEmptyRedirect
	}
	if a.policy.MaxRedirectURIsPerClient > 0 && len(uris) > a.policy.MaxRedirectURIsPerClient {
		return ErrRedirectLimit
	}
	for _, uri := range uris {
		if err := validateRedirectURI(uri); err != nil {
			return err
		}
	}
	return nil
}

func parseSoftwareStatement(statement string) (string, int64, error) {
	parts := strings.Split(statement, ";")
	if len(parts) != 2 {
		return "", 0, ErrBadStatement
	}
	iss, okIss := strings.CutPrefix(parts[0], "iss=")
	expRaw, okExp := strings.CutPrefix(parts[1], "exp=")
	if !okIss || !okExp || iss == "" {
		return "", 0, ErrBadStatement
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil {
		return "", 0, ErrBadStatement
	}
	return iss, exp, nil
}

func (a *ClientRegistrationAuditor) activeClients(tenant string) int {
	count := 0
	for _, rec := range a.clients {
		if rec.client.Tenant == tenant && rec.client.State == ClientActive {
			count++
		}
	}
	return count
}

func (a *ClientRegistrationAuditor) softwareCount(softwareID string) int {
	count := 0
	for _, rec := range a.clients {
		if rec.client.SoftwareID == softwareID && rec.client.State == ClientActive {
			count++
		}
	}
	return count
}

func newCredential(prefix string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}

func (a *ClientRegistrationAuditor) Register(req RegisterRequest) (Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(req.Tenant) == "" {
		return Client{}, ErrBlankTenant
	}
	if strings.TrimSpace(req.Name) == "" {
		return Client{}, ErrBlankClientName
	}
	if req.IdempotencyKey != "" {
		if id, ok := a.idempotency[req.IdempotencyKey]; ok {
			if rec, found := a.clients[id]; found {
				return copyClient(rec.client), nil
			}
		}
	}
	if err := checkGrantMatrix(req.GrantType, req.ResponseType); err != nil {
		return Client{}, err
	}
	if req.Public && req.GrantType == "client_credentials" {
		return Client{}, ErrGrantMatrix
	}
	if err := a.validateRedirectList(req.RedirectURIs); err != nil {
		return Client{}, err
	}
	if req.SoftwareID != "" || req.SoftwareStatement != "" {
		iss, _, err := parseSoftwareStatement(req.SoftwareStatement)
		if err != nil {
			return Client{}, err
		}
		if iss != req.SoftwareID {
			return Client{}, ErrSoftwareMismatch
		}
		if a.policy.MaxRegistrationsPerSoftware > 0 &&
			a.softwareCount(req.SoftwareID) >= a.policy.MaxRegistrationsPerSoftware {
			return Client{}, ErrSoftwareLimit
		}
	}
	if a.policy.MaxClientsPerTenant > 0 &&
		a.activeClients(req.Tenant) >= a.policy.MaxClientsPerTenant {
		return Client{}, ErrTenantQuota
	}

	id, err := newCredential("cli-")
	if err != nil {
		return Client{}, fmt.Errorf("generate client id: %w", err)
	}
	secret, err := newCredential("sec-")
	if err != nil {
		return Client{}, fmt.Errorf("generate client secret: %w", err)
	}
	client := Client{
		ID:           id,
		Secret:       secret,
		Tenant:       req.Tenant,
		Name:         req.Name,
		GrantType:    req.GrantType,
		ResponseType: req.ResponseType,
		RedirectURIs: append([]string(nil), req.RedirectURIs...),
		SoftwareID:   req.SoftwareID,
		State:        ClientActive,
		Version:      1,
		CreatedAt:    a.clock(),
	}
	a.clients[id] = &clientRecord{client: client, public: req.Public}
	if req.IdempotencyKey != "" {
		a.idempotency[req.IdempotencyKey] = id
	}
	return copyClient(client), nil
}

func (a *ClientRegistrationAuditor) Update(clientID string, req UpdateRequest) (Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.clients[clientID]
	if !ok {
		return Client{}, ErrClientNotFound
	}
	if rec.client.State == ClientRevoked {
		return Client{}, ErrClientRevoked
	}
	if strings.TrimSpace(req.Name) == "" {
		return Client{}, ErrBlankClientName
	}
	if err := checkGrantMatrix(req.GrantType, req.ResponseType); err != nil {
		return Client{}, err
	}
	if rec.public && req.GrantType == "client_credentials" {
		return Client{}, ErrGrantMatrix
	}
	if err := a.validateRedirectList(req.RedirectURIs); err != nil {
		return Client{}, err
	}

	rec.client.Name = req.Name
	rec.client.GrantType = req.GrantType
	rec.client.ResponseType = req.ResponseType
	rec.client.RedirectURIs = append([]string(nil), req.RedirectURIs...)
	rec.client.Version++
	return copyClient(rec.client), nil
}

func (a *ClientRegistrationAuditor) ValidateRedirect(clientID, uri string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.clients[clientID]
	if !ok {
		return ErrClientNotFound
	}
	if rec.client.State == ClientRevoked {
		return ErrClientRevoked
	}
	if err := validateRedirectURI(uri); err != nil {
		return err
	}
	for _, registered := range rec.client.RedirectURIs {
		if registered == uri {
			return nil
		}
	}
	return ErrRedirectUnknown
}

func (a *ClientRegistrationAuditor) BindSoftware(clientID, softwareID, statement string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.clients[clientID]
	if !ok {
		return ErrClientNotFound
	}
	if rec.client.State == ClientRevoked {
		return ErrClientRevoked
	}
	iss, _, err := parseSoftwareStatement(statement)
	if err != nil {
		return err
	}
	if iss != softwareID {
		return ErrSoftwareMismatch
	}
	if rec.client.SoftwareID == softwareID {
		return nil
	}
	if a.policy.MaxRegistrationsPerSoftware > 0 &&
		a.softwareCount(softwareID) >= a.policy.MaxRegistrationsPerSoftware {
		return ErrSoftwareLimit
	}
	rec.client.SoftwareID = softwareID
	return nil
}

func (a *ClientRegistrationAuditor) Quota(tenant string) QuotaState {
	a.mu.Lock()
	defer a.mu.Unlock()

	clients := a.activeClients(tenant)
	remaining := a.policy.MaxClientsPerTenant - clients
	if remaining < 0 {
		remaining = 0
	}
	return QuotaState{
		Tenant:    tenant,
		Clients:   clients,
		Limit:     a.policy.MaxClientsPerTenant,
		Remaining: remaining,
	}
}

func (a *ClientRegistrationAuditor) Revoke(clientID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.clients[clientID]
	if !ok {
		return ErrClientNotFound
	}
	if rec.client.State == ClientRevoked {
		return nil
	}
	rec.client.State = ClientRevoked
	return nil
}

func (a *ClientRegistrationAuditor) Lookup(clientID string) (Client, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.clients[clientID]
	if !ok {
		return Client{}, false
	}
	return copyClient(rec.client), true
}

func (a *ClientRegistrationAuditor) ClientCount(tenant string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeClients(tenant)
}

func (a *ClientRegistrationAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snap := snapshot{
		Clients:     make([]snapshotRecord, 0, len(a.clients)),
		Idempotency: make(map[string]string, len(a.idempotency)),
	}
	for _, rec := range a.clients {
		snap.Clients = append(snap.Clients, snapshotRecord{
			Client: copyClient(rec.client),
			Public: rec.public,
		})
	}
	for key, id := range a.idempotency {
		snap.Idempotency[key] = id
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("encode snapshot: %w", err)
	}
	return data, nil
}

func (a *ClientRegistrationAuditor) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	clients := make(map[string]*clientRecord, len(snap.Clients))
	for _, entry := range snap.Clients {
		if entry.Client.ID == "" {
			return ErrBadSnapshot
		}
		if entry.Client.State != ClientActive && entry.Client.State != ClientRevoked {
			return ErrBadSnapshot
		}
		clients[entry.Client.ID] = &clientRecord{
			client: copyClient(entry.Client),
			public: entry.Public,
		}
	}
	idempotency := make(map[string]string, len(snap.Idempotency))
	for key, id := range snap.Idempotency {
		if _, ok := clients[id]; !ok {
			return ErrBadSnapshot
		}
		idempotency[key] = id
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.clients = clients
	a.idempotency = idempotency
	return nil
}
