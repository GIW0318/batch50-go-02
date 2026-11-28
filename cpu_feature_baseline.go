package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	nodes []FeatureNode
}

// NewCpuFeatureBaseline builds a baseline calculator from the declared graph.
func NewCpuFeatureBaseline(nodes []FeatureNode) *CpuFeatureBaseline {
	return &CpuFeatureBaseline{nodes: nodes}
}

// AddHost records or replaces the feature list of one host.
func (b *CpuFeatureBaseline) AddHost(id string, features []string) error {
	return errNotImplemented
}

// HostCount returns the number of tracked hosts.
func (b *CpuFeatureBaseline) HostCount() int { return 0 }

// Intersect recomputes the common baseline of all tracked hosts.
func (b *CpuFeatureBaseline) Intersect() ([]string, error) { return nil, errNotImplemented }

// Closure expands a feature set with its transitive dependencies.
func (b *CpuFeatureBaseline) Closure(features []string) ([]string, error) {
	return nil, errNotImplemented
}

// Disable marks a feature as explicitly unavailable.
func (b *CpuFeatureBaseline) Disable(feature string) error { return errNotImplemented }

// Baseline returns the current baseline in ascending order.
func (b *CpuFeatureBaseline) Baseline() []string { return nil }

// Diff compares the current baseline with a previous one.
func (b *CpuFeatureBaseline) Diff(previous []string) FeatureDiff { return FeatureDiff{} }

// Narrow shrinks the baseline to features, rejecting anything wider.
func (b *CpuFeatureBaseline) Narrow(features []string) error { return errNotImplemented }

// Snapshot serialises the host set, disables and baseline.
func (b *CpuFeatureBaseline) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore loads a previously captured baseline state.
func (b *CpuFeatureBaseline) Restore(data []byte) error { return errNotImplemented }
