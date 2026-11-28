package task

import (
	"encoding/json"
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalidLimit      = errors.New("invalid memory limit")
	ErrTargetOutOfRange  = errors.New("balloon target out of range")
	ErrReservedFloor     = errors.New("target would fall below the reserved floor")
	ErrBadPageCount      = errors.New("page count must be positive")
	ErrBadAck            = errors.New("invalid acknowledgement")
	ErrStaleGeneration   = errors.New("acknowledgement refers to an expired generation")
	ErrBadPolicy         = errors.New("invalid balloon policy")
	ErrInvalidNeed       = errors.New("reclaim need must be positive")
	ErrOversubLimit      = errors.New("oversubscription ratio exceeds the policy cap")
	ErrGuestUnresponsive = errors.New("guest did not acknowledge balloon deflation")
	ErrBadSnapshot       = errors.New("invalid balloon snapshot")
)

type Policy struct {
	PageSize        int           `json:"page_size"`
	MaxOversubRatio float64       `json:"max_oversub_ratio"`
	MaxUnacked      int           `json:"max_unacked"`
	AckTimeout      time.Duration `json:"ack_timeout"`
	HistoryLimit    int           `json:"history_limit"`
}

type Ack struct {
	Gen       int `json:"gen"`
	Requested int `json:"requested"`
	Accepted  int `json:"accepted"`
	Target    int `json:"target"`
	Actual    int `json:"actual"`
	Pending   int `json:"pending"`
}

type Usage struct {
	Total          int   `json:"total"`
	Reserved       int   `json:"reserved"`
	Target         int   `json:"target"`
	Actual         int   `json:"actual"`
	Pending        int   `json:"pending"`
	Reclaimed      int   `json:"reclaimed"`
	Gen            int   `json:"gen"`
	Unacked        int   `json:"unacked"`
	Uncooperative  bool  `json:"uncooperative"`
	AvailableBytes int64 `json:"available_bytes"`
	ReclaimedBytes int64 `json:"reclaimed_bytes"`
}

type Plan struct {
	Need           int   `json:"need"`
	Granted        int   `json:"granted"`
	Deficit        int   `json:"deficit"`
	Steps          []int `json:"steps"`
	Oversubscribed bool  `json:"oversubscribed"`
}

type Observation struct {
	Gen      int       `json:"gen"`
	Freed    int       `json:"freed"`
	Credited int       `json:"credited"`
	At       time.Time `json:"at"`
}

type BalloonMemoryGovernor struct {
	mu              sync.Mutex
	policy          Policy
	now             time.Time
	total           int
	reserved        int
	target          int
	actual          int
	pending         int
	reclaimed       int
	gen             int
	genRequested    int
	genCredited     int
	unacked         int
	uncooperative   bool
	lastAckedTarget int
	lastAckAt       time.Time
	history         []Observation
}

type governorSnapshot struct {
	Policy          Policy        `json:"policy"`
	Now             time.Time     `json:"now"`
	Total           int           `json:"total"`
	Reserved        int           `json:"reserved"`
	Target          int           `json:"target"`
	Actual          int           `json:"actual"`
	Pending         int           `json:"pending"`
	Reclaimed       int           `json:"reclaimed"`
	Gen             int           `json:"gen"`
	GenRequested    int           `json:"gen_requested"`
	GenCredited     int           `json:"gen_credited"`
	Unacked         int           `json:"unacked"`
	Uncooperative   bool          `json:"uncooperative"`
	LastAckedTarget int           `json:"last_acked_target"`
	LastAckAt       time.Time     `json:"last_ack_at"`
	History         []Observation `json:"history"`
}

func NewBalloonMemoryGovernor(policy Policy) *BalloonMemoryGovernor {
	return &BalloonMemoryGovernor{policy: policy}
}

func validatePolicy(p Policy) bool {
	return p.PageSize > 0 &&
		p.MaxOversubRatio >= 0 &&
		p.MaxUnacked > 0 &&
		p.AckTimeout > 0 &&
		p.HistoryLimit > 0
}

func (g *BalloonMemoryGovernor) oversubLocked() bool {
	if g.policy.MaxOversubRatio <= 0 {
		return false
	}
	if g.actual <= 0 {
		return true
	}
	return float64(g.total)/float64(g.actual) > g.policy.MaxOversubRatio
}

func (g *BalloonMemoryGovernor) ackLocked(pages int) Ack {
	return Ack{
		Gen:       g.gen,
		Requested: pages,
		Accepted:  pages,
		Target:    g.target,
		Actual:    g.actual,
		Pending:   g.pending,
	}
}

func (g *BalloonMemoryGovernor) recordLocked(obs Observation) {
	g.history = append(g.history, obs)
	if len(g.history) > g.policy.HistoryLimit {
		g.history = g.history[len(g.history)-g.policy.HistoryLimit:]
	}
}

func splitSteps(granted int) []int {
	var steps []int
	for remaining := granted; remaining > 0; {
		step := 1
		for step*2 <= remaining {
			step *= 2
		}
		steps = append(steps, step)
		remaining -= step
	}
	return steps
}

func (g *BalloonMemoryGovernor) SetNow(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
	return nil
}

func (g *BalloonMemoryGovernor) SetLimit(total, reserved int) error {
	if total <= 0 || reserved < 0 || reserved >= total {
		return ErrInvalidLimit
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.total = total
	g.reserved = reserved
	g.target = total
	g.actual = total
	g.pending = 0
	g.reclaimed = 0
	g.gen = 0
	g.genRequested = 0
	g.genCredited = 0
	g.unacked = 0
	g.uncooperative = false
	g.lastAckedTarget = total
	g.lastAckAt = g.now
	g.history = nil
	return nil
}

func (g *BalloonMemoryGovernor) SetTarget(target int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if target < g.reserved || target > g.total {
		return ErrTargetOutOfRange
	}
	g.target = target
	return nil
}

func (g *BalloonMemoryGovernor) Inflate(pages int) (Ack, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if pages <= 0 {
		return Ack{}, ErrBadPageCount
	}
	if g.target-pages < g.reserved {
		return Ack{}, ErrReservedFloor
	}
	if g.oversubLocked() {
		return Ack{}, ErrOversubLimit
	}
	g.target -= pages
	g.gen++
	g.genCredited = 0
	g.genRequested = pages
	g.pending += pages
	return g.ackLocked(pages), nil
}

func (g *BalloonMemoryGovernor) Deflate(pages int) (Ack, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if pages <= 0 {
		return Ack{}, ErrBadPageCount
	}
	if g.target+pages > g.total {
		return Ack{}, ErrTargetOutOfRange
	}
	g.target += pages
	g.gen++
	g.genCredited = 0
	g.genRequested = 0
	return g.ackLocked(pages), nil
}

func (g *BalloonMemoryGovernor) Ack(gen int, freed int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen != g.gen {
		return ErrStaleGeneration
	}
	if freed < 0 {
		return ErrBadAck
	}
	totalClaimed := freed
	if totalClaimed > g.genRequested {
		totalClaimed = g.genRequested
	}
	if totalClaimed < g.genCredited {
		totalClaimed = g.genCredited
	}
	credited := totalClaimed - g.genCredited
	g.genCredited = totalClaimed
	g.pending -= credited
	g.actual -= credited
	g.reclaimed += credited
	g.lastAckAt = g.now
	g.lastAckedTarget = g.target
	g.recordLocked(Observation{
		Gen:      gen,
		Freed:    freed,
		Credited: credited,
		At:       g.now,
	})
	if g.pending == 0 {
		g.unacked = 0
	}
	return nil
}

func (g *BalloonMemoryGovernor) Usage() Usage {
	g.mu.Lock()
	defer g.mu.Unlock()
	return Usage{
		Total:          g.total,
		Reserved:       g.reserved,
		Target:         g.target,
		Actual:         g.actual,
		Pending:        g.pending,
		Reclaimed:      g.reclaimed,
		Gen:            g.gen,
		Unacked:        g.unacked,
		Uncooperative:  g.uncooperative,
		AvailableBytes: int64(g.actual) * int64(g.policy.PageSize),
		ReclaimedBytes: int64(g.reclaimed) * int64(g.policy.PageSize),
	}
}

func (g *BalloonMemoryGovernor) Reclaim(need int) (Plan, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if need <= 0 {
		return Plan{}, ErrInvalidNeed
	}
	if g.oversubLocked() {
		return Plan{}, ErrOversubLimit
	}
	reclaimable := g.actual - g.reserved
	if reclaimable < 0 {
		reclaimable = 0
	}
	granted := need
	if granted > reclaimable {
		granted = reclaimable
	}
	return Plan{
		Need:           need,
		Granted:        granted,
		Deficit:        need - granted,
		Steps:          splitSteps(granted),
		Oversubscribed: false,
	}, nil
}

func (g *BalloonMemoryGovernor) SetPolicy(p Policy) error {
	if !validatePolicy(p) {
		return ErrBadPolicy
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.policy = p
	if len(g.history) > p.HistoryLimit {
		g.history = g.history[len(g.history)-p.HistoryLimit:]
	}
	return nil
}

func (g *BalloonMemoryGovernor) Watchdog(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pending == 0 {
		g.unacked = 0
		return nil
	}
	if now.Sub(g.lastAckAt) <= g.policy.AckTimeout {
		return nil
	}
	g.unacked++
	if g.unacked >= g.policy.MaxUnacked {
		g.uncooperative = true
		g.target = g.lastAckedTarget
		return ErrGuestUnresponsive
	}
	return nil
}

func (g *BalloonMemoryGovernor) History() []Observation {
	g.mu.Lock()
	defer g.mu.Unlock()
	history := make([]Observation, len(g.history))
	copy(history, g.history)
	return history
}

func (g *BalloonMemoryGovernor) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := governorSnapshot{
		Policy:          g.policy,
		Now:             g.now,
		Total:           g.total,
		Reserved:        g.reserved,
		Target:          g.target,
		Actual:          g.actual,
		Pending:         g.pending,
		Reclaimed:       g.reclaimed,
		Gen:             g.gen,
		GenRequested:    g.genRequested,
		GenCredited:     g.genCredited,
		Unacked:         g.unacked,
		Uncooperative:   g.uncooperative,
		LastAckedTarget: g.lastAckedTarget,
		LastAckAt:       g.lastAckAt,
		History:         g.history,
	}
	data, err := json.Marshal(&snap)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func (g *BalloonMemoryGovernor) Restore(data []byte) error {
	var snap governorSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if !validatePolicy(snap.Policy) ||
		snap.Total <= 0 || snap.Reserved < 0 || snap.Reserved >= snap.Total ||
		snap.Target < snap.Reserved || snap.Target > snap.Total ||
		snap.Actual < 0 || snap.Pending < 0 || snap.Reclaimed < 0 ||
		snap.Gen < 0 || snap.GenRequested < 0 || snap.GenCredited < 0 || snap.Unacked < 0 ||
		snap.LastAckedTarget < snap.Reserved || snap.LastAckedTarget > snap.Total ||
		len(snap.History) > snap.Policy.HistoryLimit {
		return ErrBadSnapshot
	}
	history := make([]Observation, len(snap.History))
	copy(history, snap.History)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.policy = snap.Policy
	g.now = snap.Now
	g.total = snap.Total
	g.reserved = snap.Reserved
	g.target = snap.Target
	g.actual = snap.Actual
	g.pending = snap.Pending
	g.reclaimed = snap.Reclaimed
	g.gen = snap.Gen
	g.genRequested = snap.GenRequested
	g.genCredited = snap.GenCredited
	g.unacked = snap.Unacked
	g.uncooperative = snap.Uncooperative
	g.lastAckedTarget = snap.LastAckedTarget
	g.lastAckAt = snap.LastAckAt
	g.history = history
	return nil
}
