package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch50-go-game-render2-01"
)

func newCompactor(t *testing.T) *impl.AnimationCurveCompactor {
	t.Helper()
	c, err := impl.NewAnimationCurveCompactor(impl.CompactorConfig{
		Tolerance:    0.01,
		ChunkSamples: 64,
		MaxKeys:      32,
	})
	if err != nil {
		t.Fatalf("NewAnimationCurveCompactor: %v", err)
	}
	return c
}

func scalarRamp(n int) []impl.Sample {
	out := make([]impl.Sample, 0, n)
	for i := 0; i < n; i++ {
		f := float64(i)
		out = append(out, impl.Sample{Time: f, Value: impl.Vec4{X: 2 * f}})
	}
	return out
}

func mustAdd(t *testing.T, c *impl.AnimationCurveCompactor, spec impl.ChannelSpec) {
	t.Helper()
	if err := c.AddChannel(spec); err != nil {
		t.Fatalf("AddChannel(%q): %v", spec.ID, err)
	}
}

func TestAddChannelRejectsBlankID(t *testing.T) {
	c := newCompactor(t)
	spec := impl.ChannelSpec{ID: "   ", Kind: impl.CurveScalar, Samples: scalarRamp(3)}
	if err := c.AddChannel(spec); !errors.Is(err, impl.ErrEmptyChannelID) {
		t.Fatalf("blank channel id error = %v, want ErrEmptyChannelID", err)
	}
}

func TestAddChannelRejectsDuplicate(t *testing.T) {
	c := newCompactor(t)
	spec := impl.ChannelSpec{ID: "hips", Kind: impl.CurveScalar, Samples: scalarRamp(3)}
	mustAdd(t, c, spec)
	if err := c.AddChannel(spec); !errors.Is(err, impl.ErrDuplicateChannel) {
		t.Fatalf("duplicate channel error = %v, want ErrDuplicateChannel", err)
	}
	if got := len(c.Channels()); got != 1 {
		t.Fatalf("Channels() = %d entries after duplicate add, want 1", got)
	}
}

func TestAddChannelRejectsUnorderedSamples(t *testing.T) {
	c := newCompactor(t)
	samples := []impl.Sample{
		{Time: 0, Value: impl.Vec4{X: 0}},
		{Time: 2, Value: impl.Vec4{X: 2}},
		{Time: 1, Value: impl.Vec4{X: 1}},
	}
	err := c.AddChannel(impl.ChannelSpec{ID: "spine", Kind: impl.CurveScalar, Samples: samples})
	if !errors.Is(err, impl.ErrSampleOrder) {
		t.Fatalf("unordered samples error = %v, want ErrSampleOrder", err)
	}
}

func TestSetToleranceRejectsNonPositive(t *testing.T) {
	c := newCompactor(t)
	for _, tol := range []float64{0, -0.5} {
		if err := c.SetTolerance(tol); !errors.Is(err, impl.ErrInvalidTolerance) {
			t.Fatalf("SetTolerance(%v) = %v, want ErrInvalidTolerance", tol, err)
		}
	}
	if err := c.SetTolerance(0.25); err != nil {
		t.Fatalf("SetTolerance(0.25) = %v, want nil", err)
	}
}

func TestCompressScalarRampKeepsEndpoints(t *testing.T) {
	c := newCompactor(t)
	mustAdd(t, c, impl.ChannelSpec{ID: "hips", Kind: impl.CurveScalar, Samples: scalarRamp(11)})
	stats, err := c.Compress("hips")
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}
	keys, err := c.Keys("hips")
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("linear ramp keys = %d, want 2", len(keys))
	}
	if keys[0].Time != 0 || keys[len(keys)-1].Time != 10 {
		t.Fatalf("endpoint times = %v..%v, want 0..10", keys[0].Time, keys[len(keys)-1].Time)
	}
	if stats.Keys != 2 || stats.Input != 11 || stats.Removed != 9 {
		t.Fatalf("stats = %+v, want keys=2 input=11 removed=9", stats)
	}
}

func TestCompressTighterToleranceKeepsMoreKeys(t *testing.T) {
	samples := []impl.Sample{
		{Time: 0, Value: impl.Vec4{X: 0}},
		{Time: 1, Value: impl.Vec4{X: 10}},
		{Time: 2, Value: impl.Vec4{X: 10}},
		{Time: 3, Value: impl.Vec4{X: 10}},
	}
	loose := newCompactor(t)
	if err := loose.SetTolerance(20); err != nil {
		t.Fatalf("SetTolerance(20): %v", err)
	}
	mustAdd(t, loose, impl.ChannelSpec{ID: "arm", Kind: impl.CurveScalar, Samples: samples})
	if _, err := loose.Compress("arm"); err != nil {
		t.Fatalf("Compress loose: %v", err)
	}
	looseKeys, err := loose.Keys("arm")
	if err != nil {
		t.Fatalf("Keys loose: %v", err)
	}

	tight := newCompactor(t)
	if err := tight.SetTolerance(0.001); err != nil {
		t.Fatalf("SetTolerance(0.001): %v", err)
	}
	mustAdd(t, tight, impl.ChannelSpec{ID: "arm", Kind: impl.CurveScalar, Samples: samples})
	if _, err := tight.Compress("arm"); err != nil {
		t.Fatalf("Compress tight: %v", err)
	}
	tightKeys, err := tight.Keys("arm")
	if err != nil {
		t.Fatalf("Keys tight: %v", err)
	}

	if len(looseKeys) != 2 {
		t.Fatalf("loose keys = %d, want 2", len(looseKeys))
	}
	if len(tightKeys) <= len(looseKeys) {
		t.Fatalf("tight keys = %d, want more than the %d loose keys", len(tightKeys), len(looseKeys))
	}
}

func TestEvaluateScalarLinearBetweenKeys(t *testing.T) {
	c := newCompactor(t)
	mustAdd(t, c, impl.ChannelSpec{ID: "hips", Kind: impl.CurveScalar, Samples: scalarRamp(5)})
	if _, err := c.Compress("hips"); err != nil {
		t.Fatalf("Compress: %v", err)
	}
	got, err := c.Evaluate("hips", 2.5)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if math.Abs(got.X-5) > 1e-9 {
		t.Fatalf("Evaluate(2.5).X = %v, want 5", got.X)
	}
}

func TestCompressQuaternionInterpolatesShortestArc(t *testing.T) {
	c := newCompactor(t)
	half := math.Sqrt2 / 2
	samples := []impl.Sample{
		{Time: 0, Value: impl.Vec4{W: 1}},
		{Time: 1, Value: impl.Vec4{Z: half, W: half}},
	}
	mustAdd(t, c, impl.ChannelSpec{ID: "root_q", Kind: impl.CurveQuaternion, Samples: samples})
	if _, err := c.Compress("root_q"); err != nil {
		t.Fatalf("Compress: %v", err)
	}
	got, err := c.Evaluate("root_q", 0.5)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	wantZ := math.Sin(math.Pi / 8)
	wantW := math.Cos(math.Pi / 8)
	if math.Abs(got.Z-wantZ) > 1e-6 || math.Abs(got.W-wantW) > 1e-6 {
		t.Fatalf("half-way quaternion = (z=%v w=%v), want (z=%v w=%v)", got.Z, got.W, wantZ, wantW)
	}
}

func TestEvaluateUnknownChannel(t *testing.T) {
	c := newCompactor(t)
	if _, err := c.Evaluate("nope", 0); !errors.Is(err, impl.ErrUnknownChannel) {
		t.Fatalf("Evaluate on unknown channel = %v, want ErrUnknownChannel", err)
	}
}

func TestEvaluateBeforeCompressReturnsNotCompressed(t *testing.T) {
	c := newCompactor(t)
	mustAdd(t, c, impl.ChannelSpec{ID: "hips", Kind: impl.CurveScalar, Samples: scalarRamp(4)})
	if _, err := c.Evaluate("hips", 1); !errors.Is(err, impl.ErrNotCompressed) {
		t.Fatalf("Evaluate before Compress = %v, want ErrNotCompressed", err)
	}
}

func TestTrimCapsKeyCount(t *testing.T) {
	c := newCompactor(t)
	samples := make([]impl.Sample, 0, 9)
	for i := 0; i < 9; i++ {
		v := 0.0
		if i%2 == 1 {
			v = 5
		}
		samples = append(samples, impl.Sample{Time: float64(i), Value: impl.Vec4{X: v}})
	}
	if err := c.SetTolerance(0.001); err != nil {
		t.Fatalf("SetTolerance: %v", err)
	}
	mustAdd(t, c, impl.ChannelSpec{ID: "spine", Kind: impl.CurveScalar, Samples: samples})
	if _, err := c.Compress("spine"); err != nil {
		t.Fatalf("Compress: %v", err)
	}
	if err := c.Trim("spine", 3); err != nil {
		t.Fatalf("Trim: %v", err)
	}
	keys, err := c.Keys("spine")
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	if len(keys) != 3 {
		t.Fatalf("keys after Trim = %d, want 3", len(keys))
	}
	if keys[0].Time != 0 || keys[len(keys)-1].Time != 8 {
		t.Fatalf("trimmed endpoints = %v..%v, want 0..8", keys[0].Time, keys[len(keys)-1].Time)
	}
}

func TestCompressAllReportsStatsPerChannel(t *testing.T) {
	c := newCompactor(t)
	for _, id := range []string{"hips", "spine"} {
		mustAdd(t, c, impl.ChannelSpec{ID: id, Kind: impl.CurveScalar, Samples: scalarRamp(6)})
	}
	stats, err := c.CompressAll()
	if err != nil {
		t.Fatalf("CompressAll: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("CompressAll returned %d stats, want 2", len(stats))
	}
	inputs := map[string]int{}
	for _, s := range stats {
		inputs[s.ID] = s.Input
	}
	if inputs["hips"] != 6 || inputs["spine"] != 6 {
		t.Fatalf("stats inputs = %v, want hips=6 spine=6", inputs)
	}
}

func TestSnapshotRestorePreservesKeys(t *testing.T) {
	c := newCompactor(t)
	mustAdd(t, c, impl.ChannelSpec{ID: "hips", Kind: impl.CurveScalar, Samples: scalarRamp(6)})
	if _, err := c.Compress("hips"); err != nil {
		t.Fatalf("Compress: %v", err)
	}
	want, err := c.Keys("hips")
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newCompactor(t)
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got, err := other.Keys("hips")
	if err != nil {
		t.Fatalf("Keys after Restore: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("restored keys = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Time != want[i].Time || got[i].Value.X != want[i].Value.X {
			t.Fatalf("key %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRestoreRejectsBadPayload(t *testing.T) {
	c := newCompactor(t)
	if err := c.Restore([]byte("{not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(bad payload) = %v, want ErrBadSnapshot", err)
	}
}

func TestChannelsListsRegisteredIDs(t *testing.T) {
	c := newCompactor(t)
	for _, id := range []string{"hips", "spine"} {
		mustAdd(t, c, impl.ChannelSpec{ID: id, Kind: impl.CurveScalar, Samples: scalarRamp(4)})
	}
	got := c.Channels()
	if len(got) != 2 {
		t.Fatalf("Channels() = %v, want two identifiers", got)
	}
	if got[0] != "hips" || got[1] != "spine" {
		t.Fatalf("Channels() = %v, want [hips spine]", got)
	}
}
