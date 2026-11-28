package task

import (
	"encoding/json"
	"errors"
	"net/textproto"
	"sort"
	"strings"
	"sync"
	"time"
)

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
	ErrInvalidKey     = errors.New("key is required")
	ErrKeyExists      = errors.New("cache entry already stored")
	ErrKeyNotFound    = errors.New("cache entry not found")
	ErrNoStore        = errors.New("no-store entry must not be stored")
	ErrPrivateShared  = errors.New("private entry cannot enter a shared planner")
	ErrBadVary        = errors.New("vary name list must not be empty")
	ErrBadEntry       = errors.New("entry has no freshness metadata")
	ErrBadSnapshot    = errors.New("invalid cache snapshot")
	ErrBadClock       = errors.New("clock source is not configured")
	ErrTooManyEntries = errors.New("entry capacity exceeded")
	ErrTooManyVary    = errors.New("vary name capacity exceeded")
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

// plannerSnapshot is the on-wire shape used by Snapshot/Restore.
type plannerSnapshot struct {
	Entries map[string]Entry    `json:"entries"`
	Vary    map[string][]string `json:"vary"`
	Stats   Stats               `json:"stats"`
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
	return &CacheFreshnessPlanner{
		opt:     opt,
		entries: map[string]Entry{},
		vary:    map[string][]string{},
		filling: map[string]bool{},
	}
}

func (p *CacheFreshnessPlanner) SetClock(fn func() time.Time) error {
	if fn == nil {
		return ErrBadClock
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clock = fn
	return nil
}

func (p *CacheFreshnessPlanner) Store(key string, e Entry) error {
	if strings.TrimSpace(key) == "" {
		return ErrInvalidKey
	}
	if e.NoStore {
		return ErrNoStore
	}
	if e.MaxAge <= 0 && e.SMaxAge <= 0 {
		return ErrBadEntry
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.opt.Shared && e.Private {
		return ErrPrivateShared
	}
	if _, ok := p.entries[key]; ok {
		return ErrKeyExists
	}
	if p.opt.MaxEntries > 0 && len(p.entries) >= p.opt.MaxEntries {
		return ErrTooManyEntries
	}

	e.Key = key
	p.entries[key] = cloneEntry(e)
	return nil
}

func (p *CacheFreshnessPlanner) Entry(key string) (Entry, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[key]
	if !ok {
		return Entry{}, false
	}
	return cloneEntry(e), true
}

func (p *CacheFreshnessPlanner) Lookup(key string, at time.Time) (Verdict, error) {
	if strings.TrimSpace(key) == "" {
		return Verdict{}, ErrInvalidKey
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	e, ok := p.entries[key]
	if !ok {
		return Verdict{Key: key, Action: ActionMiss}, ErrKeyNotFound
	}

	age := apparentAge(e, at)
	lifetime := p.roleLifetime(e)
	freshFor := lifetime - age
	if freshFor < 0 {
		freshFor = 0
	}

	if lifetime > 0 && age < lifetime {
		return Verdict{
			Key:      key,
			Action:   ActionFresh,
			Source:   SourceCache,
			Age:      age,
			FreshFor: freshFor,
			Reason:   "fresh",
		}, nil
	}

	// The entry is stale relative to the role lifetime from here on.

	// must-revalidate forbids every stale fallback, including stale-if-error.
	if e.MustRevalidate {
		return Verdict{
			Key:    key,
			Action: ActionRevalidate,
			Source: SourceCache,
			Age:    age,
			Reason: "must-revalidate",
		}, nil
	}

	// stale-while-revalidate is a window measured from the freshness boundary.
	staleFor := age - lifetime
	if e.StaleWhileRevalidate > 0 && staleFor < e.StaleWhileRevalidate {
		return Verdict{
			Key:      key,
			Action:   ActionStale,
			Source:   SourceCache,
			Age:      age,
			FreshFor: 0,
			Reason:   "stale-while-revalidate",
			Degraded: true,
		}, nil
	}

	// Shared caches treat the gap between s-maxage and max-age as a
	// conditional revalidation zone instead of a full origin refill.
	if p.opt.Shared && e.SMaxAge > 0 && e.MaxAge > 0 && age < e.MaxAge {
		return Verdict{
			Key:    key,
			Action: ActionRevalidate,
			Source: SourceCache,
			Age:    age,
			Reason: "proxy-revalidate",
		}, nil
	}

	// Fully stale: hand the single origin fill slot to one caller only.
	if p.filling[key] {
		return Verdict{
			Key:    key,
			Action: ActionWait,
			Age:    age,
			Reason: "origin fill in progress",
		}, nil
	}
	p.filling[key] = true
	return Verdict{
		Key:    key,
		Action: ActionOrigin,
		Source: SourceOrigin,
		Age:    age,
		Reason: "origin refill required",
	}, nil
}

func (p *CacheFreshnessPlanner) Revalidate(key string, at time.Time, notModified bool) (Verdict, error) {
	if strings.TrimSpace(key) == "" {
		return Verdict{}, ErrInvalidKey
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	e, ok := p.entries[key]
	if !ok {
		delete(p.filling, key)
		return Verdict{Key: key, Action: ActionMiss}, ErrKeyNotFound
	}
	delete(p.filling, key)

	if !notModified {
		delete(p.entries, key)
		p.stats.OriginFetches++
		return Verdict{
			Key:    key,
			Action: ActionOrigin,
			Source: SourceOrigin,
			Reason: "representation changed",
		}, nil
	}

	// 304 Not Modified: keep body and validator. Shift the residence window
	// so the accumulated apparent age is carried forward rather than reset,
	// while the successful revalidation opens a fresh lifetime.
	age := apparentAge(e, at)
	e.StoredAt = at.Add(-age)
	e.InitialAge = age
	p.entries[key] = e
	p.stats.Revalidations++

	lifetime := p.roleLifetime(e)
	freshFor := lifetime - age
	if freshFor < 0 {
		freshFor = 0
	}
	return Verdict{
		Key:      key,
		Action:   ActionFresh,
		Source:   SourceRevalidated,
		Age:      age,
		FreshFor: freshFor,
		Reason:   "not modified",
	}, nil
}

func (p *CacheFreshnessPlanner) SetVary(key string, names []string) error {
	if strings.TrimSpace(key) == "" {
		return ErrInvalidKey
	}

	normalized := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, name := range names {
		canonical := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(name))
		if canonical == "" {
			continue
		}
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		normalized = append(normalized, canonical)
	}
	if len(normalized) == 0 {
		return ErrBadVary
	}
	sort.Strings(normalized)

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.opt.MaxVary > 0 && len(normalized) > p.opt.MaxVary {
		return ErrTooManyVary
	}
	p.vary[key] = normalized
	return nil
}

func (p *CacheFreshnessPlanner) Vary(key string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	names, ok := p.vary[key]
	if !ok {
		return nil
	}
	return append([]string(nil), names...)
}

func (p *CacheFreshnessPlanner) Key(req Request) (string, error) {
	if strings.TrimSpace(req.Method) == "" && strings.TrimSpace(req.Path) == "" {
		return "", ErrInvalidKey
	}

	p.mu.Lock()
	nameSet := map[string]struct{}{}
	for _, names := range p.vary {
		for _, name := range names {
			nameSet[name] = struct{}{}
		}
	}
	p.mu.Unlock()

	headerValues := map[string]string{}
	for name, value := range req.Headers {
		headerValues[textproto.CanonicalMIMEHeaderKey(name)] = value
	}

	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)

	var builder strings.Builder
	builder.WriteString(req.Method)
	builder.WriteByte('\n')
	builder.WriteString(req.Path)
	for _, name := range names {
		builder.WriteByte('\n')
		builder.WriteString(name)
		builder.WriteByte('=')
		builder.WriteString(headerValues[name])
	}
	return builder.String(), nil
}

func (p *CacheFreshnessPlanner) Purge(key string) error {
	if strings.TrimSpace(key) == "" {
		return ErrInvalidKey
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.entries[key]; !ok {
		return ErrKeyNotFound
	}
	delete(p.entries, key)
	delete(p.filling, key)
	p.stats.Purges++
	return nil
}

func (p *CacheFreshnessPlanner) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *CacheFreshnessPlanner) ResetStats() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stats = Stats{}
	return nil
}

func (p *CacheFreshnessPlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	snap := plannerSnapshot{
		Entries: make(map[string]Entry, len(p.entries)),
		Vary:    make(map[string][]string, len(p.vary)),
		Stats:   p.stats,
	}
	for key, e := range p.entries {
		snap.Entries[key] = cloneEntry(e)
	}
	for key, names := range p.vary {
		snap.Vary[key] = append([]string(nil), names...)
	}
	return json.Marshal(snap)
}

func (p *CacheFreshnessPlanner) Restore(data []byte) error {
	var snap plannerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	entries := make(map[string]Entry, len(snap.Entries))
	for key, e := range snap.Entries {
		entries[key] = cloneEntry(e)
	}
	vary := make(map[string][]string, len(snap.Vary))
	for key, names := range snap.Vary {
		vary[key] = append([]string(nil), names...)
	}

	// Purge and origin counters keep accumulating; a snapshot never rolls
	// them backwards.
	stats := snap.Stats
	if p.stats.Purges > stats.Purges {
		stats.Purges = p.stats.Purges
	}
	if p.stats.OriginFetches > stats.OriginFetches {
		stats.OriginFetches = p.stats.OriginFetches
	}

	p.entries = entries
	p.vary = vary
	p.filling = map[string]bool{}
	p.stats = stats
	return nil
}

// roleLifetime picks the freshness lifetime enforced for this planner role.
func (p *CacheFreshnessPlanner) roleLifetime(e Entry) time.Duration {
	if p.opt.Shared && e.SMaxAge > 0 {
		return e.SMaxAge
	}
	return e.MaxAge
}

// apparentAge is the larger of the upstream declared age and the local
// residence time, truncated at zero.
func apparentAge(e Entry, at time.Time) time.Duration {
	age := e.InitialAge
	if local := at.Sub(e.StoredAt); local > age {
		age = local
	}
	if age < 0 {
		age = 0
	}
	return age
}

func cloneEntry(e Entry) Entry {
	clone := e
	if e.Body != nil {
		clone.Body = append([]byte(nil), e.Body...)
	}
	if e.Headers != nil {
		clone.Headers = make(map[string]string, len(e.Headers))
		for key, value := range e.Headers {
			clone.Headers[key] = value
		}
	}
	return clone
}
