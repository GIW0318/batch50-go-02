package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidTask     = errors.New("invalid crawl task")
	ErrInvalidPriority = errors.New("invalid priority")
	ErrDuplicateTask   = errors.New("crawl task already queued")
	ErrQueueFull       = errors.New("crawl queue is full")
	ErrUnknownTask     = errors.New("crawl task not found")
	ErrBadSnapshot     = errors.New("invalid frontier snapshot")
)

const (
	statusQueued byte = iota
	statusInFlight
	statusDelayed
)

// recoveryCadence is the number of consecutive successful callbacks a
// degraded task must observe before Tick restores one effective priority
// level. Recovery never climbs past the task's original priority.
const recoveryCadence = 2

const snapshotVersion = 1

// FrontierLimits carries the hard caps of the crawl frontier.
type FrontierLimits struct {
	MaxQueue        int
	HostConcurrency int
	StarvationTicks int
	MaxAttempts     int
}

// CrawlTask is one unit of crawl work. Priority grows with urgency and is
// limited to the 1..9 range.
type CrawlTask struct {
	ID       string
	Host     string
	URL      string
	Priority int
}

// TaskView exposes the scheduling state of one crawl task.
type TaskView struct {
	Task              CrawlTask
	EffectivePriority int
	Attempts          int
	Delayed           bool
	InFlight          bool
}

// FrontierStats is a point in time counter snapshot.
type FrontierStats struct {
	Queued    int
	InFlight  int
	Delayed   int
	Completed int
	Failures  int
}

type taskEntry struct {
	task      CrawlTask
	original  int
	effective int
	attempts  int
	seq       uint64
	waited    int
	// recoverAnchor records the scheduler-wide success streak observed the
	// last time this entry was degraded or recovered one level.
	recoverAnchor int
	status        byte
}

type CrawlFrontierScheduler struct {
	mu sync.Mutex

	limits        FrontierLimits
	clock         int
	seqGen        uint64
	successStreak int
	completed     int
	failures      int

	entries      map[string]*taskEntry
	hostInFlight map[string]int
}

func NewCrawlFrontierScheduler(limits FrontierLimits) *CrawlFrontierScheduler {
	return &CrawlFrontierScheduler{
		limits:       limits,
		entries:      make(map[string]*taskEntry),
		hostInFlight: make(map[string]int),
	}
}

func (s *CrawlFrontierScheduler) Push(task CrawlTask) error {
	if strings.TrimSpace(task.ID) == "" || strings.TrimSpace(task.Host) == "" || strings.TrimSpace(task.URL) == "" {
		return ErrInvalidTask
	}
	if task.Priority < 1 || task.Priority > 9 {
		return ErrInvalidPriority
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.entries[task.ID]; exists {
		return ErrDuplicateTask
	}
	if s.limits.MaxQueue > 0 && len(s.entries) >= s.limits.MaxQueue {
		return ErrQueueFull
	}

	s.seqGen++
	s.entries[task.ID] = &taskEntry{
		task:      task,
		original:  task.Priority,
		effective: task.Priority,
		seq:       s.seqGen,
		status:    statusQueued,
	}
	return nil
}

func (s *CrawlFrontierScheduler) Next() (CrawlTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var best *taskEntry
	for _, entry := range s.entries {
		if entry.status != statusQueued {
			continue
		}
		if s.hostInFlight[entry.task.Host] >= s.limits.HostConcurrency {
			continue
		}
		if best == nil || entry.effective > best.effective ||
			(entry.effective == best.effective && entry.seq < best.seq) {
			best = entry
		}
	}
	if best == nil {
		return CrawlTask{}, false
	}

	best.status = statusInFlight
	best.waited = 0
	s.hostInFlight[best.task.Host]++
	return best.task, true
}

func (s *CrawlFrontierScheduler) Done(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[id]
	if !ok || entry.status != statusInFlight {
		return ErrUnknownTask
	}

	s.releaseHost(entry.task.Host)
	delete(s.entries, id)
	s.completed++
	s.successStreak++
	return nil
}

func (s *CrawlFrontierScheduler) Fail(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[id]
	if !ok || entry.status != statusInFlight {
		return ErrUnknownTask
	}

	s.releaseHost(entry.task.Host)
	entry.attempts++
	s.successStreak = 0

	if entry.attempts >= s.limits.MaxAttempts {
		delete(s.entries, id)
		s.failures++
		return nil
	}

	if entry.effective > 1 {
		entry.effective--
	}
	entry.status = statusDelayed
	entry.waited = 0
	entry.recoverAnchor = 0
	return nil
}

func (s *CrawlFrontierScheduler) releaseHost(host string) {
	if s.hostInFlight[host] <= 1 {
		delete(s.hostInFlight, host)
	} else {
		s.hostInFlight[host]--
	}
}

func (s *CrawlFrontierScheduler) HostGate(host string) (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hostInFlight[host], s.limits.HostConcurrency
}

func (s *CrawlFrontierScheduler) SetPriority(id string, priority int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[id]
	if !ok || entry.status != statusQueued {
		return ErrUnknownTask
	}
	if priority < 1 || priority > 9 {
		return ErrInvalidPriority
	}

	entry.original = priority
	entry.effective = priority
	entry.waited = 0
	return nil
}

func (s *CrawlFrontierScheduler) Stats() FrontierStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := FrontierStats{Completed: s.completed, Failures: s.failures}
	for _, entry := range s.entries {
		switch entry.status {
		case statusQueued:
			stats.Queued++
		case statusInFlight:
			stats.InFlight++
		case statusDelayed:
			stats.Delayed++
		}
	}
	return stats
}

// Tick advances the scheduler clock by one step. Delayed tasks regain
// eligibility, the longest-overdue queued task earns one starvation level,
// and degraded tasks with enough consecutive successful callbacks recover
// one level (never above their original priority). It returns the new clock.
func (s *CrawlFrontierScheduler) Tick() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.clock++

	var starvationCandidate *taskEntry
	for _, entry := range s.entries {
		switch entry.status {
		case statusDelayed:
			entry.status = statusQueued
			entry.waited = 0
		case statusQueued:
			entry.waited++
			if s.limits.StarvationTicks > 0 && entry.waited >= s.limits.StarvationTicks {
				if starvationCandidate == nil || entry.seq < starvationCandidate.seq {
					starvationCandidate = entry
				}
			}
			if entry.effective < entry.original &&
				s.successStreak-entry.recoverAnchor >= recoveryCadence {
				entry.effective++
				entry.recoverAnchor = s.successStreak
			}
		}
	}

	if starvationCandidate != nil && starvationCandidate.effective < 9 {
		starvationCandidate.effective++
		starvationCandidate.waited = 0
	}
	return s.clock
}

func (s *CrawlFrontierScheduler) Task(id string) (TaskView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[id]
	if !ok {
		return TaskView{}, false
	}
	return TaskView{
		Task:              entry.task,
		EffectivePriority: entry.effective,
		Attempts:          entry.attempts,
		Delayed:           entry.status == statusDelayed,
		InFlight:          entry.status == statusInFlight,
	}, true
}

func (s *CrawlFrontierScheduler) Delayed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var delayed []*taskEntry
	for _, entry := range s.entries {
		if entry.status == statusDelayed {
			delayed = append(delayed, entry)
		}
	}
	sort.Slice(delayed, func(i, j int) bool { return delayed[i].seq < delayed[j].seq })

	ids := make([]string, len(delayed))
	for i, entry := range delayed {
		ids[i] = entry.task.ID
	}
	return ids
}

func (s *CrawlFrontierScheduler) QueueLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	queued := 0
	for _, entry := range s.entries {
		if entry.status == statusQueued {
			queued++
		}
	}
	return queued
}

type snapshotEntry struct {
	Task          CrawlTask
	Original      int
	Effective     int
	Attempts      int
	Seq           uint64
	Waited        int
	RecoverAnchor int
	Status        byte
}

type snapshotFormat struct {
	Version       int
	Limits        FrontierLimits
	Clock         int
	SeqGen        uint64
	SuccessStreak int
	Completed     int
	Failures      int
	HostInFlight  map[string]int
	Entries       []snapshotEntry
}

func (s *CrawlFrontierScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := make([]snapshotEntry, 0, len(s.entries))
	for _, entry := range s.entries {
		entries = append(entries, snapshotEntry{
			Task:          entry.task,
			Original:      entry.original,
			Effective:     entry.effective,
			Attempts:      entry.attempts,
			Seq:           entry.seq,
			Waited:        entry.waited,
			RecoverAnchor: entry.recoverAnchor,
			Status:        entry.status,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Seq < entries[j].Seq })

	hostInFlight := make(map[string]int, len(s.hostInFlight))
	for host, count := range s.hostInFlight {
		hostInFlight[host] = count
	}

	payload := snapshotFormat{
		Version:       snapshotVersion,
		Limits:        s.limits,
		Clock:         s.clock,
		SeqGen:        s.seqGen,
		SuccessStreak: s.successStreak,
		Completed:     s.completed,
		Failures:      s.failures,
		HostInFlight:  hostInFlight,
		Entries:       entries,
	}
	return json.Marshal(payload)
}

func (s *CrawlFrontierScheduler) Restore(data []byte) error {
	var payload snapshotFormat
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	entries := make(map[string]*taskEntry, len(payload.Entries))
	hostInFlight := make(map[string]int, len(payload.HostInFlight))
	for _, snap := range payload.Entries {
		if strings.TrimSpace(snap.Task.ID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := entries[snap.Task.ID]; dup {
			return ErrBadSnapshot
		}
		entries[snap.Task.ID] = &taskEntry{
			task:          snap.Task,
			original:      snap.Original,
			effective:     snap.Effective,
			attempts:      snap.Attempts,
			seq:           snap.Seq,
			waited:        snap.Waited,
			recoverAnchor: snap.RecoverAnchor,
			status:        snap.Status,
		}
	}
	for host, count := range payload.HostInFlight {
		if count < 0 {
			return ErrBadSnapshot
		}
		hostInFlight[host] = count
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = payload.Limits
	s.clock = payload.Clock
	s.seqGen = payload.SeqGen
	s.successStreak = payload.SuccessStreak
	s.completed = payload.Completed
	s.failures = payload.Failures
	s.entries = entries
	s.hostInFlight = hostInFlight
	return nil
}
