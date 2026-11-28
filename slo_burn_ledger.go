package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

// ReasonBurnRate is recorded when both the long and the short window breach.
const ReasonBurnRate = "burn_rate"

var (
	ErrBlankSLO       = errors.New("slo name is required")
	ErrInvalidTarget  = errors.New("slo target must be inside (0,1)")
	ErrSLOExists      = errors.New("slo already defined")
	ErrSLONotFound    = errors.New("slo not found")
	ErrSLOLimit       = errors.New("slo limit reached")
	ErrInvalidWindows = errors.New("window definition is invalid")
	ErrWindowLimit    = errors.New("window limit reached")
	ErrInvalidCounts  = errors.New("observation counts are invalid")
	ErrBlankReason    = errors.New("freeze reason is required")
	ErrBadSnapshot    = errors.New("invalid ledger snapshot")
)

// Limits bounds the ledger tables.
type Limits struct {
	MaxSLOs         int `json:"max_slos"`
	MaxWindows      int `json:"max_windows"`
	MaxObservations int `json:"max_observations"`
	UnfreezeWindows int `json:"unfreeze_windows"`
}

// Window is one burn-rate evaluation window of an SLO.
type Window struct {
	Name      string  `json:"name"`
	Seconds   int64   `json:"seconds"`
	Threshold float64 `json:"threshold"`
	Long      bool    `json:"long"`
}

// Rate is the burn rate of one window at a point in time.
type Rate struct {
	Window   string  `json:"window"`
	Total    int64   `json:"total"`
	Failed   int64   `json:"failed"`
	BurnRate float64 `json:"burn_rate"`
	Exceeded bool    `json:"exceeded"`
}

// State is the freeze state of one SLO.
type State struct {
	Name        string `json:"name"`
	Frozen      bool   `json:"frozen"`
	Reason      string `json:"reason"`
	FreezeSeq   int64  `json:"freeze_seq"`
	GoodWindows int    `json:"good_windows"`
}

// Budget is the error budget of one SLO.
type Budget struct {
	Name      string  `json:"name"`
	Target    float64 `json:"target"`
	Total     int64   `json:"total"`
	Failed    int64   `json:"failed"`
	Allowed   float64 `json:"allowed"`
	Consumed  float64 `json:"consumed"`
	Remaining float64 `json:"remaining"`
}

// Observation is one good/total sample taken at a point in time.
type Observation struct {
	At    int64 `json:"at"`
	Good  int64 `json:"good"`
	Total int64 `json:"total"`
}

type sloRecord struct {
	target       float64
	windows      []Window
	observations []Observation
	frozen       bool
	reason       string
	freezeSeq    int64
	goodWindows  int
	lastEvalAt   int64
	lastEvalSet  bool
}

// SloBurnLedger tracks error budgets and freeze state for a set of SLOs.
type SloBurnLedger struct {
	mu     sync.RWMutex
	limits Limits
	order  []string
	slos   map[string]*sloRecord
}

const (
	snapshotKind    = "slo-burn-ledger"
	snapshotVersion = 1
)

type ledgerSnapshot struct {
	Kind    string        `json:"kind"`
	Version int           `json:"version"`
	SLOs    []sloSnapshot `json:"slos"`
}

type sloSnapshot struct {
	Name         string        `json:"name"`
	Target       float64       `json:"target"`
	Windows      []Window      `json:"windows"`
	Observations []Observation `json:"observations"`
	Frozen       bool          `json:"frozen"`
	Reason       string        `json:"reason"`
	FreezeSeq    int64         `json:"freeze_seq"`
	GoodWindows  int           `json:"good_windows"`
	LastEvalAt   int64         `json:"last_eval_at"`
	LastEvalSet  bool          `json:"last_eval_set"`
}

func NewSloBurnLedger(limits Limits) *SloBurnLedger {
	return &SloBurnLedger{
		limits: limits,
		slos:   make(map[string]*sloRecord),
	}
}

func (l *SloBurnLedger) DefineSLO(name string, target float64) error {
	if strings.TrimSpace(name) == "" {
		return ErrBlankSLO
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.slos[name]; ok {
		return ErrSLOExists
	}
	if !validTarget(target) {
		return ErrInvalidTarget
	}
	if len(l.order) >= l.limits.MaxSLOs {
		return ErrSLOLimit
	}

	l.slos[name] = &sloRecord{target: target}
	l.order = append(l.order, name)
	return nil
}

func (l *SloBurnLedger) SetWindows(name string, ws []Window) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	slo, ok := l.slos[name]
	if !ok {
		return ErrSLONotFound
	}
	if len(ws) == 0 {
		return ErrInvalidWindows
	}
	if len(ws) > l.limits.MaxWindows {
		return ErrWindowLimit
	}
	if !validWindows(ws) {
		return ErrInvalidWindows
	}

	slo.windows = append([]Window(nil), ws...)
	return nil
}

func (l *SloBurnLedger) Observe(name string, good, total int64, at int64) error {
	if good < 0 || total < 0 || at < 0 || good > total {
		return ErrInvalidCounts
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	slo, ok := l.slos[name]
	if !ok {
		return ErrSLONotFound
	}

	idx := sort.Search(len(slo.observations), func(i int) bool {
		return slo.observations[i].At >= at
	})
	if idx < len(slo.observations) && slo.observations[idx].At == at {
		return nil
	}

	obs := Observation{At: at, Good: good, Total: total}
	slo.observations = append(slo.observations, Observation{})
	copy(slo.observations[idx+1:], slo.observations[idx:])
	slo.observations[idx] = obs

	if l.limits.MaxObservations <= 0 {
		slo.observations = nil
	} else if len(slo.observations) > l.limits.MaxObservations {
		drop := len(slo.observations) - l.limits.MaxObservations
		slo.observations = append([]Observation(nil), slo.observations[drop:]...)
	}
	return nil
}

func (l *SloBurnLedger) Burn(name string, at int64) ([]Rate, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	slo, ok := l.slos[name]
	if !ok {
		return nil, ErrSLONotFound
	}
	return burnRates(slo, at), nil
}

func (l *SloBurnLedger) State(name string, at int64) (State, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	slo, ok := l.slos[name]
	if !ok {
		return State{}, ErrSLONotFound
	}

	rates := burnRates(slo, at)
	longExceeded, shortExceeded, anyExceeded := false, false, false
	for i, rate := range rates {
		if !rate.Exceeded {
			continue
		}
		anyExceeded = true
		if slo.windows[i].Long {
			longExceeded = true
		} else {
			shortExceeded = true
		}
	}

	advanced := !slo.lastEvalSet || at > slo.lastEvalAt
	if !slo.frozen {
		if longExceeded && shortExceeded {
			slo.frozen = true
			slo.reason = ReasonBurnRate
			slo.freezeSeq++
			slo.goodWindows = 0
		} else {
			slo.goodWindows = 0
		}
	} else if anyExceeded {
		slo.goodWindows = 0
	} else if advanced && len(rates) > 0 {
		slo.goodWindows++
		if l.limits.UnfreezeWindows > 0 && slo.goodWindows >= l.limits.UnfreezeWindows {
			slo.frozen = false
			slo.reason = ""
			slo.goodWindows = 0
		}
	}

	if advanced {
		slo.lastEvalAt = at
		slo.lastEvalSet = true
	}

	return stateOf(name, slo), nil
}

func (l *SloBurnLedger) Freeze(name string, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrBlankReason
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	slo, ok := l.slos[name]
	if !ok {
		return ErrSLONotFound
	}

	slo.frozen = true
	slo.reason = reason
	slo.freezeSeq++
	slo.goodWindows = 0
	return nil
}

func (l *SloBurnLedger) Unfreeze(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	slo, ok := l.slos[name]
	if !ok {
		return ErrSLONotFound
	}

	slo.frozen = false
	slo.reason = ""
	slo.goodWindows = 0
	return nil
}

func (l *SloBurnLedger) Budget(name string, at int64) (Budget, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	slo, ok := l.slos[name]
	if !ok {
		return Budget{}, ErrSLONotFound
	}

	var total, failed int64
	for _, obs := range slo.observations {
		if obs.At > at {
			break
		}
		total = satAdd(total, obs.Total)
		failed = satAdd(failed, obs.Total-obs.Good)
	}

	allowed := float64(total) * (1 - slo.target)
	consumed := 0.0
	if allowed != 0 {
		consumed = float64(failed) / allowed
	}

	return Budget{
		Name:      name,
		Target:    slo.target,
		Total:     total,
		Failed:    failed,
		Allowed:   allowed,
		Consumed:  consumed,
		Remaining: allowed - float64(failed),
	}, nil
}

func (l *SloBurnLedger) Observations(name string) ([]Observation, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	slo, ok := l.slos[name]
	if !ok {
		return nil, ErrSLONotFound
	}
	return append([]Observation(nil), slo.observations...), nil
}

func (l *SloBurnLedger) SLONames() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string(nil), l.order...)
}

func (l *SloBurnLedger) Snapshot() ([]byte, error) {
	l.mu.RLock()
	doc := ledgerSnapshot{
		Kind:    snapshotKind,
		Version: snapshotVersion,
		SLOs:    make([]sloSnapshot, 0, len(l.order)),
	}
	for _, name := range l.order {
		slo := l.slos[name]
		doc.SLOs = append(doc.SLOs, sloSnapshot{
			Name:         name,
			Target:       slo.target,
			Windows:      append([]Window(nil), slo.windows...),
			Observations: append([]Observation(nil), slo.observations...),
			Frozen:       slo.frozen,
			Reason:       slo.reason,
			FreezeSeq:    slo.freezeSeq,
			GoodWindows:  slo.goodWindows,
			LastEvalAt:   slo.lastEvalAt,
			LastEvalSet:  slo.lastEvalSet,
		})
	}
	l.mu.RUnlock()

	return json.Marshal(doc)
}

func (l *SloBurnLedger) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var doc ledgerSnapshot
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if doc.Kind != snapshotKind || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if len(doc.SLOs) > l.limits.MaxSLOs {
		return ErrBadSnapshot
	}

	order := make([]string, 0, len(doc.SLOs))
	slos := make(map[string]*sloRecord, len(doc.SLOs))
	for _, saved := range doc.SLOs {
		if strings.TrimSpace(saved.Name) == "" || !validTarget(saved.Target) {
			return ErrBadSnapshot
		}
		if _, exists := slos[saved.Name]; exists {
			return ErrBadSnapshot
		}
		if len(saved.Windows) > l.limits.MaxWindows || !validWindowsOrEmpty(saved.Windows) {
			return ErrBadSnapshot
		}
		if len(saved.Observations) > l.limits.MaxObservations || !validObservations(saved.Observations) {
			return ErrBadSnapshot
		}
		if saved.FreezeSeq < 0 || saved.GoodWindows < 0 {
			return ErrBadSnapshot
		}
		if saved.Frozen && strings.TrimSpace(saved.Reason) == "" {
			return ErrBadSnapshot
		}
		if !saved.Frozen && saved.Reason != "" {
			return ErrBadSnapshot
		}

		slos[saved.Name] = &sloRecord{
			target:       saved.Target,
			windows:      append([]Window(nil), saved.Windows...),
			observations: append([]Observation(nil), saved.Observations...),
			frozen:       saved.Frozen,
			reason:       saved.Reason,
			freezeSeq:    saved.FreezeSeq,
			goodWindows:  saved.GoodWindows,
			lastEvalAt:   saved.LastEvalAt,
			lastEvalSet:  saved.LastEvalSet,
		}
		order = append(order, saved.Name)
	}

	l.mu.Lock()
	l.order = order
	l.slos = slos
	l.mu.Unlock()
	return nil
}

func validTarget(target float64) bool {
	return !math.IsNaN(target) && target > 0 && target < 1
}

func validWindows(ws []Window) bool {
	if len(ws) == 0 {
		return false
	}
	names := make(map[string]struct{}, len(ws))
	for _, w := range ws {
		if strings.TrimSpace(w.Name) == "" || w.Seconds <= 0 ||
			math.IsNaN(w.Threshold) || math.IsInf(w.Threshold, 0) || w.Threshold <= 0 {
			return false
		}
		if _, exists := names[w.Name]; exists {
			return false
		}
		names[w.Name] = struct{}{}
	}
	return true
}

func validWindowsOrEmpty(ws []Window) bool {
	return len(ws) == 0 || validWindows(ws)
}

func validObservations(obs []Observation) bool {
	var previous int64
	for i, o := range obs {
		if o.At < 0 || o.Good < 0 || o.Total < 0 || o.Good > o.Total {
			return false
		}
		if i > 0 && o.At <= previous {
			return false
		}
		previous = o.At
	}
	return true
}

func burnRates(slo *sloRecord, at int64) []Rate {
	rates := make([]Rate, len(slo.windows))
	for i, window := range slo.windows {
		var total, failed int64
		for _, obs := range slo.observations {
			if obs.At >= at {
				break
			}
			if !inWindow(obs.At, at, window.Seconds) {
				continue
			}
			total = satAdd(total, obs.Total)
			failed = satAdd(failed, obs.Total-obs.Good)
		}

		burnRate := 0.0
		if total > 0 {
			burnRate = (float64(failed) / float64(total)) / (1 - slo.target)
		}
		rates[i] = Rate{
			Window:   window.Name,
			Total:    total,
			Failed:   failed,
			BurnRate: burnRate,
			Exceeded: burnRate > window.Threshold,
		}
	}
	return rates
}

func inWindow(observationAt, at, seconds int64) bool {
	if at <= 0 || observationAt >= at {
		return false
	}
	return at-observationAt <= seconds
}

func stateOf(name string, slo *sloRecord) State {
	return State{
		Name:        name,
		Frozen:      slo.frozen,
		Reason:      slo.reason,
		FreezeSeq:   slo.freezeSeq,
		GoodWindows: slo.goodWindows,
	}
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}
