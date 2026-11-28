package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	SpanActive    = "active"
	SpanFinished  = "finished"
	SpanCancelled = "cancelled"
	SpanExpired   = "expired"
)

var (
	ErrBadContext     = errors.New("request identity is required")
	ErrBadBudget      = errors.New("budget must be positive and within the cap")
	ErrBadDuration    = errors.New("duration must be positive")
	ErrReserveExceeds = errors.New("reserve exceeds the remaining budget")
	ErrSpanNotFound   = errors.New("span not found")
	ErrSpanFinished   = errors.New("span is already finished")
	ErrLimitExceeded  = errors.New("span tree exceeds the configured limits")
	ErrReasonTooLong  = errors.New("cancel reason is too long")
	ErrBadSnapshot    = errors.New("invalid relay snapshot")
)

// Context is the inbound request identity and optional upstream deadline.
type Context struct {
	Tenant   string    `json:"tenant"`
	Request  string    `json:"request"`
	Deadline time.Time `json:"deadline"`
}

// Span is one node of a request tree with a hard deadline.
type Span struct {
	ID           string        `json:"id"`
	Parent       string        `json:"parent"`
	Request      string        `json:"request"`
	Depth        int           `json:"depth"`
	State        string        `json:"state"`
	Outcome      string        `json:"outcome"`
	CancelReason string        `json:"cancel_reason"`
	Deadline     time.Time     `json:"deadline"`
	Budget       time.Duration `json:"budget"`
	Reserved     time.Duration `json:"reserved"`
}

// Stats counts relay activity since the last reset.
type Stats struct {
	Started   int           `json:"started"`
	Active    int           `json:"active"`
	Finished  int           `json:"finished"`
	Cancelled int           `json:"cancelled"`
	Spans     int           `json:"spans"`
	MaxDepth  int           `json:"max_depth"`
	Reserved  time.Duration `json:"reserved"`
}

// RelayConfig caps tree width, span count and cancel reason size.
type RelayConfig struct {
	MaxSpans     int           `json:"max_spans"`
	MaxChildren  int           `json:"max_children"`
	MaxReasonLen int           `json:"max_reason_len"`
	MaxBudget    time.Duration `json:"max_budget"`
}

// DeadlineBudgetRelay propagates deadlines and per hop reserves.
type DeadlineBudgetRelay struct {
	mu    sync.Mutex
	cfg   RelayConfig
	clock func() time.Time
	spans map[string]Span
	order []string
	last  time.Time
	seq   uint64
	stats Stats
}

func NewDeadlineBudgetRelay(cfg RelayConfig) *DeadlineBudgetRelay {
	return &DeadlineBudgetRelay{
		cfg:   cfg,
		clock: time.Now,
		spans: make(map[string]Span),
	}
}

func (r *DeadlineBudgetRelay) SetClock(now func() time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now == nil {
		r.clock = time.Now
	} else {
		r.clock = now
	}
	return nil
}

// monoNow returns the injected clock reading while keeping a monotonic high
// water mark so a wall clock rollback cannot stretch a remaining budget.
func (r *DeadlineBudgetRelay) monoNow() time.Time {
	now := r.clock()
	if now.After(r.last) {
		r.last = now
		return now
	}
	return r.last
}

func (r *DeadlineBudgetRelay) remainingLocked(s Span) time.Duration {
	now := r.monoNow()
	if !now.Before(s.Deadline) {
		return 0
	}
	return s.Deadline.Sub(now)
}

// observeNow folds an explicit sample time into the monotonic high water
// mark so neither injected-clock nor wall clock rollbacks extend budgets.
func (r *DeadlineBudgetRelay) observeNow(at time.Time) time.Time {
	now := r.monoNow()
	if at.After(now) {
		r.last = at
		return at
	}
	return now
}

func (r *DeadlineBudgetRelay) nextIDLocked() string {
	r.seq++
	return fmt.Sprintf("span-%d", r.seq)
}

func (r *DeadlineBudgetRelay) Start(parent Context, budget time.Duration) (Span, error) {
	if strings.TrimSpace(parent.Request) == "" {
		return Span{}, ErrBadContext
	}
	if budget <= 0 || budget > r.cfg.MaxBudget {
		return Span{}, ErrBadBudget
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.cfg.MaxSpans > 0 && len(r.spans) >= r.cfg.MaxSpans {
		return Span{}, ErrLimitExceeded
	}

	now := r.monoNow()
	deadline := now.Add(budget)
	if !parent.Deadline.IsZero() && parent.Deadline.Before(deadline) {
		deadline = parent.Deadline
	}

	span := Span{
		ID:       r.nextIDLocked(),
		Request:  parent.Request,
		Depth:    0,
		State:    SpanActive,
		Deadline: deadline,
		Budget:   budget,
	}
	r.spans[span.ID] = span
	r.order = append(r.order, span.ID)

	r.stats.Started++
	r.stats.Active++
	r.stats.Spans++
	if r.stats.MaxDepth < span.Depth {
		r.stats.MaxDepth = span.Depth
	}
	return span, nil
}

func (r *DeadlineBudgetRelay) Child(parent Span, reserve time.Duration) (Span, error) {
	if reserve <= 0 {
		return Span{}, ErrBadDuration
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.spans[parent.ID]
	if !ok {
		return Span{}, ErrSpanNotFound
	}
	if stored.State != SpanActive {
		if stored.State == SpanExpired {
			return Span{}, ErrReserveExceeds
		}
		return Span{}, ErrSpanFinished
	}

	remaining := r.remainingLocked(stored)
	if reserve > remaining {
		return Span{}, ErrReserveExceeds
	}

	if r.cfg.MaxSpans > 0 && len(r.spans) >= r.cfg.MaxSpans {
		return Span{}, ErrLimitExceeded
	}
	childCount := 0
	for _, id := range r.order {
		if r.spans[id].Parent == stored.ID {
			childCount++
		}
	}
	if r.cfg.MaxChildren > 0 && childCount >= r.cfg.MaxChildren {
		return Span{}, ErrLimitExceeded
	}

	span := Span{
		ID:       r.nextIDLocked(),
		Parent:   stored.ID,
		Request:  stored.Request,
		Depth:    stored.Depth + 1,
		State:    SpanActive,
		Deadline: stored.Deadline.Add(-reserve),
		Budget:   reserve,
	}
	r.spans[span.ID] = span
	r.order = append(r.order, span.ID)

	r.stats.Active++
	r.stats.Spans++
	if r.stats.MaxDepth < span.Depth {
		r.stats.MaxDepth = span.Depth
	}
	return span, nil
}

func (r *DeadlineBudgetRelay) Remaining(s Span, at time.Time) (time.Duration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.spans[s.ID]
	if !ok {
		return 0, ErrSpanNotFound
	}
	now := r.observeNow(at)
	if !now.Before(stored.Deadline) {
		return 0, nil
	}
	return stored.Deadline.Sub(now), nil
}

func (r *DeadlineBudgetRelay) Reserve(s Span, d time.Duration) error {
	if d <= 0 {
		return ErrBadDuration
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.spans[s.ID]
	if !ok {
		return ErrSpanNotFound
	}
	if stored.State != SpanActive {
		return ErrSpanFinished
	}

	if stored.Reserved+d > r.remainingLocked(stored) {
		return ErrReserveExceeds
	}
	stored.Reserved += d
	r.spans[s.ID] = stored
	r.stats.Reserved += d
	return nil
}

func (r *DeadlineBudgetRelay) Cancel(s Span, reason string) error {
	if len([]rune(reason)) > r.cfg.MaxReasonLen {
		return ErrReasonTooLong
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	root, ok := r.spans[s.ID]
	if !ok {
		return ErrSpanNotFound
	}

	for _, node := range r.subtreeLocked(root) {
		if node.State == SpanCancelled {
			if node.CancelReason == reason {
				continue
			}
			node.CancelReason = reason
			r.spans[node.ID] = node
			continue
		}

		node.CancelReason = reason
		if node.State == SpanFinished {
			r.spans[node.ID] = node
			continue
		}

		node.State = SpanCancelled
		r.spans[node.ID] = node
		r.stats.Active--
		r.stats.Cancelled++
	}
	return nil
}

func (r *DeadlineBudgetRelay) subtreeLocked(root Span) []Span {
	nodes := []Span{root}
	for i := 0; i < len(nodes); i++ {
		current := nodes[i]
		for _, id := range r.order {
			span := r.spans[id]
			if span.Parent == current.ID {
				nodes = append(nodes, span)
			}
		}
	}
	return nodes
}

func (r *DeadlineBudgetRelay) Finish(s Span, outcome string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.spans[s.ID]
	if !ok {
		return ErrSpanNotFound
	}
	if stored.State == SpanFinished || stored.State == SpanCancelled {
		return ErrSpanFinished
	}

	stored.State = SpanFinished
	stored.Outcome = outcome
	r.spans[s.ID] = stored

	r.stats.Active--
	r.stats.Finished++
	return nil
}

func (r *DeadlineBudgetRelay) Expired(s Span, at time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.spans[s.ID]
	if !ok {
		return true
	}
	now := r.observeNow(at)
	return !now.Before(stored.Deadline)
}

func (r *DeadlineBudgetRelay) Span(id string) (Span, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	span, ok := r.spans[id]
	return span, ok
}

func (r *DeadlineBudgetRelay) Children(s Span) []Span {
	r.mu.Lock()
	defer r.mu.Unlock()

	children := make([]Span, 0)
	for _, id := range r.order {
		span := r.spans[id]
		if span.Parent == s.ID {
			children = append(children, span)
		}
	}
	return children
}

func (r *DeadlineBudgetRelay) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

func (r *DeadlineBudgetRelay) ResetStats() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := Stats{Spans: len(r.spans)}
	maxDepth := 0
	for _, span := range r.spans {
		switch span.State {
		case SpanActive, SpanExpired:
			stats.Active++
		case SpanFinished:
			stats.Finished++
		case SpanCancelled:
			stats.Cancelled++
		}
		stats.Reserved += span.Reserved
		if span.Depth > maxDepth {
			maxDepth = span.Depth
		}
	}
	stats.MaxDepth = maxDepth
	r.stats = stats
	return nil
}

type relaySnapshot struct {
	Version int       `json:"version"`
	Spans   []Span    `json:"spans"`
	Stats   Stats     `json:"stats"`
	Last    time.Time `json:"last"`
	Seq     uint64    `json:"seq"`
}

func (r *DeadlineBudgetRelay) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	spans := make([]Span, 0, len(r.order))
	for _, id := range r.order {
		spans = append(spans, r.spans[id])
	}
	data, err := json.Marshal(relaySnapshot{
		Version: 1,
		Spans:   spans,
		Stats:   r.stats,
		Last:    r.last,
		Seq:     r.seq,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

func (r *DeadlineBudgetRelay) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap relaySnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snap.Version != 1 {
		return fmt.Errorf("%w: unsupported version %d", ErrBadSnapshot, snap.Version)
	}

	spans := make(map[string]Span, len(snap.Spans))
	order := make([]string, 0, len(snap.Spans))
	stats := snap.Stats
	stats.Active = 0
	maxDepth := 0
	maxSeq := uint64(0)

	for _, span := range snap.Spans {
		if span.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := spans[span.ID]; exists {
			return fmt.Errorf("%w: duplicate span id %q", ErrBadSnapshot, span.ID)
		}
		switch span.State {
		case SpanActive, SpanExpired:
			span.State = SpanExpired
		case SpanFinished, SpanCancelled:
		default:
			return fmt.Errorf("%w: unknown state %q", ErrBadSnapshot, span.State)
		}
		spans[span.ID] = span
		order = append(order, span.ID)
		if span.Depth > maxDepth {
			maxDepth = span.Depth
		}
		var n uint64
		if _, err := fmt.Sscanf(span.ID, "span-%d", &n); err == nil && n > maxSeq {
			maxSeq = n
		}
	}

	for _, id := range order {
		span := spans[id]
		if span.Parent != "" {
			parent, ok := spans[span.Parent]
			if !ok {
				return fmt.Errorf("%w: missing parent %q", ErrBadSnapshot, span.Parent)
			}
			if span.Depth != parent.Depth+1 {
				return fmt.Errorf("%w: depth mismatch for %q", ErrBadSnapshot, span.ID)
			}
		} else if span.Depth != 0 {
			return fmt.Errorf("%w: root span %q must be depth 0", ErrBadSnapshot, span.ID)
		}
		if span.Budget <= 0 || span.Reserved < 0 {
			return fmt.Errorf("%w: invalid budget on %q", ErrBadSnapshot, span.ID)
		}
	}

	stats.Spans = len(spans)
	stats.MaxDepth = maxDepth
	stats.Reserved = 0
	for _, span := range spans {
		stats.Reserved += span.Reserved
	}
	if snap.Seq > maxSeq {
		maxSeq = snap.Seq
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.spans = spans
	r.order = order
	r.stats = stats
	r.last = snap.Last
	r.seq = maxSeq
	return nil
}
