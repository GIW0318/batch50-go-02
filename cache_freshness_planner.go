package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	ActionFresh      = "fresh"
	ActionRevalidate = "revalidate"
	ActionStale      = "stale"
	ActionOrigin     = "origin"
	ActionWait       = "wait"
	ActionMiss       = "miss"
)

const (
	SourceCache       = "cache"
	SourceOrigin      = "origin"
	SourceRevalidated = "revalidated"
)

var (
	ErrInvalidKey    = errors.New("key is required")
	ErrKeyExists     = errors.New("cache entry already stored")
	ErrKeyNotFound   = errors.New("cache entry not found")
	ErrNoStore       = errors.New("no-store entry must not be stored")
	ErrPrivateShared = errors.New("private entry cannot enter a shared planner")
	ErrBadVary       = errors.New("vary name list must not be empty")
	ErrBadEntry      = errors.New("entry has no freshness metadata")
	ErrBadSnapshot   = errors.New("invalid cache snapshot")
	ErrBadClock      = errors.New("clock source is not configured")
)

// Entry is one stored response together with its freshness metadata.
type Entry struct {
	Key                  string            `json:"key"`
	Status               int               `json:"status"`
	StoredAt             time.Time         `json:"stored_at"`
	InitialAge           time.Duration     `json:"initial_age"`
	MaxAge               time.Duration     `json:"max_age"`
	SMaxAge              time.Duration     `json:"s_max_age"`
	NoStore              bool              `json:"no_store"`
	Private              bool              `json:"private"`
	MustRevalidate       bool              `json:"must_revalidate"`
	StaleWhileRevalidate time.Duration     `json:"stale_while_revalidate"`
	StaleIfError         time.Duration     `json:"stale_if_error"`
	ETag                 string            `json:"etag"`
	Body                 []byte            `json:"body"`
	Headers              map[string]string `json:"headers"`
}

// Request is an incoming request used to derive a cache key.
type Request struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
}

// Verdict tells the caller how a cache entry may be used at a point in time.
type Verdict struct {
	Key      string        `json:"key"`
	Action   string        `json:"action"`
	Source   string        `json:"source"`
	Age      time.Duration `json:"age"`
	FreshFor time.Duration `json:"fresh_for"`
	Reason   string        `json:"reason"`
	Degraded bool          `json:"degraded"`
}

// Stats counts planner activity since the last reset.
type Stats struct {
	Hits          int `json:"hits"`
	Misses        int `json:"misses"`
	Revalidations int `json:"revalidations"`
	OriginFetches int `json:"origin_fetches"`
	StaleServed   int `json:"stale_served"`
	Purges        int `json:"purges"`
}

// PlannerOptions selects the planner role and hard limits.
type PlannerOptions struct {
	Shared     bool `json:"shared"`
	MaxEntries int  `json:"max_entries"`
	MaxVary    int  `json:"max_vary"`
}

// CacheFreshnessPlanner decides reuse, revalidation and origin fetches.
type CacheFreshnessPlanner struct {
	mu      sync.Mutex
	opt     PlannerOptions
	clock   func() time.Time
	entries map[string]Entry
	vary    map[string][]string
	filling map[string]bool
	stats   Stats
}

func NewCacheFreshnessPlanner(opt PlannerOptions) *CacheFreshnessPlanner {
	return &CacheFreshnessPlanner{opt: opt}
}

func (p *CacheFreshnessPlanner) SetClock(fn func() time.Time) error {
	return errNotImplemented
}

func (p *CacheFreshnessPlanner) Store(key string, e Entry) error {
	return errNotImplemented
}

func (p *CacheFreshnessPlanner) Entry(key string) (Entry, bool) {
	return Entry{}, false
}

func (p *CacheFreshnessPlanner) Lookup(key string, at time.Time) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (p *CacheFreshnessPlanner) Revalidate(key string, at time.Time, notModified bool) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (p *CacheFreshnessPlanner) SetVary(key string, names []string) error {
	return errNotImplemented
}

func (p *CacheFreshnessPlanner) Vary(key string) []string {
	return nil
}

func (p *CacheFreshnessPlanner) Key(req Request) (string, error) {
	return "", errNotImplemented
}

func (p *CacheFreshnessPlanner) Purge(key string) error {
	return errNotImplemented
}

func (p *CacheFreshnessPlanner) Stats() Stats {
	return Stats{}
}

func (p *CacheFreshnessPlanner) ResetStats() error {
	return errNotImplemented
}

func (p *CacheFreshnessPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *CacheFreshnessPlanner) Restore(data []byte) error {
	return errNotImplemented
}
