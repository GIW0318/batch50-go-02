package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-av-05"
)

func texturedLuma(w, h int, phase int) []byte {
	luma := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			luma[y*w+x] = byte((x*13 + y*7 + phase*29) % 256)
		}
	}
	return luma
}

func flatLuma(w, h int, value byte) []byte {
	luma := make([]byte, w*h)
	for i := range luma {
		luma[i] = value
	}
	return luma
}

func aggregatorAt(t *testing.T, w, h int) *impl.VideoQualityAggregator {
	t.Helper()
	v := impl.NewVideoQualityAggregator()
	if err := v.SetFrameSize(w, h); err != nil {
		t.Fatalf("SetFrameSize(%d, %d) = %v, want nil", w, h, err)
	}
	return v
}

func addFrame(t *testing.T, v *impl.VideoQualityAggregator, index int, pts int64, luma []byte) {
	t.Helper()
	if err := v.AddFrame(index, pts, luma, false); err != nil {
		t.Fatalf("AddFrame(index=%d) = %v, want nil", index, err)
	}
}

func TestSetFrameSizeRejectsInvalid(t *testing.T) {
	v := impl.NewVideoQualityAggregator()
	cases := [][2]int{{0, 16}, {16, 0}, {4, 4}, {4097, 8}, {8, 4097}}
	for _, c := range cases {
		if err := v.SetFrameSize(c[0], c[1]); !errors.Is(err, impl.ErrInvalidFrameSize) {
			t.Fatalf("SetFrameSize(%d, %d) = %v, want ErrInvalidFrameSize", c[0], c[1], err)
		}
	}
	if err := v.SetFrameSize(16, 16); err != nil {
		t.Fatalf("SetFrameSize(16, 16) = %v, want nil", err)
	}
}

func TestAddFrameRejectsLumaLengthMismatch(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	if err := v.AddFrame(0, 0, make([]byte, 255), false); !errors.Is(err, impl.ErrFrameSizeMismatch) {
		t.Fatalf("AddFrame(short luma) = %v, want ErrFrameSizeMismatch", err)
	}
	if err := v.AddFrame(0, 0, make([]byte, 257), false); !errors.Is(err, impl.ErrFrameSizeMismatch) {
		t.Fatalf("AddFrame(long luma) = %v, want ErrFrameSizeMismatch", err)
	}
}

func TestAddFrameRejectsNonIncreasingIndex(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	addFrame(t, v, 5, 100, flatLuma(16, 16, 40))
	if err := v.AddFrame(5, 200, flatLuma(16, 16, 60), false); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("AddFrame(duplicate index) = %v, want ErrFrameOrder", err)
	}
	if err := v.AddFrame(3, 300, flatLuma(16, 16, 80), false); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("AddFrame(decreasing index) = %v, want ErrFrameOrder", err)
	}
}

func TestAddFrameRejectsDecreasingPTS(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	addFrame(t, v, 0, 100, flatLuma(16, 16, 40))
	if err := v.AddFrame(1, 50, flatLuma(16, 16, 60), false); !errors.Is(err, impl.ErrPTSOrder) {
		t.Fatalf("AddFrame(decreasing pts) = %v, want ErrPTSOrder", err)
	}
	if err := v.AddFrame(1, 100, flatLuma(16, 16, 60), false); !errors.Is(err, impl.ErrPTSOrder) {
		t.Fatalf("AddFrame(equal pts) = %v, want ErrPTSOrder", err)
	}
}

func TestAddFrameEnforcesWindowLimit(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	for i := 0; i < impl.MaxFrames; i++ {
		addFrame(t, v, i, int64(i*40), flatLuma(16, 16, byte(i%200)))
	}
	err := v.AddFrame(impl.MaxFrames, int64(impl.MaxFrames*40), flatLuma(16, 16, 8), false)
	if !errors.Is(err, impl.ErrFrameLimit) {
		t.Fatalf("AddFrame past window = %v, want ErrFrameLimit", err)
	}
}

func TestMetricsRejectUnknownIndex(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	addFrame(t, v, 0, 0, texturedLuma(16, 16, 1))
	if _, err := v.Blockiness(99); !errors.Is(err, impl.ErrFrameNotFound) {
		t.Fatalf("Blockiness(99) = %v, want ErrFrameNotFound", err)
	}
	if _, err := v.Blur(99); !errors.Is(err, impl.ErrFrameNotFound) {
		t.Fatalf("Blur(99) = %v, want ErrFrameNotFound", err)
	}
}

func TestMetricsStayInUnitRange(t *testing.T) {
	v := aggregatorAt(t, 32, 32)
	addFrame(t, v, 0, 0, texturedLuma(32, 32, 3))
	blockiness, err := v.Blockiness(0)
	if err != nil {
		t.Fatalf("Blockiness(0) = %v, want nil", err)
	}
	if blockiness < 0 || blockiness > 1 {
		t.Fatalf("Blockiness(0) = %v, want within 0..1", blockiness)
	}
	blur, err := v.Blur(0)
	if err != nil {
		t.Fatalf("Blur(0) = %v, want nil", err)
	}
	if blur < 0 || blur > 1 {
		t.Fatalf("Blur(0) = %v, want within 0..1", blur)
	}
}

func TestFreezeRatioForStaticSequence(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	frame := flatLuma(16, 16, 90)
	addFrame(t, v, 0, 0, frame)
	addFrame(t, v, 1, 40, frame)
	addFrame(t, v, 2, 80, frame)
	if got := v.FreezeRatio(); math.Abs(got-1.0) > 1e-6 {
		t.Fatalf("FreezeRatio() = %v, want 1.0", got)
	}
}

func TestBlackRatioCountsDarkFrames(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	dark := flatLuma(16, 16, 0)
	bright := flatLuma(16, 16, 200)
	addFrame(t, v, 0, 0, dark)
	addFrame(t, v, 1, 40, dark)
	addFrame(t, v, 2, 80, bright)
	addFrame(t, v, 3, 120, bright)
	if got := v.BlackRatio(); math.Abs(got-0.5) > 1e-6 {
		t.Fatalf("BlackRatio() = %v, want 0.5", got)
	}
}

func TestPoolRejectsUnknownMethod(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	addFrame(t, v, 0, 0, texturedLuma(16, 16, 2))
	if _, err := v.Pool("median"); !errors.Is(err, impl.ErrUnsupportedPool) {
		t.Fatalf("Pool(median) = %v, want ErrUnsupportedPool", err)
	}
	if _, err := v.Pool("mean"); err != nil {
		t.Fatalf("Pool(mean) = %v, want nil", err)
	}
}

func TestScoreMatchesWeightedMetrics(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	weights := impl.Weights{Blockiness: 0.4, Blur: 0.3, Freeze: 0.2, Black: 0.1}
	if err := v.SetWeights(weights); err != nil {
		t.Fatalf("SetWeights = %v, want nil", err)
	}
	addFrame(t, v, 0, 0, texturedLuma(16, 16, 1))
	addFrame(t, v, 1, 40, texturedLuma(16, 16, 2))
	addFrame(t, v, 2, 80, texturedLuma(16, 16, 3))
	var sumBlock, sumBlur float64
	for i := 0; i < 3; i++ {
		b, err := v.Blockiness(i)
		if err != nil {
			t.Fatalf("Blockiness(%d) = %v, want nil", i, err)
		}
		bl, err := v.Blur(i)
		if err != nil {
			t.Fatalf("Blur(%d) = %v, want nil", i, err)
		}
		sumBlock += b
		sumBlur += bl
	}
	meanBlock := sumBlock / 3
	meanBlur := sumBlur / 3
	want := weights.Blockiness*meanBlock +
		weights.Blur*(1-meanBlur) +
		weights.Freeze*(1-v.FreezeRatio()) +
		weights.Black*(1-v.BlackRatio())
	want = math.Round(want*10000) / 10000
	got, err := v.Score()
	if err != nil {
		t.Fatalf("Score() = %v, want nil", err)
	}
	if math.Abs(got-want) > 1e-5 {
		t.Fatalf("Score() = %v, want %v", got, want)
	}
}

func TestGradeThresholds(t *testing.T) {
	v := impl.NewVideoQualityAggregator()
	cases := []struct {
		score float64
		want  string
	}{
		{0.95, "A"},
		{0.9, "A"},
		{0.8, "B"},
		{0.6, "C"},
		{0.4, "D"},
		{0.39, "F"},
	}
	for _, c := range cases {
		if got := v.Grade(c.score); got != c.want {
			t.Fatalf("Grade(%v) = %q, want %q", c.score, got, c.want)
		}
	}
}

func TestSetWeightsRejectsInvalid(t *testing.T) {
	v := impl.NewVideoQualityAggregator()
	cases := []impl.Weights{
		{Blockiness: -0.1, Blur: 0.3, Freeze: 0.2, Black: 0.1},
		{Blockiness: 0, Blur: 0, Freeze: 0, Black: 0},
		{Blockiness: 1.5, Blur: 0, Freeze: 0, Black: 0},
		{Blockiness: 0, Blur: 0, Freeze: 0, Black: math.Inf(1)},
	}
	for _, w := range cases {
		if err := v.SetWeights(w); !errors.Is(err, impl.ErrBadWeights) {
			t.Fatalf("SetWeights(%+v) = %v, want ErrBadWeights", w, err)
		}
	}
	if err := v.SetWeights(impl.Weights{Blockiness: 0.5, Blur: 0.5}); err != nil {
		t.Fatalf("SetWeights(valid) = %v, want nil", err)
	}
}

func TestSnapshotRestoreKeepsFrames(t *testing.T) {
	v := aggregatorAt(t, 16, 16)
	addFrame(t, v, 0, 0, texturedLuma(16, 16, 1))
	addFrame(t, v, 1, 40, texturedLuma(16, 16, 2))
	blockiness, err := v.Blockiness(0)
	if err != nil {
		t.Fatalf("Blockiness(0) = %v, want nil", err)
	}
	freeze := v.FreezeRatio()
	snap, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v, want nil", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot() returned no bytes")
	}
	restored := impl.NewVideoQualityAggregator()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore() = %v, want nil", err)
	}
	gotBlock, err := restored.Blockiness(0)
	if err != nil {
		t.Fatalf("restored Blockiness(0) = %v, want nil", err)
	}
	if math.Abs(gotBlock-blockiness) > 1e-9 {
		t.Fatalf("restored Blockiness(0) = %v, want %v", gotBlock, blockiness)
	}
	if math.Abs(restored.FreezeRatio()-freeze) > 1e-9 {
		t.Fatalf("restored FreezeRatio() = %v, want %v", restored.FreezeRatio(), freeze)
	}
}

func TestConcurrentScoringReadsAreConsistent(t *testing.T) {
	v := aggregatorAt(t, 32, 32)
	addFrame(t, v, 0, 0, texturedLuma(32, 32, 1))
	addFrame(t, v, 1, 40, texturedLuma(32, 32, 2))
	baseline, err := v.Score()
	if err != nil {
		t.Fatalf("Score() = %v, want nil", err)
	}
	blockiness, err := v.Blockiness(0)
	if err != nil {
		t.Fatalf("Blockiness(0) = %v, want nil", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				score, err := v.Score()
				if err != nil {
					t.Errorf("concurrent Score() = %v, want nil", err)
					return
				}
				if math.Abs(score-baseline) > 1e-9 {
					t.Errorf("concurrent Score() = %v, want %v", score, baseline)
					return
				}
				b, err := v.Blockiness(0)
				if err != nil || math.Abs(b-blockiness) > 1e-9 {
					t.Errorf("concurrent Blockiness(0) = %v, %v; want %v", b, err, blockiness)
					return
				}
			}
		}()
	}
	wg.Wait()
}
