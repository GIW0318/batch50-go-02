package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt2-03"
)

func featureNodes() []impl.FeatureNode {
	return []impl.FeatureNode{
		{Name: "sse4_2"},
		{Name: "avx", DependsOn: []string{"sse4_2"}},
		{Name: "avx2", DependsOn: []string{"avx"}},
		{Name: "fma", DependsOn: []string{"avx2"}},
	}
}

func baselineFixture(t *testing.T) *impl.CpuFeatureBaseline {
	t.Helper()
	b := impl.NewCpuFeatureBaseline(featureNodes())
	if err := b.AddHost("h1", []string{"sse4_2", "avx", "avx2"}); err != nil {
		t.Fatalf("AddHost h1: %v", err)
	}
	if err := b.AddHost("h2", []string{"sse4_2", "avx", "avx2", "fma"}); err != nil {
		t.Fatalf("AddHost h2: %v", err)
	}
	return b
}

func equalList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestHostCountTracksHosts(t *testing.T) {
	b := baselineFixture(t)
	if got := b.HostCount(); got != 2 {
		t.Fatalf("HostCount = %d, want 2", got)
	}
	if err := b.AddHost("h1", []string{"sse4_2"}); err != nil {
		t.Fatalf("AddHost replace: %v", err)
	}
	if got := b.HostCount(); got != 2 {
		t.Fatalf("HostCount after replace = %d, want 2", got)
	}
}

func TestIntersectReturnsCommonFeatures(t *testing.T) {
	b := baselineFixture(t)
	got, err := b.Intersect()
	if err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	want := []string{"avx", "avx2", "sse4_2"}
	if !equalList(got, want) {
		t.Fatalf("Intersect = %v, want %v", got, want)
	}
}

func TestClosureAddsDependencies(t *testing.T) {
	b := baselineFixture(t)
	got, err := b.Closure([]string{"avx2"})
	if err != nil {
		t.Fatalf("Closure: %v", err)
	}
	want := []string{"avx", "avx2", "sse4_2"}
	if !equalList(got, want) {
		t.Fatalf("Closure = %v, want %v", got, want)
	}
}

func TestClosureRejectsUnknownFeature(t *testing.T) {
	b := baselineFixture(t)
	_, err := b.Closure([]string{"vmx"})
	if !errors.Is(err, impl.ErrUnknownFeature) {
		t.Fatalf("Closure unknown: got %v, want ErrUnknownFeature", err)
	}
}

func TestDisablePropagatesToDependents(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	if err := b.Disable("avx"); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	got := b.Baseline()
	want := []string{"sse4_2"}
	if !equalList(got, want) {
		t.Fatalf("Baseline after disable = %v, want %v", got, want)
	}
}

func TestDisableRejectsUnknownFeature(t *testing.T) {
	b := baselineFixture(t)
	err := b.Disable("vmx")
	if !errors.Is(err, impl.ErrUnknownFeature) {
		t.Fatalf("Disable unknown: got %v, want ErrUnknownFeature", err)
	}
}

func TestNarrowRejectsWiderSet(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	err := b.Narrow([]string{"avx", "fma"})
	if !errors.Is(err, impl.ErrBaselineWiden) {
		t.Fatalf("Narrow wider: got %v, want ErrBaselineWiden", err)
	}
}

func TestNarrowAcceptsSubset(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	if err := b.Narrow([]string{"sse4_2"}); err != nil {
		t.Fatalf("Narrow subset: %v", err)
	}
	if got := b.Baseline(); !equalList(got, []string{"sse4_2"}) {
		t.Fatalf("Baseline after narrow = %v, want [sse4_2]", got)
	}
}

func TestDiffReportsRemoved(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	if err := b.Narrow([]string{"sse4_2"}); err != nil {
		t.Fatalf("Narrow: %v", err)
	}
	d := b.Diff([]string{"avx", "avx2", "sse4_2"})
	if len(d.Added) != 0 {
		t.Fatalf("Diff.Added = %v, want empty", d.Added)
	}
	if !equalList(d.Removed, []string{"avx", "avx2"}) {
		t.Fatalf("Diff.Removed = %v, want [avx avx2]", d.Removed)
	}
}

func TestSecondIntersectNarrowsBaseline(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("first Intersect: %v", err)
	}
	if err := b.AddHost("h3", []string{"sse4_2", "avx"}); err != nil {
		t.Fatalf("AddHost h3: %v", err)
	}
	got, err := b.Intersect()
	if err != nil {
		t.Fatalf("second Intersect: %v", err)
	}
	want := []string{"avx", "sse4_2"}
	if !equalList(got, want) {
		t.Fatalf("second Intersect = %v, want %v", got, want)
	}
}

func TestSnapshotRestoreBaseline(t *testing.T) {
	b := baselineFixture(t)
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	snap, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := b.AddHost("h3", []string{"sse4_2"}); err != nil {
		t.Fatalf("AddHost h3: %v", err)
	}
	if _, err := b.Intersect(); err != nil {
		t.Fatalf("second Intersect: %v", err)
	}
	if err := b.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := b.HostCount(); got != 2 {
		t.Fatalf("HostCount after restore = %d, want 2", got)
	}
	if got := b.Baseline(); !equalList(got, []string{"avx", "avx2", "sse4_2"}) {
		t.Fatalf("Baseline after restore = %v, want [avx avx2 sse4_2]", got)
	}
}

func TestRestoreRejectsBadData(t *testing.T) {
	b := baselineFixture(t)
	err := b.Restore([]byte("definitely-not-a-snapshot"))
	if !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore bad data: got %v, want ErrBadSnapshot", err)
	}
}

func TestAddHostReplacesFeatures(t *testing.T) {
	b := impl.NewCpuFeatureBaseline(featureNodes())
	if err := b.AddHost("h1", []string{"sse4_2"}); err != nil {
		t.Fatalf("first AddHost: %v", err)
	}
	if err := b.AddHost("h1", []string{"sse4_2", "avx"}); err != nil {
		t.Fatalf("second AddHost: %v", err)
	}
	got, err := b.Intersect()
	if err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	want := []string{"avx", "sse4_2"}
	if !equalList(got, want) {
		t.Fatalf("Intersect = %v, want %v", got, want)
	}
}

func TestDisjointHostsGiveEmptyBaseline(t *testing.T) {
	b := impl.NewCpuFeatureBaseline(featureNodes())
	if err := b.AddHost("h1", []string{"sse4_2"}); err != nil {
		t.Fatalf("AddHost h1: %v", err)
	}
	if err := b.AddHost("h2", []string{"avx"}); err != nil {
		t.Fatalf("AddHost h2: %v", err)
	}
	got, err := b.Intersect()
	if err != nil {
		t.Fatalf("Intersect: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Intersect of disjoint hosts = %v, want empty", got)
	}
}

func TestClosureIsIdempotent(t *testing.T) {
	b := baselineFixture(t)
	first, err := b.Closure([]string{"avx2"})
	if err != nil {
		t.Fatalf("first Closure: %v", err)
	}
	second, err := b.Closure(first)
	if err != nil {
		t.Fatalf("second Closure: %v", err)
	}
	if !equalList(first, second) {
		t.Fatalf("Closure not idempotent: %v then %v", first, second)
	}
}
