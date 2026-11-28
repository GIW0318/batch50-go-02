package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch50-go-game-render2-02"
)

func newExtractor(t *testing.T) *impl.RootMotionExtractor {
	t.Helper()
	r, err := impl.NewRootMotionExtractor(impl.ExtractorConfig{
		MaxFrames:  64,
		StepFrames: 1,
		YawEpsilon: 0.01,
	})
	if err != nil {
		t.Fatalf("NewRootMotionExtractor: %v", err)
	}
	return r
}

func rootClip(id string, loop bool, frames int, dx, dy float64) impl.ClipSpec {
	root := make([]impl.BoneFrame, 0, frames)
	for i := 0; i < frames; i++ {
		f := float64(i)
		root = append(root, impl.BoneFrame{
			Time:     f,
			Position: impl.Vec3{X: dx * f, Y: dy * f, Z: 0},
			Rotation: impl.Vec3{X: 0, Y: 12 * f, Z: 0},
			Scale:    impl.Vec3{X: 1, Y: 1, Z: 1},
		})
	}
	pelvis := []impl.BoneFrame{{
		Time:     0,
		Position: impl.Vec3{X: 0, Y: 1, Z: 0},
		Scale:    impl.Vec3{X: 1, Y: 1, Z: 1},
	}}
	return impl.ClipSpec{
		ID:       id,
		Loop:     loop,
		RootBone: "root",
		Tracks: []impl.BoneTrack{
			{Name: "root", Frames: root},
			{Name: "pelvis", Frames: pelvis},
		},
	}
}

func mustAddClip(t *testing.T, r *impl.RootMotionExtractor, spec impl.ClipSpec) {
	t.Helper()
	if err := r.AddClip(spec); err != nil {
		t.Fatalf("AddClip(%q): %v", spec.ID, err)
	}
}

func TestAddClipRejectsBlankID(t *testing.T) {
	r := newExtractor(t)
	err := r.AddClip(rootClip("  ", false, 3, 1, 0))
	if !errors.Is(err, impl.ErrEmptyClipID) {
		t.Fatalf("blank clip id error = %v, want ErrEmptyClipID", err)
	}
}

func TestAddClipRejectsDuplicate(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 3, 1, 0))
	err := r.AddClip(rootClip("run", false, 3, 1, 0))
	if !errors.Is(err, impl.ErrDuplicateClip) {
		t.Fatalf("duplicate clip error = %v, want ErrDuplicateClip", err)
	}
}

func TestAddClipRejectsFrameLimit(t *testing.T) {
	r, err := impl.NewRootMotionExtractor(impl.ExtractorConfig{MaxFrames: 4, StepFrames: 1})
	if err != nil {
		t.Fatalf("NewRootMotionExtractor: %v", err)
	}
	if err := r.AddClip(rootClip("walk", false, 5, 1, 0)); !errors.Is(err, impl.ErrFrameLimit) {
		t.Fatalf("over limit error = %v, want ErrFrameLimit", err)
	}
	if got := len(r.Clips()); got != 0 {
		t.Fatalf("Clips() = %d after rejected clip, want 0", got)
	}
}

func TestAddClipRejectsBlankRootBone(t *testing.T) {
	r := newExtractor(t)
	spec := rootClip("run", false, 3, 1, 0)
	spec.RootBone = " "
	if err := r.AddClip(spec); !errors.Is(err, impl.ErrRootBoneRequired) {
		t.Fatalf("blank root bone error = %v, want ErrRootBoneRequired", err)
	}
}

func TestSetStepFramesRejectsZero(t *testing.T) {
	r := newExtractor(t)
	for _, n := range []int{0, -2} {
		if err := r.SetStepFrames(n); !errors.Is(err, impl.ErrInvalidStep) {
			t.Fatalf("SetStepFrames(%d) = %v, want ErrInvalidStep", n, err)
		}
	}
	if err := r.SetStepFrames(2); err != nil {
		t.Fatalf("SetStepFrames(2) = %v, want nil", err)
	}
}

func TestExtractAccumulatesHorizontalTranslation(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	res, err := r.Extract("run")
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if math.Abs(res.Total.X-4) > 1e-9 {
		t.Fatalf("total X = %v, want 4", res.Total.X)
	}
	if math.Abs(res.Total.Y) > 1e-9 {
		t.Fatalf("total Y = %v, want 0", res.Total.Y)
	}
	if len(res.Segments) != 4 {
		t.Fatalf("segments = %d, want 4", len(res.Segments))
	}
}

func TestExtractIgnoresVerticalRootMotion(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("jump", false, 4, 0, 10))
	res, err := r.Extract("jump")
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if math.Abs(res.Total.X) > 1e-9 || math.Abs(res.Total.Z) > 1e-9 {
		t.Fatalf("horizontal total = (%v, %v), want zero", res.Total.X, res.Total.Z)
	}
	if math.Abs(res.Total.Y) > 1e-9 {
		t.Fatalf("vertical total = %v, want 0", res.Total.Y)
	}
}

func TestStepDeltaMatchesFrameRange(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	d, err := r.StepDelta("run", 1, 3)
	if err != nil {
		t.Fatalf("StepDelta: %v", err)
	}
	if d.From != 1 || d.To != 3 {
		t.Fatalf("delta range = %d..%d, want 1..3", d.From, d.To)
	}
	if math.Abs(d.Translation.X-2) > 1e-9 {
		t.Fatalf("delta X = %v, want 2", d.Translation.X)
	}
}

func TestStepDeltaRejectsInvertedRange(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	if _, err := r.StepDelta("run", 3, 1); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("inverted range error = %v, want ErrInvalidRange", err)
	}
	if _, err := r.StepDelta("run", 0, 9); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("out of range error = %v, want ErrInvalidRange", err)
	}
}

func TestInPlaceStartsAtOrigin(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	if _, err := r.Extract("run"); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	frames, err := r.InPlace("run")
	if err != nil {
		t.Fatalf("InPlace: %v", err)
	}
	if len(frames) != 5 {
		t.Fatalf("in-place frames = %d, want 5", len(frames))
	}
	if math.Abs(frames[0].Position.X) > 1e-9 || math.Abs(frames[0].Position.Z) > 1e-9 {
		t.Fatalf("first in-place position = %+v, want origin", frames[0].Position)
	}
}

func TestExtractIsIdempotent(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	first, err := r.Extract("run")
	if err != nil {
		t.Fatalf("first Extract: %v", err)
	}
	second, err := r.Extract("run")
	if err != nil {
		t.Fatalf("second Extract: %v", err)
	}
	if len(second.Segments) != len(first.Segments) {
		t.Fatalf("second segments = %d, want %d", len(second.Segments), len(first.Segments))
	}
	if math.Abs(second.Total.X-first.Total.X) > 1e-9 || math.Abs(second.Total.Z-first.Total.Z) > 1e-9 {
		t.Fatalf("second total = %+v, want %+v", second.Total, first.Total)
	}
}

func TestLoopDeltaReturnsSeamDelta(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("stride", true, 4, 1, 0))
	d, err := r.LoopDelta("stride")
	if err != nil {
		t.Fatalf("LoopDelta: %v", err)
	}
	if math.Abs(d.Translation.X-3) > 1e-9 {
		t.Fatalf("seam X = %v, want 3", d.Translation.X)
	}
	if math.Abs(d.Translation.Z) > 1e-9 {
		t.Fatalf("seam Z = %v, want 0", d.Translation.Z)
	}
}

func TestMissingRootReportsReason(t *testing.T) {
	r := newExtractor(t)
	spec := impl.ClipSpec{
		ID:       "idle",
		RootBone: "root",
		Tracks: []impl.BoneTrack{{
			Name:   "pelvis",
			Frames: []impl.BoneFrame{{Time: 0, Scale: impl.Vec3{X: 1, Y: 1, Z: 1}}},
		}},
	}
	mustAddClip(t, r, spec)
	missing, reason := r.MissingRoot("idle")
	if !missing {
		t.Fatalf("MissingRoot = false, want true for a clip without a root track")
	}
	if reason == "" {
		t.Fatalf("reason is empty, want a recorded cause")
	}
	res, err := r.Extract("idle")
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if math.Abs(res.Total.X) > 1e-9 || math.Abs(res.Total.Y) > 1e-9 || math.Abs(res.Total.Z) > 1e-9 {
		t.Fatalf("total = %+v, want zero motion", res.Total)
	}
}

func TestSnapshotRestorePreservesSegments(t *testing.T) {
	r := newExtractor(t)
	mustAddClip(t, r, rootClip("run", false, 5, 1, 0))
	if _, err := r.Extract("run"); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if err := r.Rebase("run", 2); err != nil {
		t.Fatalf("Rebase: %v", err)
	}
	want, err := r.Stats("run")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newExtractor(t)
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got, err := other.Stats("run")
	if err != nil {
		t.Fatalf("Stats after Restore: %v", err)
	}
	if got.Frames != want.Frames || got.Segments != want.Segments {
		t.Fatalf("restored stats = %+v, want frames=%d segments=%d", got, want.Frames, want.Segments)
	}
	if math.Abs(got.Total.X-want.Total.X) > 1e-9 {
		t.Fatalf("restored total X = %v, want %v", got.Total.X, want.Total.X)
	}
}

func TestRestoreRejectsBadPayload(t *testing.T) {
	r := newExtractor(t)
	if err := r.Restore([]byte("not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(bad payload) = %v, want ErrBadSnapshot", err)
	}
}
