package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	CodeContent = "2.05"
	CodeMinimal = "2.03"
)

const (
	ReasonAmplification    = "amplification_ratio"
	ReasonResponseTooLarge = "response_too_large"
	ReasonBlockBudget      = "block_budget"
	ReasonMulticast        = "multicast_suppressed"
)

var (
	ErrInvalidConfig    = errors.New("invalid guard config")
	ErrBadRequest       = errors.New("invalid coap request")
	ErrBadToken         = errors.New("invalid source token")
	ErrTokenExpired     = errors.New("source token expired")
	ErrSourceUnverified = errors.New("source not verified")
	ErrQuotaExceeded    = errors.New("source quota exceeded")
	ErrQuotaLimit       = errors.New("quota entries limit reached")
	ErrBadQuota         = errors.New("invalid quota")
	ErrObserveLimit     = errors.New("observe subscriptions limit reached")
	ErrBadSnapshot      = errors.New("invalid guard snapshot")
)

// Config holds the token settings, amplification limits and entry caps.
type Config struct {
	Secret               string  `json:"secret"`
	TokenTTLSeconds      int64   `json:"token_ttl_seconds"`
	MaxAmplification     float64 `json:"max_amplification"`
	MaxResponseBytes     int     `json:"max_response_bytes"`
	MinResponseBytes     int     `json:"min_response_bytes"`
	BlockBudgetBytes     int     `json:"block_budget_bytes"`
	MaxRequestsPerWindow int     `json:"max_requests_per_window"`
	WindowSeconds        int64   `json:"window_seconds"`
	MaxSources           int     `json:"max_sources"`
	MaxObservesPerSource int     `json:"max_observes_per_source"`
	MaxQuotas            int     `json:"max_quotas"`
}

// Quota is the per source window budget.
type Quota struct {
	RequestsPerWindow int `json:"requests_per_window"`
	BytesPerWindow    int `json:"bytes_per_window"`
}

// Reason explains one suppression signal.
type Reason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Request is one incoming CoAP request with its planned response size.
type Request struct {
	ID            string `json:"id"`
	Addr          string `json:"addr"`
	Resource      string `json:"resource"`
	RequestBytes  int    `json:"request_bytes"`
	ResponseBytes int    `json:"response_bytes"`
	Blocks        int    `json:"blocks"`
	Multicast     bool   `json:"multicast"`
}

// Response is the admission decision for one request.
type Response struct {
	RequestID    string   `json:"request_id"`
	Code         string   `json:"code"`
	PayloadBytes int      `json:"payload_bytes"`
	Suppressed   bool     `json:"suppressed"`
	Reasons      []Reason `json:"reasons"`
}

// Stats is the guard wide counter set.
type Stats struct {
	Requests        int `json:"requests"`
	Accepted        int `json:"accepted"`
	Suppressed      int `json:"suppressed"`
	QuotaRejections int `json:"quota_rejections"`
	Verified        int `json:"verified"`
	Observes        int `json:"observes"`
}

// CoapAmplificationGuard admits CoAP requests and suppresses amplification.
type CoapAmplificationGuard struct {
	mu       sync.Mutex
	cfg      Config
	now      time.Time
	sources  map[string]int64
	quotas   map[string]Quota
	observes map[string]int
	window   int64
	counts   map[string]int
	bytes    map[string]int
	totals   Stats
}

// NewCoapAmplificationGuard returns an empty guard bound to cfg.
func NewCoapAmplificationGuard(cfg Config) *CoapAmplificationGuard {
	return &CoapAmplificationGuard{cfg: cfg}
}

// Validate reports whether the token and amplification settings are usable.
func (c Config) Validate() error {
	return errNotImplemented
}

// SetNow sets the clock used for token windows and quota windows.
func (g *CoapAmplificationGuard) SetNow(now time.Time) {
}

// VerifySource validates a token for one source address.
func (g *CoapAmplificationGuard) VerifySource(addr, token string) error {
	return errNotImplemented
}

// Handle admits one request and returns the response plan.
func (g *CoapAmplificationGuard) Handle(req Request) (Response, error) {
	return Response{}, errNotImplemented
}

// Observe registers one observe subscription for a source address.
func (g *CoapAmplificationGuard) Observe(resource, addr string) error {
	return errNotImplemented
}

// SetQuota replaces the per source window budget.
func (g *CoapAmplificationGuard) SetQuota(addr string, q Quota) error {
	return errNotImplemented
}

// Quota returns the configured quota for a source address.
func (g *CoapAmplificationGuard) Quota(addr string) (Quota, bool) {
	return Quota{}, false
}

// Snapshot serialises sources, quotas, subscriptions and counters.
func (g *CoapAmplificationGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces sources, quotas, subscriptions and counters.
func (g *CoapAmplificationGuard) Restore(data []byte) error {
	return errNotImplemented
}

// Stats returns the guard wide counters.
func (g *CoapAmplificationGuard) Stats() Stats {
	return Stats{}
}
