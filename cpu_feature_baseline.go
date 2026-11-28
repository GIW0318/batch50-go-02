package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
	// ErrUnknownFeature reports a feature that is not declared locally.
	ErrUnknownFeature = errors.New("unknown feature")
	// ErrUnknownHost reports a host identifier that is not tracked.
	ErrUnknownHost = errors.New("unknown host")
	// ErrBaselineWiden reports a narrowing request that would add features.
	ErrBaselineWiden = errors.New("baseline may only narrow")
	// ErrCyclicDependency reports a dependency graph with a cycle.
	ErrCyclicDependency = errors.New("cyclic feature dependency")
	// ErrBadSnapshot reports snapshot bytes that cannot be decoded.
	ErrBadSnapshot = errors.New("bad snapshot data")
)

const snapshotVersion = 1

// FeatureNode declares one CPU feature and its direct dependencies.
type FeatureNode struct {
	Name      string
	DependsOn []string
}

// FeatureDiff reports the delta between two baseline sets.
type FeatureDiff struct {
	Added   []string
	Removed []string
}

// CpuFeatureBaseline computes the common feature baseline of a host set.
type CpuFeatureBaseline struct {
	mu sync.RWMutex

	declared   map[string]struct{}
	deps       map[string][]string
	dependents map[string][]string
	graphErr   error

	hosts       map[string]map[string]struct{}
	disabled    map[string]struct{}
	baseline    []string
	baselineSet map[string]struct{}
	hasBaseline bool
}

type baselineSnapshot struct {
	Version     int                 `json:"version"`
	Hosts       map[string][]string `json:"hosts"`
	Disabled    []string            `json:"disabled"`
	Baseline    []string            `json:"baseline"`
	HasBaseline bool                `json:"has_baseline"`
}

// NewCpuFeatureBaseline builds a baseline calculator from the declared graph.
func NewCpuFeatureBaseline(nodes []FeatureNode) *CpuFeatureBaseline {
	b := &CpuFeatureBaseline{
		declared:    make(map[string]struct{}),
		deps:        make(map[string][]string),
		dependents:  make(map[string][]string),
		hosts:       make(map[string]map[string]struct{}),
		disabled:    make(map[string]struct{}),
		baseline:    []string{},
		baselineSet: make(map[string]struct{}),
	}

	merged := make(map[string]map[string]struct{})
	for _, node := range nodes {
		if merged[node.Name] == nil {
			merged[node.Name] = make(map[string]struct{})
		}
		for _, dependency := range node.DependsOn {
			merged[node.Name][dependency] = struct{}{}
		}
	}

	for name := range merged {
		b.declared[name] = struct{}{}
	}
	for name, dependencySet := range merged {
		b.deps[name] = sortedSet(dependencySet)
		for _, dependency := range b.deps[name] {
			b.dependents[dependency] = append(b.dependents[dependency], name)
		}
	}
	for name := range b.dependents {
		sort.Strings(b.dependents[name])
	}
	b.graphErr = b.detectCycle()
	return b
}

// AddHost records or replaces the feature list of one host.
func (b *CpuFeatureBaseline) AddHost(id string, features []string) error {
	featureSet := make(map[string]struct{}, len(features))
	for _, feature := range features {
		if _, ok := b.declared[feature]; !ok {
			return ErrUnknownFeature
		}
		featureSet[feature] = struct{}{}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.hosts[id] = featureSet
	return nil
}

// HostCount returns the number of tracked hosts.
func (b *CpuFeatureBaseline) HostCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.hosts)
}

// Intersect recomputes the common baseline of all tracked hosts.
func (b *CpuFeatureBaseline) Intersect() ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.graphErr != nil {
		return nil, b.graphErr
	}

	var common map[string]struct{}
	for _, features := range b.hosts {
		if common == nil {
			common = copySet(features)
			continue
		}
		for feature := range common {
			if _, ok := features[feature]; !ok {
				delete(common, feature)
			}
		}
	}
	if common == nil {
		common = make(map[string]struct{})
	}

	candidate, err := b.closureSet(common)
	if err != nil {
		return nil, err
	}

	if intersects(candidate, b.disabledBoundary()) {
		previous := copyStrings(b.baseline)
		if !b.hasBaseline {
			b.baseline = []string{}
			b.baselineSet = make(map[string]struct{})
			b.hasBaseline = true
		}
		return previous, nil
	}

	if b.hasBaseline {
		candidate = intersectSets(candidate, b.baselineSet)
	}

	b.baseline = sortedSet(candidate)
	b.baselineSet = copySet(candidate)
	b.hasBaseline = true
	return copyStrings(b.baseline), nil
}

// Closure expands a feature set with its transitive dependencies.
func (b *CpuFeatureBaseline) Closure(features []string) ([]string, error) {
	if b.graphErr != nil {
		return nil, b.graphErr
	}
	featureSet := make(map[string]struct{}, len(features))
	for _, feature := range features {
		featureSet[feature] = struct{}{}
	}
	closed, err := b.closureSet(featureSet)
	if err != nil {
		return nil, err
	}
	return sortedSet(closed), nil
}

// Disable marks a feature as explicitly unavailable.
func (b *CpuFeatureBaseline) Disable(feature string) error {
	if _, ok := b.declared[feature]; !ok {
		return ErrUnknownFeature
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.disabled[feature] = struct{}{}

	if !b.hasBaseline {
		return nil
	}
	boundary := b.disabledBoundary()
	for candidate := range boundary {
		delete(b.baselineSet, candidate)
	}
	b.baseline = sortedSet(b.baselineSet)
	return nil
}

// Baseline returns the current baseline in ascending order.
func (b *CpuFeatureBaseline) Baseline() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return copyStrings(b.baseline)
}

// Diff compares the current baseline with a previous one.
func (b *CpuFeatureBaseline) Diff(previous []string) FeatureDiff {
	b.mu.RLock()
	current := copyStrings(b.baseline)
	b.mu.RUnlock()

	currentSet := setOf(current)
	previousSet := setOf(previous)
	added := make(map[string]struct{})
	removed := make(map[string]struct{})
	for feature := range currentSet {
		if _, ok := previousSet[feature]; !ok {
			added[feature] = struct{}{}
		}
	}
	for feature := range previousSet {
		if _, ok := currentSet[feature]; !ok {
			removed[feature] = struct{}{}
		}
	}
	return FeatureDiff{Added: sortedSet(added), Removed: sortedSet(removed)}
}

// Narrow shrinks the baseline to features, rejecting anything wider.
func (b *CpuFeatureBaseline) Narrow(features []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.graphErr != nil {
		return b.graphErr
	}
	featureSet := make(map[string]struct{}, len(features))
	for _, feature := range features {
		if _, ok := b.declared[feature]; !ok {
			return ErrBaselineWiden
		}
		featureSet[feature] = struct{}{}
	}
	narrowed, err := b.closureSet(featureSet)
	if err != nil {
		return err
	}
	if intersects(narrowed, b.disabledBoundary()) {
		return ErrBaselineWiden
	}
	if !b.hasBaseline {
		if len(narrowed) != 0 {
			return ErrBaselineWiden
		}
		b.baseline = []string{}
		b.baselineSet = make(map[string]struct{})
		b.hasBaseline = true
		return nil
	}
	for feature := range narrowed {
		if _, ok := b.baselineSet[feature]; !ok {
			return ErrBaselineWiden
		}
	}

	b.baseline = sortedSet(narrowed)
	b.baselineSet = copySet(narrowed)
	b.hasBaseline = true
	return nil
}

// Snapshot serialises the host set, disables and baseline.
func (b *CpuFeatureBaseline) Snapshot() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	snapshot := baselineSnapshot{
		Version:     snapshotVersion,
		Hosts:       make(map[string][]string, len(b.hosts)),
		Disabled:    sortedSet(b.disabled),
		Baseline:    copyStrings(b.baseline),
		HasBaseline: b.hasBaseline,
	}
	for id, features := range b.hosts {
		snapshot.Hosts[id] = sortedSet(features)
	}
	return json.Marshal(snapshot)
}

// Restore loads a previously captured baseline state.
func (b *CpuFeatureBaseline) Restore(data []byte) error {
	var snapshot baselineSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	hosts := make(map[string]map[string]struct{}, len(snapshot.Hosts))
	for id, features := range snapshot.Hosts {
		featureSet := make(map[string]struct{}, len(features))
		for _, feature := range features {
			if _, ok := b.declared[feature]; !ok {
				return ErrBadSnapshot
			}
			featureSet[feature] = struct{}{}
		}
		hosts[id] = featureSet
	}

	disabled := make(map[string]struct{}, len(snapshot.Disabled))
	for _, feature := range snapshot.Disabled {
		if _, ok := b.declared[feature]; !ok {
			return ErrBadSnapshot
		}
		disabled[feature] = struct{}{}
	}

	baselineSet := make(map[string]struct{}, len(snapshot.Baseline))
	for _, feature := range snapshot.Baseline {
		if _, ok := b.declared[feature]; !ok {
			return ErrBadSnapshot
		}
		baselineSet[feature] = struct{}{}
	}
	if !snapshot.HasBaseline && len(baselineSet) != 0 {
		return ErrBadSnapshot
	}
	if b.graphErr != nil || intersects(baselineSet, b.disabledBoundaryFor(disabled)) {
		return ErrBadSnapshot
	}
	closed, err := b.closureSet(baselineSet)
	if err != nil || !sameSet(closed, baselineSet) {
		return ErrBadSnapshot
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.hosts = hosts
	b.disabled = disabled
	b.baseline = sortedSet(baselineSet)
	b.baselineSet = baselineSet
	b.hasBaseline = snapshot.HasBaseline
	return nil
}

func (b *CpuFeatureBaseline) closureSet(features map[string]struct{}) (map[string]struct{}, error) {
	closed := make(map[string]struct{})
	state := make(map[string]uint8)

	var visit func(string) error
	visit = func(feature string) error {
		if _, ok := b.declared[feature]; !ok {
			return ErrUnknownFeature
		}
		switch state[feature] {
		case 1:
			return ErrCyclicDependency
		case 2:
			return nil
		}
		state[feature] = 1
		for _, dependency := range b.deps[feature] {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[feature] = 2
		closed[feature] = struct{}{}
		return nil
	}

	for _, feature := range sortedSet(features) {
		if err := visit(feature); err != nil {
			return nil, err
		}
	}
	return closed, nil
}

func (b *CpuFeatureBaseline) disabledBoundary() map[string]struct{} {
	return b.disabledBoundaryFor(b.disabled)
}

func (b *CpuFeatureBaseline) disabledBoundaryFor(disabled map[string]struct{}) map[string]struct{} {
	boundary := make(map[string]struct{})
	for _, feature := range sortedSet(disabled) {
		boundary[feature] = struct{}{}
		queue := []string{feature}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			for _, dependent := range b.dependents[current] {
				if _, seen := boundary[dependent]; seen {
					continue
				}
				boundary[dependent] = struct{}{}
				queue = append(queue, dependent)
			}
		}
	}
	return boundary
}

func (b *CpuFeatureBaseline) detectCycle() error {
	state := make(map[string]uint8)
	var visit func(string) error
	visit = func(feature string) error {
		switch state[feature] {
		case 1:
			return ErrCyclicDependency
		case 2:
			return nil
		}
		state[feature] = 1
		for _, dependency := range b.deps[feature] {
			if _, ok := b.declared[dependency]; !ok {
				continue
			}
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[feature] = 2
		return nil
	}
	for _, feature := range b.declaredNames() {
		if err := visit(feature); err != nil {
			return err
		}
	}
	return nil
}

func (b *CpuFeatureBaseline) declaredNames() []string {
	names := make([]string, 0, len(b.declared))
	for name := range b.declared {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func copyStrings(values []string) []string {
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func copySet(values map[string]struct{}) map[string]struct{} {
	copied := make(map[string]struct{}, len(values))
	for value := range values {
		copied[value] = struct{}{}
	}
	return copied
}

func setOf(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func sortedSet(values map[string]struct{}) []string {
	sorted := make([]string, 0, len(values))
	for value := range values {
		sorted = append(sorted, value)
	}
	sort.Strings(sorted)
	return sorted
}

func intersects(left, right map[string]struct{}) bool {
	if len(left) > len(right) {
		left, right = right, left
	}
	for value := range left {
		if _, ok := right[value]; ok {
			return true
		}
	}
	return false
}

func intersectSets(left, right map[string]struct{}) map[string]struct{} {
	if len(left) > len(right) {
		left, right = right, left
	}
	result := make(map[string]struct{})
	for value := range left {
		if _, ok := right[value]; ok {
			result[value] = struct{}{}
		}
	}
	return result
}

func sameSet(left, right map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for value := range left {
		if _, ok := right[value]; !ok {
			return false
		}
	}
	return true
}
