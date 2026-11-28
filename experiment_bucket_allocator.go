package task

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Bucket groups reported by the allocator.
const (
	GroupControl   = "control"
	GroupTreatment = "treatment"
	GroupHoldout   = "holdout"
	GroupExcluded  = "excluded"
	GroupNone      = ""
)

var (
	ErrInvalidLayer       = errors.New("invalid layer definition")
	ErrLayerExists        = errors.New("layer already defined")
	ErrLayerLimit         = errors.New("layer limit reached")
	ErrLayerNotFound      = errors.New("layer not found")
	ErrInvalidExperiment  = errors.New("invalid experiment definition")
	ErrExperimentExists   = errors.New("experiment already defined")
	ErrExperimentLimit    = errors.New("experiment limit reached")
	ErrExperimentNotFound = errors.New("experiment not found")
	ErrInvalidRamp        = errors.New("invalid ramp percentage")
	ErrInvalidHoldout     = errors.New("invalid holdout percentage")
	ErrHoldoutTooLarge    = errors.New("holdout exceeds the configured share limit")
	ErrInvalidUnit        = errors.New("invalid unit id")
	ErrExclusionLimit     = errors.New("exclusion list exceeds the limit")
	ErrBadSnapshot        = errors.New("invalid allocator snapshot")
)

// Experiment is one season operation experiment.
type Experiment struct {
	Name     string `json:"name"`
	Layer    string `json:"layer"`
	Ramp     int    `json:"ramp"`
	Holdout  int    `json:"holdout"`
	Finished bool   `json:"finished"`
}

// Bucket is the stable assignment of one unit inside a layer.
type Bucket struct {
	Experiment string `json:"experiment"`
	Unit       string `json:"unit"`
	Group      string `json:"group"`
	Number     int    `json:"number"`
}

// Stats counts assignments of one experiment.
type Stats struct {
	Total     int `json:"total"`
	Control   int `json:"control"`
	Treatment int `json:"treatment"`
	Holdout   int `json:"holdout"`
	Excluded  int `json:"excluded"`
}

// AllocatorConfig carries the hard limits of one allocator instance.
type AllocatorConfig struct {
	MaxExperiments int
	MaxLayers      int
	MaxExclusions  int
	MaxHoldoutPct  int
}

type experimentState struct {
	def      Experiment
	excluded map[string]struct{}
}

type layerState struct {
	name        string
	salt        string
	experiments []string // experiment names in definition order
	assignments map[string]Bucket
}

// ExperimentBucketAllocator owns layers, experiments and sticky buckets.
type ExperimentBucketAllocator struct {
	cfg         AllocatorConfig
	mu          sync.Mutex
	layers      map[string]*layerState
	experiments map[string]*experimentState
}

func NewExperimentBucketAllocator(cfg AllocatorConfig) *ExperimentBucketAllocator {
	return &ExperimentBucketAllocator{
		cfg:         cfg,
		layers:      make(map[string]*layerState),
		experiments: make(map[string]*experimentState),
	}
}

func (a *ExperimentBucketAllocator) DefineLayer(name string, salt string) error {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(salt) == "" {
		return ErrInvalidLayer
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.layers[name]; ok {
		return ErrLayerExists
	}
	if a.cfg.MaxLayers > 0 && len(a.layers) >= a.cfg.MaxLayers {
		return ErrLayerLimit
	}
	a.layers[name] = &layerState{
		name:        name,
		salt:        salt,
		assignments: make(map[string]Bucket),
	}
	return nil
}

func (a *ExperimentBucketAllocator) DefineExperiment(e Experiment) error {
	if strings.TrimSpace(e.Name) == "" {
		return ErrInvalidExperiment
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ls, ok := a.layers[e.Layer]
	if !ok {
		return ErrLayerNotFound
	}
	if _, ok := a.experiments[e.Name]; ok {
		return ErrExperimentExists
	}
	if e.Ramp < 0 || e.Ramp > 100 {
		return ErrInvalidRamp
	}
	if a.cfg.MaxExperiments > 0 && len(a.experiments) >= a.cfg.MaxExperiments {
		return ErrExperimentLimit
	}
	if e.Holdout < 0 {
		return ErrInvalidHoldout
	}
	if err := a.checkHoldoutLimit(e.Holdout); err != nil {
		return err
	}
	a.experiments[e.Name] = &experimentState{
		def:      e,
		excluded: make(map[string]struct{}),
	}
	ls.experiments = append(ls.experiments, e.Name)
	return nil
}

func bucketNumber(salt, unit string) int {
	sum := sha1.Sum([]byte(salt + "\x00" + unit))
	return int(binary.BigEndian.Uint64(sum[:8]) % 100)
}

func groupBit(salt, unit string) int {
	sum := sha1.Sum([]byte(salt + "\x00group\x00" + unit))
	return int(binary.BigEndian.Uint64(sum[:8]) % 2)
}

func (a *ExperimentBucketAllocator) Assign(unit, layer string) (Bucket, error) {
	if strings.TrimSpace(unit) == "" {
		return Bucket{}, ErrInvalidUnit
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ls, ok := a.layers[layer]
	if !ok {
		return Bucket{}, ErrLayerNotFound
	}
	if b, ok := ls.assignments[unit]; ok {
		return b, nil
	}
	number := bucketNumber(ls.salt, unit)
	for _, name := range ls.experiments {
		exp := a.experiments[name]
		if _, excluded := exp.excluded[unit]; excluded {
			b := Bucket{Experiment: name, Unit: unit, Group: GroupExcluded, Number: number}
			ls.assignments[unit] = b
			return b, nil
		}
	}
	for _, name := range ls.experiments {
		exp := a.experiments[name]
		if exp.def.Finished || exp.def.Ramp <= 0 {
			continue
		}
		if number >= exp.def.Ramp {
			continue
		}
		group := GroupControl
		switch {
		case number < exp.def.Holdout:
			group = GroupHoldout
		case groupBit(ls.salt, unit) == 1:
			group = GroupTreatment
		}
		b := Bucket{Experiment: name, Unit: unit, Group: group, Number: number}
		ls.assignments[unit] = b
		return b, nil
	}
	return Bucket{Unit: unit, Group: GroupNone}, nil
}

func (a *ExperimentBucketAllocator) SetRamp(experiment string, pct int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.experiments[experiment]
	if !ok {
		return ErrExperimentNotFound
	}
	if pct < 0 || pct > 100 {
		return ErrInvalidRamp
	}
	exp.def.Ramp = pct
	return nil
}

func (a *ExperimentBucketAllocator) Exclude(experiment, unit string) error {
	if strings.TrimSpace(unit) == "" {
		return ErrInvalidUnit
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.experiments[experiment]
	if !ok {
		return ErrExperimentNotFound
	}
	if _, ok := exp.excluded[unit]; ok {
		return nil
	}
	if a.cfg.MaxExclusions > 0 && len(exp.excluded) >= a.cfg.MaxExclusions {
		return ErrExclusionLimit
	}
	exp.excluded[unit] = struct{}{}
	return nil
}

func (a *ExperimentBucketAllocator) checkHoldoutLimit(pct int) error {
	limit := a.cfg.MaxHoldoutPct
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	if pct > limit {
		return ErrHoldoutTooLarge
	}
	return nil
}

func (a *ExperimentBucketAllocator) Holdout(experiment string, pct int) error {
	if pct < 0 {
		return ErrInvalidHoldout
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.experiments[experiment]
	if !ok {
		return ErrExperimentNotFound
	}
	if err := a.checkHoldoutLimit(pct); err != nil {
		return err
	}
	exp.def.Holdout = pct
	return nil
}

func (a *ExperimentBucketAllocator) Report(experiment string) (Stats, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.experiments[experiment]
	if !ok {
		return Stats{}, ErrExperimentNotFound
	}
	stats := Stats{Excluded: len(exp.excluded)}
	ls := a.layers[exp.def.Layer]
	for _, b := range ls.assignments {
		if b.Experiment != experiment {
			continue
		}
		switch b.Group {
		case GroupControl:
			stats.Control++
			stats.Total++
		case GroupTreatment:
			stats.Treatment++
			stats.Total++
		case GroupHoldout:
			stats.Holdout++
			stats.Total++
		}
	}
	return stats, nil
}

func (a *ExperimentBucketAllocator) Finish(experiment string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.experiments[experiment]
	if !ok {
		return ErrExperimentNotFound
	}
	exp.def.Finished = true
	return nil
}

type snapshotLayer struct {
	Name string `json:"name"`
	Salt string `json:"salt"`
}

type snapshotState struct {
	Layers      []snapshotLayer              `json:"layers"`
	Experiments []Experiment                 `json:"experiments"`
	Assignments map[string]map[string]Bucket `json:"assignments"`
	Exclusions  map[string][]string          `json:"exclusions"`
}

func (a *ExperimentBucketAllocator) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := snapshotState{
		Assignments: make(map[string]map[string]Bucket),
		Exclusions:  make(map[string][]string),
	}
	for _, ls := range a.layers {
		state.Layers = append(state.Layers, snapshotLayer{Name: ls.name, Salt: ls.salt})
		for _, name := range ls.experiments {
			state.Experiments = append(state.Experiments, a.experiments[name].def)
		}
		if len(ls.assignments) > 0 {
			buckets := make(map[string]Bucket, len(ls.assignments))
			for unit, b := range ls.assignments {
				buckets[unit] = b
			}
			state.Assignments[ls.name] = buckets
		}
	}
	for name, exp := range a.experiments {
		if len(exp.excluded) == 0 {
			continue
		}
		units := make([]string, 0, len(exp.excluded))
		for unit := range exp.excluded {
			units = append(units, unit)
		}
		state.Exclusions[name] = units
	}
	return json.Marshal(state)
}

func validGroup(group string) bool {
	switch group {
	case GroupControl, GroupTreatment, GroupHoldout, GroupExcluded, GroupNone:
		return true
	}
	return false
}

func (a *ExperimentBucketAllocator) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	layers := make(map[string]*layerState, len(state.Layers))
	experiments := make(map[string]*experimentState, len(state.Experiments))
	if a.cfg.MaxLayers > 0 && len(state.Layers) > a.cfg.MaxLayers {
		return ErrBadSnapshot
	}
	if a.cfg.MaxExperiments > 0 && len(state.Experiments) > a.cfg.MaxExperiments {
		return ErrBadSnapshot
	}
	for _, sl := range state.Layers {
		if strings.TrimSpace(sl.Name) == "" || strings.TrimSpace(sl.Salt) == "" {
			return ErrBadSnapshot
		}
		if _, ok := layers[sl.Name]; ok {
			return ErrBadSnapshot
		}
		layers[sl.Name] = &layerState{
			name:        sl.Name,
			salt:        sl.Salt,
			assignments: make(map[string]Bucket),
		}
	}
	for _, e := range state.Experiments {
		if strings.TrimSpace(e.Name) == "" {
			return ErrBadSnapshot
		}
		ls, ok := layers[e.Layer]
		if !ok {
			return ErrBadSnapshot
		}
		if _, ok := experiments[e.Name]; ok {
			return ErrBadSnapshot
		}
		if e.Ramp < 0 || e.Ramp > 100 || e.Holdout < 0 {
			return ErrBadSnapshot
		}
		if err := a.checkHoldoutLimit(e.Holdout); err != nil {
			return ErrBadSnapshot
		}
		experiments[e.Name] = &experimentState{
			def:      e,
			excluded: make(map[string]struct{}),
		}
		ls.experiments = append(ls.experiments, e.Name)
	}
	for layerName, buckets := range state.Assignments {
		ls, ok := layers[layerName]
		if !ok {
			return ErrBadSnapshot
		}
		for unit, b := range buckets {
			if strings.TrimSpace(unit) == "" || b.Unit != unit || !validGroup(b.Group) {
				return ErrBadSnapshot
			}
			if b.Group == GroupNone {
				if b.Experiment != "" {
					return ErrBadSnapshot
				}
			} else {
				exp, ok := experiments[b.Experiment]
				if !ok || exp.def.Layer != layerName {
					return ErrBadSnapshot
				}
			}
			if b.Number < 0 || b.Number >= 100 {
				return ErrBadSnapshot
			}
			ls.assignments[unit] = b
		}
	}
	for name, units := range state.Exclusions {
		exp, ok := experiments[name]
		if !ok {
			return ErrBadSnapshot
		}
		if a.cfg.MaxExclusions > 0 && len(units) > a.cfg.MaxExclusions {
			return ErrBadSnapshot
		}
		for _, unit := range units {
			if strings.TrimSpace(unit) == "" {
				return ErrBadSnapshot
			}
			if _, dup := exp.excluded[unit]; dup {
				return ErrBadSnapshot
			}
			exp.excluded[unit] = struct{}{}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.layers = layers
	a.experiments = experiments
	return nil
}
