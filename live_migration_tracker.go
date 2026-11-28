package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

const (
	PhaseIdle     = "idle"
	PhaseRunning  = "running"
	PhaseSwitched = "switched"
	PhaseAborted  = "aborted"
)

var (
	ErrBadMemory      = errors.New("invalid memory geometry")
	ErrPageLimit      = errors.New("page count exceeds limit")
	ErrPageRange      = errors.New("page range out of bounds")
	ErrBandwidth      = errors.New("invalid migration bandwidth")
	ErrUnexpectedPage = errors.New("page was not dirty in this round")
	ErrRoundMismatch  = errors.New("round does not match current round")
	ErrRoundLimit     = errors.New("round limit reached")
	ErrSourceSealed   = errors.New("source writes are sealed")
	ErrNotConverged   = errors.New("migration has not converged")
	ErrAborted        = errors.New("migration aborted")
	ErrBadSnapshot    = errors.New("invalid migration snapshot")
)

type Config struct {
	MaxPages      int           `json:"max_pages"`
	MaxRounds     int           `json:"max_rounds"`
	RoundLatency  time.Duration `json:"round_latency"`
	DowntimeLimit time.Duration `json:"downtime_limit"`
}

type Round struct {
	Index    int   `json:"index"`
	Budget   int   `json:"budget"`
	Dirty    []int `json:"dirty"`
	Assigned int   `json:"assigned"`
}

type Progress struct {
	Round     int `json:"round"`
	Copied    int `json:"copied"`
	Remaining int `json:"remaining"`
	Total     int `json:"total"`
	Bandwidth int `json:"bandwidth"`
}

type State struct {
	Phase       string        `json:"phase"`
	Pages       int           `json:"pages"`
	DirtyPages  int           `json:"dirty_pages"`
	RoundIndex  int           `json:"round_index"`
	Converged   bool          `json:"converged"`
	Downtime    time.Duration `json:"downtime"`
	SwitchedAt  time.Time     `json:"switched_at"`
	AbortReason string        `json:"abort_reason"`
}

type LiveMigrationTracker struct {
	mu           sync.Mutex
	cfg          Config
	pages        int
	pageSize     int
	phase        string
	roundIndex   int
	bandwidth    int
	dirty        map[int]bool
	lastNewDirty int
	pendingNew   int
	current      Round
	switchedAt   time.Time
	abortReason  string
}

func NewLiveMigrationTracker(cfg Config) *LiveMigrationTracker {
	return &LiveMigrationTracker{
		cfg:   cfg,
		phase: PhaseIdle,
		dirty: map[int]bool{},
	}
}

func (m *LiveMigrationTracker) SetMemory(pages int, pageSize int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase != PhaseIdle {
		return ErrBadMemory
	}
	if pages <= 0 || pageSize <= 0 {
		return ErrBadMemory
	}
	if m.cfg.MaxPages > 0 && pages > m.cfg.MaxPages {
		return ErrPageLimit
	}
	m.pages = pages
	m.pageSize = pageSize
	m.dirty = map[int]bool{}
	m.pendingNew = 0
	m.lastNewDirty = 0
	return nil
}

func (m *LiveMigrationTracker) BitmapBytes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return (m.pages + 7) / 8
}

func (m *LiveMigrationTracker) Dirty(start, count int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase == PhaseSwitched {
		return ErrSourceSealed
	}
	if start < 0 || count <= 0 || start+count > m.pages {
		return ErrPageRange
	}
	for p := start; p < start+count; p++ {
		if !m.dirty[p] {
			m.dirty[p] = true
			m.pendingNew++
		}
	}
	return nil
}

func (m *LiveMigrationTracker) BeginRound(bandwidth int) (Round, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase == PhaseAborted {
		return Round{}, ErrAborted
	}
	if m.phase == PhaseSwitched {
		return Round{}, ErrSourceSealed
	}
	if m.pageSize <= 0 || bandwidth < m.pageSize {
		return Round{}, ErrBandwidth
	}
	if m.cfg.MaxRounds > 0 && m.roundIndex >= m.cfg.MaxRounds {
		return Round{}, ErrRoundLimit
	}
	m.roundIndex++
	m.bandwidth = bandwidth
	m.lastNewDirty = m.pendingNew
	m.pendingNew = 0
	pages := m.sortedDirtyLocked()
	budget := bandwidth / m.pageSize
	assigned := budget
	if len(pages) < assigned {
		assigned = len(pages)
	}
	m.current = Round{
		Index:    m.roundIndex,
		Budget:   budget,
		Dirty:    pages,
		Assigned: assigned,
	}
	if m.phase == PhaseIdle {
		m.phase = PhaseRunning
	}
	return m.current, nil
}

func (m *LiveMigrationTracker) CompleteRound(r Round, copied []int) (Progress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase == PhaseAborted {
		return Progress{}, ErrAborted
	}
	if m.phase == PhaseSwitched {
		return Progress{}, ErrSourceSealed
	}
	if m.roundIndex == 0 || r.Index != m.roundIndex {
		return Progress{}, ErrRoundMismatch
	}
	inRound := make(map[int]bool, len(m.current.Dirty))
	for _, p := range m.current.Dirty {
		inRound[p] = true
	}
	seen := make(map[int]bool, len(copied))
	for _, p := range copied {
		if !inRound[p] {
			return Progress{}, ErrUnexpectedPage
		}
		seen[p] = true
	}
	for p := range seen {
		delete(m.dirty, p)
	}
	return Progress{
		Round:     m.roundIndex,
		Copied:    len(seen),
		Remaining: len(m.dirty),
		Total:     m.pages,
		Bandwidth: m.bandwidth,
	}, nil
}

func (m *LiveMigrationTracker) Converged() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.convergedLocked()
}

func (m *LiveMigrationTracker) EstimateDowntime() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.estimateLocked()
}

func (m *LiveMigrationTracker) SwitchOver(at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase == PhaseAborted {
		return ErrAborted
	}
	if m.phase == PhaseSwitched {
		return nil
	}
	if !m.convergedLocked() {
		return ErrNotConverged
	}
	m.phase = PhaseSwitched
	m.switchedAt = at
	return nil
}

func (m *LiveMigrationTracker) Abort(reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phase == PhaseAborted {
		return nil
	}
	m.phase = PhaseAborted
	m.abortReason = reason
	return nil
}

func (m *LiveMigrationTracker) State() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return State{
		Phase:       m.phase,
		Pages:       m.pages,
		DirtyPages:  len(m.dirty),
		RoundIndex:  m.roundIndex,
		Converged:   m.convergedLocked(),
		Downtime:    m.estimateLocked(),
		SwitchedAt:  m.switchedAt,
		AbortReason: m.abortReason,
	}, nil
}

type migrationSnapshot struct {
	Pages        int       `json:"pages"`
	PageSize     int       `json:"page_size"`
	Phase        string    `json:"phase"`
	RoundIndex   int       `json:"round_index"`
	Bandwidth    int       `json:"bandwidth"`
	Dirty        []int     `json:"dirty"`
	LastNewDirty int       `json:"last_new_dirty"`
	PendingNew   int       `json:"pending_new"`
	Current      Round     `json:"current"`
	SwitchedAt   time.Time `json:"switched_at"`
	AbortReason  string    `json:"abort_reason"`
}

func (m *LiveMigrationTracker) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := migrationSnapshot{
		Pages:        m.pages,
		PageSize:     m.pageSize,
		Phase:        m.phase,
		RoundIndex:   m.roundIndex,
		Bandwidth:    m.bandwidth,
		Dirty:        m.sortedDirtyLocked(),
		LastNewDirty: m.lastNewDirty,
		PendingNew:   m.pendingNew,
		Current:      m.current,
		SwitchedAt:   m.switchedAt,
		AbortReason:  m.abortReason,
	}
	return json.Marshal(snap)
}

func (m *LiveMigrationTracker) Restore(data []byte) error {
	var snap migrationSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Pages < 0 || snap.PageSize < 0 || snap.RoundIndex < 0 ||
		snap.LastNewDirty < 0 || snap.PendingNew < 0 || snap.Bandwidth < 0 {
		return ErrBadSnapshot
	}
	if snap.Pages > 0 && snap.PageSize <= 0 {
		return ErrBadSnapshot
	}
	switch snap.Phase {
	case PhaseIdle, PhaseRunning, PhaseSwitched, PhaseAborted:
	default:
		return ErrBadSnapshot
	}
	dirty := make(map[int]bool, len(snap.Dirty))
	for _, p := range snap.Dirty {
		if p < 0 || p >= snap.Pages {
			return ErrBadSnapshot
		}
		dirty[p] = true
	}
	for _, p := range snap.Current.Dirty {
		if p < 0 || p >= snap.Pages {
			return ErrBadSnapshot
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.MaxPages > 0 && snap.Pages > m.cfg.MaxPages {
		return ErrBadSnapshot
	}
	m.pages = snap.Pages
	m.pageSize = snap.PageSize
	m.phase = snap.Phase
	m.roundIndex = snap.RoundIndex
	m.bandwidth = snap.Bandwidth
	m.dirty = dirty
	m.lastNewDirty = snap.LastNewDirty
	m.pendingNew = snap.PendingNew
	m.current = snap.Current
	m.switchedAt = snap.SwitchedAt
	m.abortReason = snap.AbortReason
	return nil
}

func (m *LiveMigrationTracker) sortedDirtyLocked() []int {
	pages := make([]int, 0, len(m.dirty))
	for p := range m.dirty {
		pages = append(pages, p)
	}
	sort.Ints(pages)
	return pages
}

func (m *LiveMigrationTracker) estimateLocked() time.Duration {
	remaining := len(m.dirty)
	if remaining == 0 {
		return 0
	}
	perRound := 1
	if m.pageSize > 0 && m.bandwidth >= m.pageSize {
		perRound = m.bandwidth / m.pageSize
	}
	rounds := (remaining + m.lastNewDirty + perRound - 1) / perRound
	return time.Duration(rounds) * m.cfg.RoundLatency
}

func (m *LiveMigrationTracker) convergedLocked() bool {
	return m.estimateLocked() <= m.cfg.DowntimeLimit
}
