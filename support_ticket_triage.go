package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ID identifies one support ticket.
type ID string

// Level is the triage priority of a ticket.
type Level int

const (
	LevelLow Level = iota + 1
	LevelNormal
	LevelHigh
	LevelCritical
)

// Ticket status values.
const (
	StatusOpen     = "open"
	StatusAssigned = "assigned"
	StatusMerged   = "merged"
	StatusResolved = "resolved"
	StatusOverflow = "overflow"
)

// QueueOverflow is the queue that receives tickets beyond capacity.
const QueueOverflow = "overflow"

var (
	ErrInvalidTicket   = errors.New("invalid ticket")
	ErrTicketNotFound  = errors.New("ticket not found")
	ErrSelfMerge       = errors.New("cannot merge a ticket with itself")
	ErrNotMergeable    = errors.New("ticket cannot be merged")
	ErrTicketMerged    = errors.New("ticket was merged into another one")
	ErrAlreadyResolved = errors.New("ticket is already resolved")
	ErrAlreadyAssigned = errors.New("ticket is already assigned")
	ErrInvalidQueue    = errors.New("invalid queue name")
	ErrQueueFull       = errors.New("queue is full")
	ErrInvalidReason   = errors.New("reason is required")
	ErrInvalidNote     = errors.New("resolution note is required")
	ErrNotResolved     = errors.New("ticket is not resolved")
	ErrReopenLimit     = errors.New("reopen limit reached")
	ErrMaxLevel        = errors.New("ticket is already at the highest level")
	ErrInvalidLevel    = errors.New("invalid support level")
	ErrInvalidSLA      = errors.New("invalid sla duration")
	ErrBadSnapshot     = errors.New("invalid triage snapshot")
)

// Ticket is one player support case.
type Ticket struct {
	ID          ID     `json:"id"`
	PlayerID    string `json:"player_id"`
	MatchID     string `json:"match_id"`
	Category    string `json:"category"`
	Fingerprint string `json:"fingerprint"`
	SeasonPass  bool   `json:"season_pass"`
	Level       Level  `json:"level"`
	Impact      int    `json:"impact"`
	Queue       string `json:"queue"`
	Status      string `json:"status"`
	CreatedAt   int64  `json:"created_at"`
	Deadline    int64  `json:"deadline"`
	Reopens     int    `json:"reopens"`
	MergedInto  ID     `json:"merged_into,omitempty"`
}

// Stats counts tickets in one queue.
type Stats struct {
	Total    int `json:"total"`
	Open     int `json:"open"`
	Assigned int `json:"assigned"`
	Merged   int `json:"merged"`
	Resolved int `json:"resolved"`
	Overflow int `json:"overflow"`
	Reopened int `json:"reopened"`
}

// TriageConfig carries the hard limits of one triage desk.
type TriageConfig struct {
	QueueCapacity int
	MergeWindow   int64
	MaxReopens    int
	SeasonFloor   Level
	CategoryLevel map[string]Level
}

type dedupeKey struct {
	playerID    string
	matchID     string
	fingerprint string
}

type dedupeRecord struct {
	ticketID ID
	since    int64
}

// SupportTicketTriage owns the ticket ledger and queue accounting.
type SupportTicketTriage struct {
	mu             sync.RWMutex
	cfg            TriageConfig
	tickets        map[ID]*Ticket
	order          []ID
	dedupe         map[dedupeKey]dedupeRecord
	sla            map[Level]time.Duration
	overflowOrigin map[ID]string
	notes          map[ID]string
	nextID         uint64
}

func NewSupportTicketTriage(cfg TriageConfig) *SupportTicketTriage {
	cfg = cloneConfig(cfg)
	return &SupportTicketTriage{
		cfg:            cfg,
		tickets:        make(map[ID]*Ticket),
		dedupe:         make(map[dedupeKey]dedupeRecord),
		sla:            make(map[Level]time.Duration),
		overflowOrigin: make(map[ID]string),
		notes:          make(map[ID]string),
	}
}

func (s *SupportTicketTriage) Submit(t Ticket) (ID, error) {
	if isBlank(t.PlayerID) || isBlank(t.MatchID) || isBlank(t.Category) || isBlank(t.Fingerprint) {
		return "", ErrInvalidTicket
	}

	key := dedupeKey{
		playerID:    t.PlayerID,
		matchID:     t.MatchID,
		fingerprint: t.Fingerprint,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cfg.MergeWindow > 0 {
		if rec, ok := s.dedupe[key]; ok && withinWindow(t.CreatedAt, rec.since, s.cfg.MergeWindow) {
			if root := s.rootLocked(rec.ticketID); root != "" {
				return root, nil
			}
		}
	}

	id := s.allocateIDLocked()
	ticket := t
	ticket.ID = id
	ticket.Level = s.levelForLocked(ticket)
	ticket.Queue = strings.TrimSpace(ticket.Queue)
	ticket.Status = StatusOpen
	ticket.Reopens = 0
	ticket.MergedInto = ""
	ticket.Deadline = ticket.CreatedAt + int64(s.sla[ticket.Level]/time.Second)

	if ticket.Queue == QueueOverflow {
		ticket.Status = StatusOverflow
	} else if ticket.Queue != "" && s.queueFullLocked(ticket.Queue) {
		s.moveToOverflowLocked(&ticket, ticket.Queue)
	}

	s.tickets[id] = &ticket
	s.order = append(s.order, id)
	if s.cfg.MergeWindow > 0 {
		s.dedupe[key] = dedupeRecord{ticketID: id, since: t.CreatedAt}
	}
	return id, nil
}

func (s *SupportTicketTriage) Merge(primary, duplicate ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if primary == duplicate {
		return ErrSelfMerge
	}
	p, ok := s.tickets[primary]
	if !ok {
		return ErrTicketNotFound
	}
	d, ok := s.tickets[duplicate]
	if !ok {
		return ErrTicketNotFound
	}
	if p.Status == StatusMerged || d.Status == StatusMerged {
		return ErrTicketMerged
	}

	oldQueue := d.Queue
	oldOrigin := s.overflowOrigin[duplicate]
	wasActive := d.Status == StatusOpen || d.Status == StatusAssigned

	p.Impact += d.Impact
	d.Status = StatusMerged
	d.MergedInto = primary
	delete(s.overflowOrigin, duplicate)
	delete(s.notes, duplicate)

	for key, rec := range s.dedupe {
		if s.rootLocked(rec.ticketID) == primary {
			rec.ticketID = primary
			s.dedupe[key] = rec
		}
	}

	if wasActive && oldQueue != "" && oldQueue != QueueOverflow {
		s.rebalanceQueueLocked(oldQueue)
	} else if oldOrigin != "" {
		s.rebalanceQueueLocked(oldOrigin)
	}
	return nil
}

func (s *SupportTicketTriage) Assign(id ID, queue string) error {
	queue = strings.TrimSpace(queue)
	if queue == "" {
		return ErrInvalidQueue
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tickets[id]
	if !ok {
		return ErrTicketNotFound
	}
	switch t.Status {
	case StatusMerged:
		return ErrTicketMerged
	case StatusResolved:
		return ErrAlreadyResolved
	case StatusAssigned:
		return ErrAlreadyAssigned
	case StatusOpen, StatusOverflow:
	default:
		return ErrInvalidTicket
	}

	sameOpenSlot := t.Status == StatusOpen && t.Queue == queue
	if !sameOpenSlot && s.queueFullLocked(queue) {
		return ErrQueueFull
	}

	oldQueue := t.Queue
	oldStatus := t.Status
	oldOrigin := s.overflowOrigin[id]

	t.Queue = queue
	t.Status = StatusAssigned
	delete(s.overflowOrigin, id)

	if oldStatus == StatusOpen && oldQueue != "" && oldQueue != queue && oldQueue != QueueOverflow {
		s.rebalanceQueueLocked(oldQueue)
	} else if oldOrigin != "" && oldOrigin != queue {
		s.rebalanceQueueLocked(oldOrigin)
	}
	return nil
}

func (s *SupportTicketTriage) Escalate(id ID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tickets[id]
	if !ok {
		return ErrTicketNotFound
	}
	if t.Status == StatusMerged {
		return ErrTicketMerged
	}
	if t.Status == StatusResolved {
		return ErrAlreadyResolved
	}
	if isBlank(reason) {
		return ErrInvalidReason
	}
	if !validLevel(t.Level) {
		return ErrInvalidLevel
	}
	if t.Level >= LevelCritical {
		return ErrMaxLevel
	}

	t.Level++
	t.Deadline += int64(s.sla[t.Level] / time.Second)
	return nil
}

func (s *SupportTicketTriage) Resolve(id ID, note string) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tickets[id]
	if !ok {
		return Ticket{}, ErrTicketNotFound
	}
	if t.Status == StatusMerged {
		return Ticket{}, ErrTicketMerged
	}
	if t.Status == StatusResolved {
		return *t, nil
	}
	if isBlank(note) {
		return Ticket{}, ErrInvalidNote
	}
	if t.Status != StatusOpen && t.Status != StatusAssigned && t.Status != StatusOverflow {
		return Ticket{}, ErrInvalidTicket
	}

	oldQueue := t.Queue
	wasActive := t.Status == StatusOpen || t.Status == StatusAssigned
	t.Status = StatusResolved
	s.notes[id] = note

	if wasActive && oldQueue != "" && oldQueue != QueueOverflow {
		s.rebalanceQueueLocked(oldQueue)
	}
	return *t, nil
}

func (s *SupportTicketTriage) Reopen(id ID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tickets[id]
	if !ok {
		return ErrTicketNotFound
	}
	if t.Status == StatusMerged {
		return ErrTicketMerged
	}
	if t.Status != StatusResolved {
		return ErrNotResolved
	}
	if isBlank(reason) {
		return ErrInvalidReason
	}
	if t.Reopens >= s.cfg.MaxReopens {
		return ErrReopenLimit
	}

	queue := t.Queue
	if queue == QueueOverflow {
		if origin := s.overflowOrigin[id]; origin != "" {
			queue = origin
		}
	}

	t.Reopens++
	t.MergedInto = ""
	switch {
	case queue == "":
		t.Queue = ""
		t.Status = StatusOpen
		delete(s.overflowOrigin, id)
	case queue == QueueOverflow:
		t.Queue = QueueOverflow
		t.Status = StatusOverflow
	case s.queueFullLocked(queue):
		s.moveToOverflowLocked(t, queue)
	default:
		t.Queue = queue
		t.Status = StatusOpen
		delete(s.overflowOrigin, id)
	}
	return nil
}

func (s *SupportTicketTriage) QueueStats(queue string) Stats {
	queue = strings.TrimSpace(queue)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statsLocked(queue)
}

func (s *SupportTicketTriage) SetSLA(level Level, d time.Duration) error {
	if !validLevel(level) {
		return ErrInvalidLevel
	}
	if d <= 0 {
		return ErrInvalidSLA
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sla[level] = d
	return nil
}

func (s *SupportTicketTriage) Lookup(id ID) (Ticket, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tickets[id]
	if !ok {
		return Ticket{}, false
	}
	return *t, true
}

type snapshotDedupe struct {
	PlayerID    string `json:"player_id"`
	MatchID     string `json:"match_id"`
	Fingerprint string `json:"fingerprint"`
	TicketID    ID     `json:"ticket_id"`
	Since       int64  `json:"since"`
}

type snapshotSLA struct {
	Level    Level         `json:"level"`
	Duration time.Duration `json:"duration"`
}

type triageSnapshot struct {
	Version         int               `json:"version"`
	NextID          uint64            `json:"next_id"`
	Tickets         []Ticket          `json:"tickets"`
	Dedupe          []snapshotDedupe  `json:"dedupe"`
	SLA             []snapshotSLA     `json:"sla"`
	OverflowOrigins map[string]string `json:"overflow_origins"`
	Notes           map[string]string `json:"notes"`
	QueueStats      map[string]Stats  `json:"queue_stats"`
}

func (s *SupportTicketTriage) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := triageSnapshot{
		Version:         1,
		NextID:          s.nextID,
		Tickets:         make([]Ticket, 0, len(s.order)),
		Dedupe:          make([]snapshotDedupe, 0, len(s.dedupe)),
		SLA:             make([]snapshotSLA, 0, len(s.sla)),
		OverflowOrigins: make(map[string]string, len(s.overflowOrigin)),
		Notes:           make(map[string]string, len(s.notes)),
		QueueStats:      s.allQueueStatsLocked(),
	}
	for _, id := range s.order {
		if ticket := s.tickets[id]; ticket != nil {
			snapshot.Tickets = append(snapshot.Tickets, *ticket)
		}
	}
	for key, rec := range s.dedupe {
		snapshot.Dedupe = append(snapshot.Dedupe, snapshotDedupe{
			PlayerID:    key.playerID,
			MatchID:     key.matchID,
			Fingerprint: key.fingerprint,
			TicketID:    rec.ticketID,
			Since:       rec.since,
		})
	}
	sort.Slice(snapshot.Dedupe, func(i, j int) bool {
		a, b := snapshot.Dedupe[i], snapshot.Dedupe[j]
		if a.PlayerID != b.PlayerID {
			return a.PlayerID < b.PlayerID
		}
		if a.MatchID != b.MatchID {
			return a.MatchID < b.MatchID
		}
		return a.Fingerprint < b.Fingerprint
	})
	for level, duration := range s.sla {
		snapshot.SLA = append(snapshot.SLA, snapshotSLA{Level: level, Duration: duration})
	}
	sort.Slice(snapshot.SLA, func(i, j int) bool {
		return snapshot.SLA[i].Level < snapshot.SLA[j].Level
	})
	for id, origin := range s.overflowOrigin {
		snapshot.OverflowOrigins[string(id)] = origin
	}
	for id, note := range s.notes {
		snapshot.Notes[string(id)] = note
	}

	return json.Marshal(snapshot)
}

func (s *SupportTicketTriage) Restore(data []byte) error {
	var snapshot triageSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil ||
		snapshot.Version != 1 ||
		snapshot.Tickets == nil ||
		snapshot.Dedupe == nil ||
		snapshot.SLA == nil ||
		snapshot.OverflowOrigins == nil ||
		snapshot.Notes == nil ||
		snapshot.QueueStats == nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	candidate := &SupportTicketTriage{
		cfg:            cloneConfig(s.cfg),
		tickets:        make(map[ID]*Ticket, len(snapshot.Tickets)),
		order:          make([]ID, 0, len(snapshot.Tickets)),
		dedupe:         make(map[dedupeKey]dedupeRecord, len(snapshot.Dedupe)),
		sla:            make(map[Level]time.Duration, len(snapshot.SLA)),
		overflowOrigin: make(map[ID]string, len(snapshot.OverflowOrigins)),
		notes:          make(map[ID]string, len(snapshot.Notes)),
		nextID:         snapshot.NextID,
	}

	for _, ticket := range snapshot.Tickets {
		if !validSnapshotTicket(ticket) {
			return ErrBadSnapshot
		}
		if _, exists := candidate.tickets[ticket.ID]; exists {
			return ErrBadSnapshot
		}
		copy := ticket
		candidate.tickets[ticket.ID] = &copy
		candidate.order = append(candidate.order, ticket.ID)
	}
	if !validMergedTickets(candidate.tickets) {
		return ErrBadSnapshot
	}
	if !validSnapshotStats(candidate, snapshot.QueueStats) {
		return ErrBadSnapshot
	}

	for _, record := range snapshot.Dedupe {
		if isBlank(record.PlayerID) || isBlank(record.MatchID) || isBlank(record.Fingerprint) {
			return ErrBadSnapshot
		}
		if candidate.rootLocked(record.TicketID) == "" {
			return ErrBadSnapshot
		}
		key := dedupeKey{
			playerID:    record.PlayerID,
			matchID:     record.MatchID,
			fingerprint: record.Fingerprint,
		}
		if _, exists := candidate.dedupe[key]; exists {
			return ErrBadSnapshot
		}
		candidate.dedupe[key] = dedupeRecord{ticketID: record.TicketID, since: record.Since}
	}

	for _, record := range snapshot.SLA {
		if !validLevel(record.Level) || record.Duration <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := candidate.sla[record.Level]; exists {
			return ErrBadSnapshot
		}
		candidate.sla[record.Level] = record.Duration
	}

	for rawID, origin := range snapshot.OverflowOrigins {
		id := ID(rawID)
		ticket, ok := candidate.tickets[id]
		if !ok || isBlank(origin) || origin == QueueOverflow || ticket.Queue != QueueOverflow {
			return ErrBadSnapshot
		}
		candidate.overflowOrigin[id] = origin
	}

	for rawID, note := range snapshot.Notes {
		id := ID(rawID)
		if _, ok := candidate.tickets[id]; !ok || isBlank(note) {
			return ErrBadSnapshot
		}
		candidate.notes[id] = note
	}

	candidate.rebalanceAllLocked()

	s.tickets = candidate.tickets
	s.order = candidate.order
	s.dedupe = candidate.dedupe
	s.sla = candidate.sla
	s.overflowOrigin = candidate.overflowOrigin
	s.notes = candidate.notes
	s.nextID = candidate.nextID
	return nil
}

func (s *SupportTicketTriage) allocateIDLocked() ID {
	for {
		s.nextID++
		id := ID(fmt.Sprintf("t-%d", s.nextID))
		if _, exists := s.tickets[id]; !exists {
			return id
		}
	}
}

func (s *SupportTicketTriage) levelForLocked(t Ticket) Level {
	level := LevelNormal
	if mapped, ok := s.cfg.CategoryLevel[strings.TrimSpace(t.Category)]; ok && validLevel(mapped) {
		level = mapped
	}
	if t.SeasonPass && validLevel(s.cfg.SeasonFloor) && s.cfg.SeasonFloor > level {
		level = s.cfg.SeasonFloor
	}
	return level
}

func (s *SupportTicketTriage) queueFullLocked(queue string) bool {
	if queue == "" || queue == QueueOverflow {
		return false
	}
	capacity := s.cfg.QueueCapacity
	if capacity < 0 {
		capacity = 0
	}
	return s.activeCountLocked(queue) >= capacity
}

func (s *SupportTicketTriage) activeCountLocked(queue string) int {
	if queue == "" || queue == QueueOverflow {
		return 0
	}
	count := 0
	for _, id := range s.order {
		ticket := s.tickets[id]
		if ticket != nil && ticket.Queue == queue && (ticket.Status == StatusOpen || ticket.Status == StatusAssigned) {
			count++
		}
	}
	return count
}

func (s *SupportTicketTriage) moveToOverflowLocked(ticket *Ticket, origin string) {
	ticket.Queue = QueueOverflow
	ticket.Status = StatusOverflow
	if origin == "" || origin == QueueOverflow {
		delete(s.overflowOrigin, ticket.ID)
		return
	}
	s.overflowOrigin[ticket.ID] = origin
}

func (s *SupportTicketTriage) rebalanceQueueLocked(queue string) {
	if queue == "" || queue == QueueOverflow {
		return
	}
	capacity := s.cfg.QueueCapacity
	if capacity < 0 {
		capacity = 0
	}

	assigned := 0
	open := make([]*Ticket, 0)
	for _, id := range s.order {
		ticket := s.tickets[id]
		if ticket == nil || ticket.Queue != queue {
			continue
		}
		switch ticket.Status {
		case StatusAssigned:
			assigned++
		case StatusOpen:
			open = append(open, ticket)
		}
	}

	limit := capacity - assigned
	if limit < 0 {
		limit = 0
	}
	if len(open) > limit {
		for i := len(open) - 1; i >= limit; i-- {
			s.moveToOverflowLocked(open[i], queue)
		}
		if len(open) > limit {
			open = open[:limit]
		}
	}

	active := assigned + len(open)
	for active < capacity {
		var promoted *Ticket
		for _, id := range s.order {
			ticket := s.tickets[id]
			if ticket != nil && ticket.Status == StatusOverflow && s.overflowOrigin[id] == queue {
				promoted = ticket
				break
			}
		}
		if promoted == nil {
			return
		}
		promoted.Queue = queue
		promoted.Status = StatusOpen
		delete(s.overflowOrigin, promoted.ID)
		active++
	}
}

func (s *SupportTicketTriage) rebalanceAllLocked() {
	queues := make(map[string]struct{})
	for _, id := range s.order {
		ticket := s.tickets[id]
		if ticket == nil {
			continue
		}
		if ticket.Queue != "" && ticket.Queue != QueueOverflow {
			queues[ticket.Queue] = struct{}{}
		}
		if origin := s.overflowOrigin[id]; origin != "" {
			queues[origin] = struct{}{}
		}
	}
	names := make([]string, 0, len(queues))
	for queue := range queues {
		names = append(names, queue)
	}
	sort.Strings(names)
	for _, queue := range names {
		s.rebalanceQueueLocked(queue)
	}
}

func (s *SupportTicketTriage) rootLocked(id ID) ID {
	seen := make(map[ID]struct{})
	for id != "" {
		if _, exists := seen[id]; exists {
			return ""
		}
		seen[id] = struct{}{}
		ticket, ok := s.tickets[id]
		if !ok {
			return ""
		}
		if ticket.Status != StatusMerged || ticket.MergedInto == "" {
			return id
		}
		id = ticket.MergedInto
	}
	return ""
}

func (s *SupportTicketTriage) statsLocked(queue string) Stats {
	var stats Stats
	for _, id := range s.order {
		ticket := s.tickets[id]
		if ticket == nil || ticket.Queue != queue {
			continue
		}
		stats.Total++
		switch ticket.Status {
		case StatusOpen:
			stats.Open++
		case StatusAssigned:
			stats.Assigned++
		case StatusMerged:
			stats.Merged++
		case StatusResolved:
			stats.Resolved++
		case StatusOverflow:
			stats.Overflow++
		}
		if ticket.Reopens > 0 {
			stats.Reopened++
		}
	}
	return stats
}

func (s *SupportTicketTriage) allQueueStatsLocked() map[string]Stats {
	result := make(map[string]Stats)
	for _, id := range s.order {
		ticket := s.tickets[id]
		if ticket == nil {
			continue
		}
		if _, exists := result[ticket.Queue]; !exists {
			result[ticket.Queue] = s.statsLocked(ticket.Queue)
		}
	}
	return result
}

func validSnapshotStats(triage *SupportTicketTriage, stats map[string]Stats) bool {
	expected := triage.allQueueStatsLocked()
	if len(expected) != len(stats) {
		return false
	}
	for queue, want := range expected {
		if got, ok := stats[queue]; !ok || got != want {
			return false
		}
	}
	return true
}

func validMergedTickets(tickets map[ID]*Ticket) bool {
	for id, ticket := range tickets {
		if ticket.Status != StatusMerged {
			if ticket.MergedInto != "" {
				return false
			}
			continue
		}
		if ticket.MergedInto == "" || ticket.MergedInto == id {
			return false
		}
		seen := map[ID]struct{}{id: {}}
		next := ticket.MergedInto
		for {
			if _, exists := seen[next]; exists {
				return false
			}
			seen[next] = struct{}{}
			target, ok := tickets[next]
			if !ok {
				return false
			}
			if target.Status != StatusMerged {
				break
			}
			if target.MergedInto == "" {
				return false
			}
			next = target.MergedInto
		}
	}
	return true
}

func validSnapshotTicket(ticket Ticket) bool {
	if ticket.ID == "" ||
		isBlank(ticket.PlayerID) ||
		isBlank(ticket.MatchID) ||
		isBlank(ticket.Category) ||
		isBlank(ticket.Fingerprint) ||
		!validLevel(ticket.Level) ||
		ticket.Reopens < 0 {
		return false
	}
	switch ticket.Status {
	case StatusOpen, StatusAssigned, StatusMerged, StatusResolved, StatusOverflow:
	default:
		return false
	}
	if ticket.Status == StatusOverflow && ticket.Queue != QueueOverflow {
		return false
	}
	return true
}

func validLevel(level Level) bool {
	return level >= LevelLow && level <= LevelCritical
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func withinWindow(a, b, window int64) bool {
	if window < 0 {
		return false
	}
	delta := a - b
	if delta < 0 {
		delta = -delta
	}
	return delta <= window
}

func cloneConfig(cfg TriageConfig) TriageConfig {
	if cfg.CategoryLevel == nil {
		return cfg
	}
	levels := make(map[string]Level, len(cfg.CategoryLevel))
	for category, level := range cfg.CategoryLevel {
		levels[category] = level
	}
	cfg.CategoryLevel = levels
	return cfg
}
