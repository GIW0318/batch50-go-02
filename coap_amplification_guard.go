package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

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

const snapshotVersion = 1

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

type sourceState struct {
	TokenWindow int64 `json:"token_window"`
	Window      int64 `json:"window"`
	Requests    int   `json:"requests"`
	Bytes       int   `json:"bytes"`
}

type guardSnapshot struct {
	Version  int                    `json:"version"`
	Sources  map[string]sourceState `json:"sources"`
	Quotas   map[string]Quota       `json:"quotas"`
	Observes map[string][]string    `json:"observes"`
	Stats    Stats                  `json:"stats"`
}

// CoapAmplificationGuard admits CoAP requests and suppresses amplification.
type CoapAmplificationGuard struct {
	mu       sync.Mutex
	cfg      Config
	now      time.Time
	sources  map[string]sourceState
	quotas   map[string]Quota
	observes map[string]map[string]struct{}
	totals   Stats
}

// NewCoapAmplificationGuard returns an empty guard bound to cfg.
func NewCoapAmplificationGuard(cfg Config) *CoapAmplificationGuard {
	return &CoapAmplificationGuard{
		cfg:      cfg,
		now:      time.Unix(0, 0).UTC(),
		sources:  make(map[string]sourceState),
		quotas:   make(map[string]Quota),
		observes: make(map[string]map[string]struct{}),
	}
}

// Validate reports whether the token and amplification settings are usable.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Secret) == "" ||
		c.TokenTTLSeconds <= 0 ||
		c.WindowSeconds <= 0 ||
		c.MaxRequestsPerWindow <= 0 ||
		c.MaxResponseBytes <= 0 ||
		c.MinResponseBytes <= 0 ||
		c.BlockBudgetBytes <= 0 ||
		c.MaxSources <= 0 ||
		c.MaxQuotas <= 0 ||
		c.MaxObservesPerSource <= 0 {
		return ErrInvalidConfig
	}
	if math.IsNaN(c.MaxAmplification) || math.IsInf(c.MaxAmplification, 0) || c.MaxAmplification <= 0 {
		return ErrInvalidConfig
	}
	if c.MinResponseBytes > c.MaxResponseBytes {
		return ErrInvalidConfig
	}
	return nil
}

// SetNow sets the clock used for token windows and quota windows.
func (g *CoapAmplificationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	g.now = now
}

// VerifySource validates a token for one source address.
func (g *CoapAmplificationGuard) VerifySource(addr, token string) error {
	if strings.TrimSpace(addr) == "" {
		return ErrBadRequest
	}
	if strings.TrimSpace(token) == "" {
		return ErrBadToken
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	if err := g.cfg.Validate(); err != nil {
		return err
	}

	tokenWindow := g.windowIndex(g.cfg.TokenTTLSeconds)
	expected := sourceToken(g.cfg.Secret, addr, tokenWindow)
	if token != expected {
		return ErrBadToken
	}

	source, exists := g.sources[addr]
	if exists && source.TokenWindow == tokenWindow {
		return nil
	}
	if !exists && len(g.sources) >= g.cfg.MaxSources {
		g.pruneStaleSources(tokenWindow)
		if len(g.sources) >= g.cfg.MaxSources {
			return ErrSourceUnverified
		}
	}

	quotaWindow := g.windowIndex(g.cfg.WindowSeconds)
	if exists {
		source = rollQuotaWindow(source, quotaWindow)
	} else {
		source = sourceState{Window: quotaWindow}
	}
	source.TokenWindow = tokenWindow
	g.sources[addr] = source
	g.totals.Verified++
	return nil
}

// Handle admits one request and returns the response plan.
func (g *CoapAmplificationGuard) Handle(req Request) (Response, error) {
	if strings.TrimSpace(req.ID) == "" ||
		strings.TrimSpace(req.Addr) == "" ||
		strings.TrimSpace(req.Resource) == "" ||
		req.RequestBytes <= 0 ||
		req.ResponseBytes < 0 ||
		req.Blocks < 1 {
		return Response{}, ErrBadRequest
	}

	totalBytes := responseBytes(req.ResponseBytes, req.Blocks)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	if err := g.cfg.Validate(); err != nil {
		return Response{}, err
	}

	source, ok := g.sources[req.Addr]
	if !ok {
		return Response{}, ErrSourceUnverified
	}
	tokenWindow := g.windowIndex(g.cfg.TokenTTLSeconds)
	if source.TokenWindow != tokenWindow {
		return Response{}, ErrTokenExpired
	}

	g.totals.Requests++
	reasons := g.suppressionReasons(req, totalBytes)

	if req.Multicast {
		reasons = append(reasons, Reason{Code: ReasonMulticast})
		g.totals.Suppressed++
		return minimalResponse(req.ID, g.cfg.MinResponseBytes, reasons), nil
	}

	source = rollQuotaWindow(source, g.windowIndex(g.cfg.WindowSeconds))
	quota := g.quotaFor(req.Addr)
	payloadBytes := totalBytes
	if len(reasons) > 0 {
		payloadBytes = int64(g.cfg.MinResponseBytes)
	}
	if quotaExceeded(source, quota, payloadBytes) {
		g.sources[req.Addr] = source
		g.totals.QuotaRejections++
		return Response{}, ErrQuotaExceeded
	}

	source.Requests++
	source.Bytes += int(payloadBytes)
	g.sources[req.Addr] = source

	if len(reasons) > 0 {
		g.totals.Suppressed++
		return minimalResponse(req.ID, int(payloadBytes), reasons), nil
	}

	g.totals.Accepted++
	return Response{
		RequestID:    req.ID,
		Code:         CodeContent,
		PayloadBytes: int(payloadBytes),
	}, nil
}

// Observe registers one observe subscription for a source address.
func (g *CoapAmplificationGuard) Observe(resource, addr string) error {
	if strings.TrimSpace(resource) == "" || strings.TrimSpace(addr) == "" {
		return ErrBadRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	if err := g.cfg.Validate(); err != nil {
		return err
	}

	subscriptions := g.observes[addr]
	if _, exists := subscriptions[resource]; exists {
		return nil
	}
	if len(subscriptions) >= g.cfg.MaxObservesPerSource {
		return ErrObserveLimit
	}
	if subscriptions == nil {
		subscriptions = make(map[string]struct{})
		g.observes[addr] = subscriptions
	}
	subscriptions[resource] = struct{}{}
	g.totals.Observes++
	return nil
}

// SetQuota replaces the per source window budget.
func (g *CoapAmplificationGuard) SetQuota(addr string, q Quota) error {
	if strings.TrimSpace(addr) == "" {
		return ErrBadRequest
	}
	if q.RequestsPerWindow <= 0 || q.BytesPerWindow <= 0 {
		return ErrBadQuota
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	if err := g.cfg.Validate(); err != nil {
		return err
	}
	if _, exists := g.quotas[addr]; !exists && len(g.quotas) >= g.cfg.MaxQuotas {
		return ErrQuotaLimit
	}
	g.quotas[addr] = q
	return nil
}

// Quota returns the configured quota for a source address.
func (g *CoapAmplificationGuard) Quota(addr string) (Quota, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	quota, ok := g.quotas[addr]
	return quota, ok
}

// Snapshot serialises sources, quotas, subscriptions and counters.
func (g *CoapAmplificationGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	sources := make(map[string]sourceState, len(g.sources))
	for addr, source := range g.sources {
		sources[addr] = source
	}
	quotas := make(map[string]Quota, len(g.quotas))
	for addr, quota := range g.quotas {
		quotas[addr] = quota
	}
	observes := make(map[string][]string, len(g.observes))
	for addr, subscriptions := range g.observes {
		resources := make([]string, 0, len(subscriptions))
		for resource := range subscriptions {
			resources = append(resources, resource)
		}
		sort.Strings(resources)
		observes[addr] = resources
	}

	return json.Marshal(guardSnapshot{
		Version:  snapshotVersion,
		Sources:  sources,
		Quotas:   quotas,
		Observes: observes,
		Stats:    g.totals,
	})
}

// Restore replaces sources, quotas, subscriptions and counters.
func (g *CoapAmplificationGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot guardSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()
	if err := g.cfg.Validate(); err != nil {
		return err
	}
	if err := g.validateSnapshot(snapshot); err != nil {
		return err
	}

	sources := make(map[string]sourceState, len(snapshot.Sources))
	for addr, source := range snapshot.Sources {
		sources[addr] = source
	}
	quotas := make(map[string]Quota, len(snapshot.Quotas))
	for addr, quota := range snapshot.Quotas {
		quotas[addr] = quota
	}
	observes := make(map[string]map[string]struct{}, len(snapshot.Observes))
	for addr, resources := range snapshot.Observes {
		subscriptions := make(map[string]struct{}, len(resources))
		for _, resource := range resources {
			subscriptions[resource] = struct{}{}
		}
		observes[addr] = subscriptions
	}

	g.sources = sources
	g.quotas = quotas
	g.observes = observes
	g.totals = snapshot.Stats
	return nil
}

// Stats returns the guard wide counters.
func (g *CoapAmplificationGuard) Stats() Stats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.totals
}

func (g *CoapAmplificationGuard) ensureInitialized() {
	if g.sources == nil {
		g.sources = make(map[string]sourceState)
	}
	if g.quotas == nil {
		g.quotas = make(map[string]Quota)
	}
	if g.observes == nil {
		g.observes = make(map[string]map[string]struct{})
	}
}

func (g *CoapAmplificationGuard) windowIndex(seconds int64) int64 {
	return g.now.Unix() / seconds
}

func (g *CoapAmplificationGuard) pruneStaleSources(tokenWindow int64) {
	for addr, source := range g.sources {
		if source.TokenWindow != tokenWindow {
			delete(g.sources, addr)
		}
	}
}

func (g *CoapAmplificationGuard) quotaFor(addr string) Quota {
	if quota, ok := g.quotas[addr]; ok {
		return quota
	}
	return Quota{RequestsPerWindow: g.cfg.MaxRequestsPerWindow}
}

func (g *CoapAmplificationGuard) suppressionReasons(req Request, totalBytes int64) []Reason {
	var reasons []Reason
	if float64(totalBytes) > float64(req.RequestBytes)*g.cfg.MaxAmplification {
		reasons = append(reasons, Reason{Code: ReasonAmplification})
	}
	if totalBytes > int64(g.cfg.MaxResponseBytes) {
		reasons = append(reasons, Reason{Code: ReasonResponseTooLarge})
	}
	if totalBytes > int64(g.cfg.BlockBudgetBytes) {
		reasons = append(reasons, Reason{Code: ReasonBlockBudget})
	}
	return reasons
}

func (g *CoapAmplificationGuard) validateSnapshot(snapshot guardSnapshot) error {
	if snapshot.Stats.Requests < 0 ||
		snapshot.Stats.Accepted < 0 ||
		snapshot.Stats.Suppressed < 0 ||
		snapshot.Stats.QuotaRejections < 0 ||
		snapshot.Stats.Verified < 0 ||
		snapshot.Stats.Observes < 0 {
		return ErrBadSnapshot
	}
	if len(snapshot.Sources) > g.cfg.MaxSources || len(snapshot.Quotas) > g.cfg.MaxQuotas {
		return ErrBadSnapshot
	}
	for addr, source := range snapshot.Sources {
		if strings.TrimSpace(addr) == "" || source.Requests < 0 || source.Bytes < 0 {
			return ErrBadSnapshot
		}
	}
	for addr, quota := range snapshot.Quotas {
		if strings.TrimSpace(addr) == "" || quota.RequestsPerWindow <= 0 || quota.BytesPerWindow <= 0 {
			return ErrBadSnapshot
		}
	}
	for addr, resources := range snapshot.Observes {
		if strings.TrimSpace(addr) == "" || len(resources) > g.cfg.MaxObservesPerSource {
			return ErrBadSnapshot
		}
		seen := make(map[string]struct{}, len(resources))
		for _, resource := range resources {
			if strings.TrimSpace(resource) == "" {
				return ErrBadSnapshot
			}
			if _, exists := seen[resource]; exists {
				return ErrBadSnapshot
			}
			seen[resource] = struct{}{}
		}
	}
	return nil
}

func sourceToken(secret, addr string, tokenWindow int64) string {
	sum := sha256.Sum256([]byte(secret + ":" + addr + ":" + strconv.FormatInt(tokenWindow, 10)))
	return hex.EncodeToString(sum[:])[:16]
}

func responseBytes(responseBytes, blocks int) int64 {
	if responseBytes == 0 || blocks == 0 {
		return 0
	}
	bytes := int64(responseBytes)
	count := int64(blocks)
	if bytes > math.MaxInt64/count {
		return math.MaxInt64
	}
	return bytes * count
}

func rollQuotaWindow(source sourceState, window int64) sourceState {
	if source.Window != window {
		source.Window = window
		source.Requests = 0
		source.Bytes = 0
	}
	return source
}

func quotaExceeded(source sourceState, quota Quota, payloadBytes int64) bool {
	if source.Requests >= quota.RequestsPerWindow {
		return true
	}
	if quota.BytesPerWindow > 0 {
		remaining := int64(quota.BytesPerWindow) - int64(source.Bytes)
		if remaining < 0 || payloadBytes > remaining {
			return true
		}
	}
	return false
}

func minimalResponse(requestID string, payloadBytes int, reasons []Reason) Response {
	return Response{
		RequestID:    requestID,
		Code:         CodeMinimal,
		PayloadBytes: payloadBytes,
		Suppressed:   true,
		Reasons:      reasons,
	}
}
