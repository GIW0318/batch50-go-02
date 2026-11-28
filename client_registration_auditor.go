package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// ClientRegistrationAuditor audits self-service client registrations.
type ClientRegistrationAuditor struct {
	policy RegistrationPolicy
	mu     sync.Mutex
	now    time.Time
}

func NewClientRegistrationAuditor(policy RegistrationPolicy) *ClientRegistrationAuditor {
	return &ClientRegistrationAuditor{policy: policy}
}

func (a *ClientRegistrationAuditor) SetNow(now time.Time) {
	a.now = now
}

func (a *ClientRegistrationAuditor) Register(req RegisterRequest) (Client, error) {
	return Client{}, errNotImplemented
}

func (a *ClientRegistrationAuditor) Update(clientID string, req UpdateRequest) (Client, error) {
	return Client{}, errNotImplemented
}

func (a *ClientRegistrationAuditor) ValidateRedirect(clientID, uri string) error {
	return errNotImplemented
}

func (a *ClientRegistrationAuditor) BindSoftware(clientID, softwareID, statement string) error {
	return errNotImplemented
}

func (a *ClientRegistrationAuditor) Quota(tenant string) QuotaState {
	return QuotaState{}
}

func (a *ClientRegistrationAuditor) Revoke(clientID string) error {
	return errNotImplemented
}

func (a *ClientRegistrationAuditor) Lookup(clientID string) (Client, bool) {
	return Client{}, false
}

func (a *ClientRegistrationAuditor) ClientCount(tenant string) int {
	return 0
}

func (a *ClientRegistrationAuditor) CheckGrantMatrix(grantType, responseType string) error {
	return errNotImplemented
}

func (a *ClientRegistrationAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *ClientRegistrationAuditor) Restore(data []byte) error {
	return errNotImplemented
}
