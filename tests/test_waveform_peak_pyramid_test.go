package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-av2-04"
)

func evenSamples() []float64 {
	return []float64{0.5, -0.25, 0.75, 0.1, -0.6, 0.3, -0.1, 0.9}
}

func mustPyramid(t *testing.T, fanout, levels int) *impl.WaveformPeakPyramid {
	t.Helper()
	p, err := impl.NewWaveformPeakPyramid(fanout, levels)
	if err != nil {
		t.Fatalf("NewWaveformPeakPyramid(%d,%d) error = %v", fanout, levels, err)
	}
	if p == nil {
		t.Fatal("NewWaveformPeakPyramid returned nil pyramid")
	}
	return p
}

func builtPyramid(t *testing.T, fanout, levels int, samples []float64) *impl.WaveformPeakPyramid {
	t.Helper()
	p := mustPyramid(t, fanout, levels)
	if err := p.Build(samples); err != nil {
		t.Fatalf("Build error = %v", err)
	}
	return p
}

func TestNewRejectsInvalidFanoutAndLevels(t *testing.T) {
	cases := []struct {
		fanout int
		levels int
	}{
		{1, 2},
		{0, 2},
		{2, 0},
		{2, 9},
	}
	for _, c := range cases {
		if _, err := impl.NewWaveformPeakPyramid(c.fanout, c.levels); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("fanout=%d levels=%d error = %v, want ErrInvalidConfig", c.fanout, c.levels, err)
		}
	}
}

func TestLevelCountMatchesConfig(t *testing.T) {
	p := mustPyramid(t, 4, 3)

	if got := p.LevelCount(); got != 3 {
		t.Fatalf("LevelCount() = %d, want 3", got)
	}
	if got := p.Samples(); got != 0 {
		t.Fatalf("Samples() = %d, want 0 before Build", got)
	}
}

func TestBuildLevelZeroBuckets(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) error = %v", err)
	}
	if len(level) != 4 {
		t.Fatalf("level 0 buckets = %d, want 4", len(level))
	}
	first := level[0]
	if first.Min != -0.25 || first.Max != 0.5 || first.Count != 2 {
		t.Fatalf("bucket 0 = %+v, want min -0.25 max 0.5 count 2", first)
	}
	if got := p.Samples(); got != 8 {
		t.Fatalf("Samples() = %d, want 8 after Build", got)
	}
}

func TestBuildAggregatesHigherLevels(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	level, err := p.Level(1)
	if err != nil {
		t.Fatalf("Level(1) error = %v", err)
	}
	if len(level) != 2 {
		t.Fatalf("level 1 buckets = %d, want 2", len(level))
	}
	if level[0].Min != -0.25 || level[0].Max != 0.75 || level[0].Count != 4 {
		t.Fatalf("bucket 0 = %+v, want min -0.25 max 0.75 count 4", level[0])
	}
	if level[1].Min != -0.6 || level[1].Max != 0.9 || level[1].Count != 4 {
		t.Fatalf("bucket 1 = %+v, want min -0.6 max 0.9 count 4", level[1])
	}
}

func TestEmptyPyramidHasNoBuckets(t *testing.T) {
	p := mustPyramid(t, 2, 2)

	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) error = %v", err)
	}
	if len(level) != 0 {
		t.Fatalf("empty level buckets = %d, want 0", len(level))
	}
	if _, ok := p.BucketAt(0, 0); ok {
		t.Fatal("BucketAt(0,0) found a bucket on an empty pyramid")
	}
}

func TestBucketAtReturnsBucketAndOutOfRange(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	bucket, ok := p.BucketAt(0, 1)
	if !ok {
		t.Fatal("BucketAt(0,1) not found")
	}
	if bucket.Min != 0.1 || bucket.Max != 0.75 || bucket.Count != 2 {
		t.Fatalf("bucket = %+v, want min 0.1 max 0.75 count 2", bucket)
	}
	if _, ok := p.BucketAt(0, 99); ok {
		t.Fatal("BucketAt(0,99) reported a bucket beyond the level")
	}
	if _, ok := p.BucketAt(3, 0); ok {
		t.Fatal("BucketAt(3,0) reported a bucket on a missing level")
	}
}

func TestLevelRejectsOutOfRange(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	if _, err := p.Level(-1); !errors.Is(err, impl.ErrLevelOutOfRange) {
		t.Fatalf("Level(-1) error = %v, want ErrLevelOutOfRange", err)
	}
	if _, err := p.Level(2); !errors.Is(err, impl.ErrLevelOutOfRange) {
		t.Fatalf("Level(2) error = %v, want ErrLevelOutOfRange", err)
	}
}

func TestRangeMergesBuckets(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	merged, err := p.Range(0, 0, 1)
	if err != nil {
		t.Fatalf("Range(0,0,1) error = %v", err)
	}
	if merged.Min != -0.25 || merged.Max != 0.75 || merged.Count != 4 {
		t.Fatalf("merged bucket = %+v, want min -0.25 max 0.75 count 4", merged)
	}
}

func TestRangeRejectsInvalidBounds(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	if _, err := p.Range(0, -1, 1); !errors.Is(err, impl.ErrRangeInvalid) {
		t.Fatalf("negative from error = %v, want ErrRangeInvalid", err)
	}
	if _, err := p.Range(0, 0, 4); !errors.Is(err, impl.ErrRangeInvalid) {
		t.Fatalf("from beyond level error = %v, want ErrRangeInvalid", err)
	}
	if _, err := p.Range(0, 2, 1); !errors.Is(err, impl.ErrRangeInvalid) {
		t.Fatalf("inverted range error = %v, want ErrRangeInvalid", err)
	}
}

func TestAppendExtendsWithinBucket(t *testing.T) {
	p := builtPyramid(t, 8, 2, []float64{0.2, -0.1, 0.4, 0.6})

	if err := p.Append([]float64{0.9, -0.9}); err != nil {
		t.Fatalf("Append error = %v", err)
	}
	if got := p.Samples(); got != 6 {
		t.Fatalf("Samples() = %d, want 6 after append", got)
	}
	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) error = %v", err)
	}
	if len(level) != 1 {
		t.Fatalf("level 0 buckets = %d, want 1", len(level))
	}
	if level[0].Min != -0.9 || level[0].Max != 0.9 || level[0].Count != 6 {
		t.Fatalf("appended bucket = %+v, want min -0.9 max 0.9 count 6", level[0])
	}
}

func TestAppendEmptyIsNoop(t *testing.T) {
	p := builtPyramid(t, 8, 2, []float64{0.2, -0.1, 0.4, 0.6})

	if err := p.Append(nil); err != nil {
		t.Fatalf("Append(nil) error = %v", err)
	}
	if got := p.Samples(); got != 4 {
		t.Fatalf("Samples() = %d, want 4 after empty append", got)
	}
	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) error = %v", err)
	}
	if len(level) != 1 || level[0].Count != 4 {
		t.Fatalf("bucket after empty append = %+v, want single bucket with count 4", level)
	}
}

func TestTrimToBucketBoundary(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	if err := p.Trim(4); err != nil {
		t.Fatalf("Trim(4) error = %v", err)
	}
	if got := p.Samples(); got != 4 {
		t.Fatalf("Samples() = %d, want 4 after trim", got)
	}
	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) error = %v", err)
	}
	if len(level) != 2 {
		t.Fatalf("level 0 buckets = %d, want 2 after trim", len(level))
	}
	upper, err := p.Level(1)
	if err != nil {
		t.Fatalf("Level(1) error = %v", err)
	}
	if len(upper) != 1 || upper[0].Count != 4 {
		t.Fatalf("level 1 after trim = %+v, want one bucket with count 4", upper)
	}
}

func TestTrimRejectsInvalidCount(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	if err := p.Trim(-1); !errors.Is(err, impl.ErrInvalidSampleCount) {
		t.Fatalf("negative trim error = %v, want ErrInvalidSampleCount", err)
	}
	if err := p.Trim(9); !errors.Is(err, impl.ErrTrimBeyond) {
		t.Fatalf("oversized trim error = %v, want ErrTrimBeyond", err)
	}
	if got := p.Samples(); got != 8 {
		t.Fatalf("Samples() = %d, want 8 after rejected trims", got)
	}
}

func TestResetClearsLevels(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	if err := p.Reset(); err != nil {
		t.Fatalf("Reset error = %v", err)
	}
	if got := p.Samples(); got != 0 {
		t.Fatalf("Samples() = %d, want 0 after reset", got)
	}
	level, err := p.Level(0)
	if err != nil {
		t.Fatalf("Level(0) after reset error = %v", err)
	}
	if len(level) != 0 {
		t.Fatalf("level 0 buckets = %d, want 0 after reset", len(level))
	}
	if got := p.LevelCount(); got != 2 {
		t.Fatalf("LevelCount() = %d, want 2 after reset", got)
	}
}

func TestSnapshotRestoreKeepsLevels(t *testing.T) {
	p := builtPyramid(t, 2, 2, evenSamples())

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := mustPyramid(t, 2, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore(valid) error = %v", err)
	}
	if got := restored.Samples(); got != 8 {
		t.Fatalf("restored Samples() = %d, want 8", got)
	}
	bucket, ok := restored.BucketAt(1, 1)
	if !ok {
		t.Fatal("restored BucketAt(1,1) not found")
	}
	if bucket.Min != -0.6 || bucket.Max != 0.9 || bucket.Count != 4 {
		t.Fatalf("restored bucket = %+v, want min -0.6 max 0.9 count 4", bucket)
	}

	if err := restored.Restore([]byte(`{}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Samples(); got != 8 {
		t.Fatalf("Samples() = %d, want 8 after corrupt restore", got)
	}
}
