package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Action kinds returned by Step.
const (
	ActionSurge     = "surge"
	ActionScaleDown = "scale_down"
	ActionWait      = "wait"
)

// Rollout phases reported by Status.
const (
	PhaseProgressing = "progressing"
	PhasePaused      = "paused"
	PhaseFrozen      = "frozen"
	PhaseComplete    = "complete"
)

var (
	ErrInvalidSpec        = errors.New("invalid rolling spec")
	ErrInvalidObservation = errors.New("invalid replica observation")
	ErrRevisionUnknown    = errors.New("revision has never been observed")
	ErrCurrentRevision    = errors.New("revision is already the rollout target")
	ErrRevisionLimit      = errors.New("revision history limit reached")
	ErrNotReady           = errors.New("target revision is not ready")
	ErrBlankReason        = errors.New("pause reason is required")
	ErrNotPaused          = errors.New("rollout is not paused")
	ErrProgressTimeout    = errors.New("progress deadline exceeded")
	ErrBadSnapshot        = errors.New("invalid rollout snapshot")
)

// Spec describes one rollout: the target revision plus the budgets and caps.
type Spec struct {
	Revision               string
	Desired                int
	MaxSurge               int
	MaxUnavailable         int
	StableWindow           int
	RevisionLimit          int
	MaxReplicasPerRevision int
	StepsPerMinute         int
	ProgressDeadline       time.Duration
}

// Action is one replica change emitted by Step; scale down reports Delta -1.
type Action struct {
	Kind     string
	Revision string
	Delta    int
	Reason   string
}

// Status is the externally visible state of the rollout.
type Status struct {
	TargetRevision string
	StableRevision string
	Phase          string
	Desired        int
	TargetTotal    int
	TargetReady    int
	StableTotal    int
	StableReady    int
	Available      int
	ReadyStreak    int
	RevisionCount  int
	Reason         string
}

// Revision is one entry of the revision history.
type Revision struct {
	Name       string
	Total      int
	Ready      int
	Stable     bool
	ObservedAt time.Time
}

type revisionState struct {
	Name        string
	Total       int
	Ready       int
	Stable      bool
	ObservedAt  time.Time
	ReadyStreak int
	Seen        bool
}

type RollingReplicaBudget struct {
	mu sync.Mutex

	spec        Spec
	target      string
	now         time.Time
	initialized bool

	stableRevision string
	phase          string
	pauseReason    string
	reason         string

	progressStart time.Time
	lastProgress  time.Time
	stepAvailable bool
	actionTimes   []time.Time

	revisions     map[string]*revisionState
	historyOrder  []string
	observedOrder []string
	clockSet      bool
}

func NewRollingReplicaBudget(spec Spec) *RollingReplicaBudget {
	r := &RollingReplicaBudget{
		now:       time.Now(),
		phase:     PhaseProgressing,
		revisions: make(map[string]*revisionState),
	}
	if normalized, ok := normalizeSpec(spec); ok {
		r.spec = normalized
		r.target = normalized.Revision
		r.initialized = true
		r.stepAvailable = true
		r.progressStart = r.now
		r.lastProgress = r.now
	}
	return r
}

func (r *RollingReplicaBudget) SetClock(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.now = now
	if !r.clockSet {
		r.clockSet = true
		if r.initialized {
			r.progressStart = now
			r.lastProgress = now
		}
	}
}

func (r *RollingReplicaBudget) SetSpec(spec Spec) error {
	normalized, ok := normalizeSpec(spec)
	if !ok {
		return ErrInvalidSpec
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	targetChanged := !r.initialized || normalized.Revision != r.target
	if targetChanged {
		if _, exists := r.revisions[normalized.Revision]; !exists {
			if len(r.historyOrder) >= normalized.RevisionLimit {
				return ErrRevisionLimit
			}
			r.revisions[normalized.Revision] = &revisionState{Name: normalized.Revision}
			r.historyOrder = append(r.historyOrder, normalized.Revision)
		}
	}

	r.spec = normalized
	r.target = normalized.Revision
	r.initialized = true
	r.progressStart = r.now
	r.lastProgress = r.now
	r.stepAvailable = true
	if targetChanged {
		r.phase = PhaseProgressing
		r.pauseReason = ""
		r.reason = ""
	} else if r.phase == "" {
		r.phase = PhaseProgressing
	}
	return nil
}

func (r *RollingReplicaBudget) Observe(rev string, ready, total int) error {
	name := strings.TrimSpace(rev)
	if name == "" || ready < 0 || total < 0 || ready > total {
		return ErrInvalidObservation
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.initialized || total > r.spec.MaxReplicasPerRevision {
		return ErrInvalidObservation
	}

	state, exists := r.revisions[name]
	if !exists {
		if len(r.historyOrder) >= r.spec.RevisionLimit {
			return ErrRevisionLimit
		}
		state = &revisionState{Name: name}
		r.revisions[name] = state
		r.historyOrder = append(r.historyOrder, name)
	}
	if !state.Seen {
		state.Seen = true
		r.observedOrder = append(r.observedOrder, name)
	}

	changed := state.Total != total || state.Ready != ready
	state.Total = total
	state.Ready = ready
	state.ObservedAt = r.now

	threshold := r.spec.Desired - r.spec.MaxUnavailable
	if threshold < 1 {
		threshold = 1
	}
	if total > 0 && ready >= minInt(total, threshold) {
		state.ReadyStreak++
	} else {
		state.ReadyStreak = 0
	}

	if state.Name != r.target && r.stableRevision == "" && total > 0 && ready >= minInt(total, threshold) {
		state.Stable = true
		r.stableRevision = state.Name
	}

	if changed {
		r.lastProgress = r.now
	}
	r.stepAvailable = true
	return nil
}

func (r *RollingReplicaBudget) Step() (Action, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.initialized {
		return waitAction("rollout is not configured"), nil
	}
	switch r.phase {
	case PhasePaused:
		return waitAction(r.pauseReason), nil
	case PhaseFrozen:
		return waitAction(r.frozenReason()), nil
	case PhaseComplete:
		return waitAction("rollout is complete"), nil
	}
	if !r.stepAvailable {
		return waitAction("no new observation or spec change"), nil
	}
	if !r.rateAllowsLocked() {
		return waitAction("step rate limit reached"), nil
	}
	floor := r.spec.Desired - r.spec.MaxUnavailable
	if floor < 0 {
		floor = 0
	}
	if r.availableLocked() < floor {
		return waitAction("unavailable replica budget is exhausted"), nil
	}

	target, err := r.ensureTargetLocked()
	if err != nil {
		return Action{}, err
	}

	totalReplicas := r.totalReplicasLocked()
	replicaCeiling := r.spec.Desired + r.spec.MaxSurge
	if totalReplicas < replicaCeiling &&
		target.Total < r.spec.Desired &&
		target.Total < r.spec.MaxReplicasPerRevision {
		target.Total++
		r.consumeStepLocked()
		r.lastProgress = r.now
		return Action{Kind: ActionSurge, Revision: target.Name, Delta: 1}, nil
	}

	if target.Total < r.spec.Desired && totalReplicas < replicaCeiling {
		return waitAction("target revision cannot surge further"), nil
	}

	if target.Total <= 0 || target.Ready < target.Total {
		return waitAction("target revision is not fully ready"), nil
	}
	if target.ReadyStreak < r.spec.StableWindow {
		return waitAction("target revision stable window is not satisfied"), nil
	}
	if r.availableLocked() <= floor {
		return waitAction("unavailable replica budget is exhausted"), nil
	}

	candidate := r.scaleDownCandidateLocked()
	if candidate == nil {
		return waitAction("no old revision replicas to scale down"), nil
	}

	available := r.availableLocked()
	readyAfter := candidate.Ready
	if readyAfter > 0 {
		readyAfter--
	}
	availableAfter := available - (candidate.Ready - readyAfter)
	if availableAfter < floor {
		return waitAction("unavailable replica budget is exhausted"), nil
	}

	candidate.Total--
	candidate.Ready = readyAfter
	if candidate.Ready > candidate.Total {
		candidate.Ready = candidate.Total
	}
	r.consumeStepLocked()
	r.lastProgress = r.now
	return Action{Kind: ActionScaleDown, Revision: candidate.Name, Delta: -1}, nil
}

func (r *RollingReplicaBudget) Pause(reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrBlankReason
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.phase = PhasePaused
	r.pauseReason = reason
	r.reason = ""
	return nil
}

func (r *RollingReplicaBudget) Resume() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.phase != PhasePaused && r.phase != PhaseFrozen {
		return ErrNotPaused
	}
	wasFrozen := r.phase == PhaseFrozen
	r.phase = PhaseProgressing
	r.pauseReason = ""
	r.reason = ""
	r.progressStart = r.now
	r.lastProgress = r.now
	if wasFrozen {
		r.stepAvailable = true
	}
	return nil
}

func (r *RollingReplicaBudget) Promote(rev string) error {
	name := strings.TrimSpace(rev)

	r.mu.Lock()
	defer r.mu.Unlock()

	state, exists := r.revisions[name]
	if !exists || !state.Seen {
		return ErrRevisionUnknown
	}
	if name != r.target {
		return ErrNotReady
	}
	if state.Total <= 0 || state.Total < r.spec.Desired || state.Ready < state.Total || state.ReadyStreak < r.spec.StableWindow {
		return ErrNotReady
	}

	state.Stable = true
	r.stableRevision = name
	r.phase = PhaseComplete
	r.pauseReason = ""
	r.reason = ""
	r.lastProgress = r.now
	return nil
}

func (r *RollingReplicaBudget) Rollback(rev string) error {
	name := strings.TrimSpace(rev)

	r.mu.Lock()
	defer r.mu.Unlock()

	if name == r.target {
		return ErrCurrentRevision
	}
	state, exists := r.revisions[name]
	if !exists || !state.Seen {
		return ErrRevisionUnknown
	}
	if !state.Stable {
		return ErrNotReady
	}

	r.target = name
	r.spec.Revision = name
	r.stableRevision = name
	r.phase = PhaseProgressing
	r.pauseReason = ""
	r.reason = ""
	r.progressStart = r.now
	r.lastProgress = r.now
	r.stepAvailable = true
	return nil
}

func (r *RollingReplicaBudget) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()

	status := Status{
		TargetRevision: r.target,
		StableRevision: r.stableRevision,
		Phase:          r.phase,
		Desired:        r.spec.Desired,
		Available:      r.availableLocked(),
		RevisionCount:  len(r.historyOrder),
	}
	if target := r.revisions[r.target]; target != nil {
		status.TargetTotal = target.Total
		status.TargetReady = target.Ready
		status.ReadyStreak = target.ReadyStreak
	}
	if stable := r.revisions[r.stableRevision]; stable != nil {
		status.StableTotal = stable.Total
		status.StableReady = stable.Ready
	}
	switch r.phase {
	case PhasePaused:
		status.Reason = r.pauseReason
	case PhaseFrozen:
		status.Reason = r.frozenReason()
	}
	return status
}

func (r *RollingReplicaBudget) Deadline(now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.now = now
	if !r.initialized || r.phase == PhaseComplete {
		return nil
	}
	if r.phase == PhaseFrozen {
		return ErrProgressTimeout
	}
	if now.Sub(r.lastProgress) > r.spec.ProgressDeadline {
		r.phase = PhaseFrozen
		r.reason = r.frozenReason()
		return ErrProgressTimeout
	}
	return nil
}

func (r *RollingReplicaBudget) Revisions() []Revision {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := make([]Revision, 0, len(r.observedOrder))
	for _, name := range r.observedOrder {
		state := r.revisions[name]
		if state == nil || !state.Seen {
			continue
		}
		result = append(result, Revision{
			Name:       state.Name,
			Total:      state.Total,
			Ready:      state.Ready,
			Stable:     state.Stable,
			ObservedAt: state.ObservedAt,
		})
	}
	return result
}

type snapshotRevision struct {
	Name        string    `json:"name"`
	Total       int       `json:"total"`
	Ready       int       `json:"ready"`
	Stable      bool      `json:"stable"`
	ObservedAt  time.Time `json:"observed_at"`
	ReadyStreak int       `json:"ready_streak"`
	Seen        bool      `json:"seen"`
}

type snapshotState struct {
	Version        int                `json:"version"`
	Initialized    bool               `json:"initialized"`
	Spec           Spec               `json:"spec"`
	Target         string             `json:"target"`
	StableRevision string             `json:"stable_revision"`
	Phase          string             `json:"phase"`
	PauseReason    string             `json:"pause_reason"`
	Reason         string             `json:"reason"`
	Now            time.Time          `json:"now"`
	ProgressStart  time.Time          `json:"progress_start"`
	LastProgress   time.Time          `json:"last_progress"`
	StepAvailable  bool               `json:"step_available"`
	ActionTimes    []time.Time        `json:"action_times"`
	History        []snapshotRevision `json:"history"`
	ObservedOrder  []string           `json:"observed_order"`
}

const snapshotVersion = 1

func (r *RollingReplicaBudget) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state := snapshotState{
		Version:        snapshotVersion,
		Initialized:    r.initialized,
		Spec:           r.spec,
		Target:         r.target,
		StableRevision: r.stableRevision,
		Phase:          r.phase,
		PauseReason:    r.pauseReason,
		Reason:         r.reason,
		Now:            r.now,
		ProgressStart:  r.progressStart,
		LastProgress:   r.lastProgress,
		StepAvailable:  r.stepAvailable,
		ActionTimes:    append([]time.Time(nil), r.actionTimes...),
		ObservedOrder:  append([]string(nil), r.observedOrder...),
	}
	for _, name := range r.historyOrder {
		revision := r.revisions[name]
		if revision == nil {
			continue
		}
		state.History = append(state.History, snapshotRevision{
			Name:        revision.Name,
			Total:       revision.Total,
			Ready:       revision.Ready,
			Stable:      revision.Stable,
			ObservedAt:  revision.ObservedAt,
			ReadyStreak: revision.ReadyStreak,
			Seen:        revision.Seen,
		})
	}
	return json.Marshal(state)
}

func (r *RollingReplicaBudget) Restore(data []byte) error {
	var snapshot snapshotState
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	restored, ok := restoreSnapshot(snapshot)
	if !ok {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.spec = restored.spec
	r.target = restored.target
	r.now = restored.now
	r.initialized = restored.initialized
	r.stableRevision = restored.stableRevision
	r.phase = restored.phase
	r.pauseReason = restored.pauseReason
	r.reason = restored.reason
	r.progressStart = restored.progressStart
	r.lastProgress = restored.lastProgress
	r.stepAvailable = restored.stepAvailable
	r.actionTimes = restored.actionTimes
	r.revisions = restored.revisions
	r.historyOrder = restored.historyOrder
	r.observedOrder = restored.observedOrder
	r.clockSet = true
	return nil
}

func normalizeSpec(spec Spec) (Spec, bool) {
	spec.Revision = strings.TrimSpace(spec.Revision)
	if spec.Revision == "" ||
		spec.Desired <= 0 ||
		spec.MaxSurge < 0 ||
		spec.MaxUnavailable < 0 ||
		(spec.MaxSurge == 0 && spec.MaxUnavailable == 0) ||
		spec.StableWindow <= 0 ||
		spec.RevisionLimit <= 0 ||
		spec.MaxReplicasPerRevision <= 0 ||
		spec.StepsPerMinute <= 0 ||
		spec.ProgressDeadline <= 0 {
		return Spec{}, false
	}
	return spec, true
}

func (r *RollingReplicaBudget) ensureTargetLocked() (*revisionState, error) {
	if state := r.revisions[r.target]; state != nil {
		return state, nil
	}
	if len(r.historyOrder) >= r.spec.RevisionLimit {
		return nil, ErrRevisionLimit
	}
	state := &revisionState{Name: r.target}
	r.revisions[r.target] = state
	r.historyOrder = append(r.historyOrder, r.target)
	return state, nil
}

func (r *RollingReplicaBudget) totalReplicasLocked() int {
	total := 0
	for _, state := range r.revisions {
		total += state.Total
	}
	return total
}

func (r *RollingReplicaBudget) availableLocked() int {
	available := 0
	for _, state := range r.revisions {
		available += state.Ready
	}
	return available
}

func (r *RollingReplicaBudget) scaleDownCandidateLocked() *revisionState {
	if state := r.revisions[r.stableRevision]; state != nil && state.Name != r.target && state.Seen && state.Total > 0 {
		return state
	}
	for i := len(r.historyOrder) - 1; i >= 0; i-- {
		name := r.historyOrder[i]
		state := r.revisions[name]
		if state != nil && state.Name != r.target && state.Seen && state.Total > 0 {
			return state
		}
	}
	return nil
}

func (r *RollingReplicaBudget) rateAllowsLocked() bool {
	cutoff := r.now.Add(-time.Minute)
	kept := r.actionTimes[:0]
	for _, actionAt := range r.actionTimes {
		if actionAt.After(cutoff) {
			kept = append(kept, actionAt)
		}
	}
	r.actionTimes = kept
	return len(r.actionTimes) < r.spec.StepsPerMinute
}

func (r *RollingReplicaBudget) consumeStepLocked() {
	r.actionTimes = append(r.actionTimes, r.now)
	r.stepAvailable = false
}

func (r *RollingReplicaBudget) frozenReason() string {
	if r.reason != "" {
		return r.reason
	}
	return ErrProgressTimeout.Error()
}

func waitAction(reason string) Action {
	return Action{Kind: ActionWait, Reason: reason}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func restoreSnapshot(snapshot snapshotState) (*RollingReplicaBudget, bool) {
	if snapshot.Version != snapshotVersion {
		return nil, false
	}

	restored := &RollingReplicaBudget{
		spec:           snapshot.Spec,
		target:         strings.TrimSpace(snapshot.Target),
		now:            snapshot.Now,
		initialized:    snapshot.Initialized,
		stableRevision: snapshot.StableRevision,
		phase:          snapshot.Phase,
		pauseReason:    snapshot.PauseReason,
		reason:         snapshot.Reason,
		progressStart:  snapshot.ProgressStart,
		lastProgress:   snapshot.LastProgress,
		stepAvailable:  snapshot.StepAvailable,
		actionTimes:    append([]time.Time(nil), snapshot.ActionTimes...),
		revisions:      make(map[string]*revisionState),
		historyOrder:   make([]string, 0, len(snapshot.History)),
		observedOrder:  append([]string(nil), snapshot.ObservedOrder...),
	}

	if restored.initialized {
		normalized, ok := normalizeSpec(restored.spec)
		if !ok || restored.target == "" || normalized.Revision != restored.target {
			return nil, false
		}
		restored.spec = normalized
		switch restored.phase {
		case PhaseProgressing, PhasePaused, PhaseFrozen, PhaseComplete:
		default:
			return nil, false
		}
	} else {
		if restored.target != "" || restored.stableRevision != "" || len(snapshot.History) != 0 || len(snapshot.ObservedOrder) != 0 {
			return nil, false
		}
		if restored.phase != "" && restored.phase != PhaseProgressing {
			return nil, false
		}
	}

	seenNames := make(map[string]bool, len(snapshot.History))
	for _, entry := range snapshot.History {
		name := strings.TrimSpace(entry.Name)
		if name == "" || seenNames[name] || entry.Total < 0 || entry.Ready < 0 || entry.Ready > entry.Total || entry.ReadyStreak < 0 {
			return nil, false
		}
		if restored.initialized && entry.Total > restored.spec.MaxReplicasPerRevision {
			return nil, false
		}
		if entry.Stable && !entry.Seen {
			return nil, false
		}
		seenNames[name] = true
		restored.revisions[name] = &revisionState{
			Name:        name,
			Total:       entry.Total,
			Ready:       entry.Ready,
			Stable:      entry.Stable,
			ObservedAt:  entry.ObservedAt,
			ReadyStreak: entry.ReadyStreak,
			Seen:        entry.Seen,
		}
		restored.historyOrder = append(restored.historyOrder, name)
	}

	seenCount := 0
	for _, state := range restored.revisions {
		if state.Seen {
			seenCount++
		}
	}
	if len(restored.observedOrder) != seenCount {
		return nil, false
	}
	seenObserved := make(map[string]bool, len(restored.observedOrder))
	for _, name := range restored.observedOrder {
		state := restored.revisions[name]
		if state == nil || !state.Seen || seenObserved[name] {
			return nil, false
		}
		seenObserved[name] = true
	}
	if restored.stableRevision != "" {
		stable := restored.revisions[restored.stableRevision]
		if stable == nil || !stable.Seen || !stable.Stable {
			return nil, false
		}
	}
	return restored, true
}
