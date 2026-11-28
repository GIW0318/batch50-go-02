package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-av-03"
)

func plannerAt(t *testing.T, layout, target string) *impl.SurroundDownmixPlanner {
	t.Helper()
	p := impl.NewSurroundDownmixPlanner()
	if err := p.SetLayout(layout); err != nil {
		t.Fatalf("SetLayout(%q) = %v, want nil", layout, err)
	}
	if err := p.SetTarget(target); err != nil {
		t.Fatalf("SetTarget(%q) = %v, want nil", target, err)
	}
	return p
}

func TestSetLayoutRejectsUnknown(t *testing.T) {
	p := impl.NewSurroundDownmixPlanner()
	for _, bad := range []string{"5.0", "stereo", "", "7.2"} {
		if err := p.SetLayout(bad); !errors.Is(err, impl.ErrUnsupportedLayout) {
			t.Fatalf("SetLayout(%q) = %v, want ErrUnsupportedLayout", bad, err)
		}
	}
	for _, good := range []string{impl.Layout51, impl.Layout71, impl.LayoutMono} {
		if err := p.SetLayout(good); err != nil {
			t.Fatalf("SetLayout(%q) = %v, want nil", good, err)
		}
	}
}

func TestSetTargetRejectsUnknown(t *testing.T) {
	p := impl.NewSurroundDownmixPlanner()
	for _, bad := range []string{"quad", "5.1", "STEREO", ""} {
		if err := p.SetTarget(bad); !errors.Is(err, impl.ErrUnsupportedTarget) {
			t.Fatalf("SetTarget(%q) = %v, want ErrUnsupportedTarget", bad, err)
		}
	}
	if err := p.SetTarget(impl.TargetMono); err != nil {
		t.Fatalf("SetTarget(mono) = %v, want nil", err)
	}
}

func TestDownmixRejectsBlockLengthMismatch(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	if _, err := p.Downmix(make([]float32, 5), 1); !errors.Is(err, impl.ErrBlockLengthMismatch) {
		t.Fatalf("Downmix(short block) = %v, want ErrBlockLengthMismatch", err)
	}
	if _, err := p.Downmix(make([]float32, 13), 2); !errors.Is(err, impl.ErrBlockLengthMismatch) {
		t.Fatalf("Downmix(long block) = %v, want ErrBlockLengthMismatch", err)
	}
}

func TestDownmixRejectsNonPositiveFrames(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	for _, frames := range []int{0, -1, -8} {
		if _, err := p.Downmix(nil, frames); !errors.Is(err, impl.ErrFrameRange) {
			t.Fatalf("Downmix(frames=%d) = %v, want ErrFrameRange", frames, err)
		}
	}
}

func TestDownmixMonoIdentity(t *testing.T) {
	p := plannerAt(t, impl.LayoutMono, impl.TargetMono)
	block := []float32{0.5, -0.25, 0.125}
	out, err := p.Downmix(block, 3)
	if err != nil {
		t.Fatalf("Downmix(mono) = %v, want nil", err)
	}
	if len(out) != 3 {
		t.Fatalf("Downmix(mono) returned %d samples, want 3", len(out))
	}
	for i := range block {
		if out[i] != block[i] {
			t.Fatalf("Downmix(mono)[%d] = %v, want %v", i, out[i], block[i])
		}
	}
}

func TestDownmixFrontChannelsMapToMatchingSide(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	block := []float32{
		0.5, 0, 0, 0, 0, 0,
		-0.25, 0, 0, 0, 0, 0,
	}
	out, err := p.Downmix(block, 2)
	if err != nil {
		t.Fatalf("Downmix = %v, want nil", err)
	}
	want := []float32{0.5, 0, -0.25, 0}
	if len(out) != len(want) {
		t.Fatalf("Downmix returned %d samples, want %d", len(out), len(want))
	}
	for i := range want {
		if math.Abs(float64(out[i]-want[i])) > 1e-6 {
			t.Fatalf("Downmix[%d] = %v, want %v", i, out[i], want[i])
		}
	}
}

func TestDownmixSilencePeaksAtZero(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	out, err := p.Downmix(make([]float32, 24), 4)
	if err != nil {
		t.Fatalf("Downmix(silence) = %v, want nil", err)
	}
	if len(out) != 8 {
		t.Fatalf("Downmix(silence) returned %d samples, want 8", len(out))
	}
	for i, v := range out {
		if v != 0 {
			t.Fatalf("Downmix(silence)[%d] = %v, want 0", i, v)
		}
	}
	if peak := p.Peak(); peak != 0 {
		t.Fatalf("Peak() = %v, want 0", peak)
	}
}

func TestPeakTracksLargestAbsoluteSample(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	block := []float32{
		0.75, 0, 0, 0, 0, 0,
		-0.5, 0, 0, 0, 0, 0,
	}
	if _, err := p.Downmix(block, 2); err != nil {
		t.Fatalf("Downmix = %v, want nil", err)
	}
	if peak := p.Peak(); math.Abs(peak-0.75) > 1e-6 {
		t.Fatalf("Peak() = %v, want 0.75", peak)
	}
}

func TestSetCoefficientsRejectsInvalid(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	cases := []struct {
		ch    string
		gains []float64
	}{
		{"L", []float64{0.5}},
		{"X", []float64{0.5, 0.5}},
		{"L", []float64{math.NaN(), 0}},
		{"L", []float64{5, 0}},
	}
	for _, c := range cases {
		if err := p.SetCoefficients(c.ch, c.gains); !errors.Is(err, impl.ErrBadCoefficients) {
			t.Fatalf("SetCoefficients(%q, %v) = %v, want ErrBadCoefficients", c.ch, c.gains, err)
		}
	}
	if err := p.SetCoefficients("L", []float64{1, 0}); err != nil {
		t.Fatalf("SetCoefficients(valid) = %v, want nil", err)
	}
}

func TestSetCoefficientsAppliesToDownmix(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	if err := p.SetCoefficients("L", []float64{0.25, 0.125}); err != nil {
		t.Fatalf("SetCoefficients = %v, want nil", err)
	}
	out, err := p.Downmix([]float32{1, 0, 0, 0, 0, 0}, 1)
	if err != nil {
		t.Fatalf("Downmix = %v, want nil", err)
	}
	want := []float32{0.25, 0.125}
	for i := range want {
		if math.Abs(float64(out[i]-want[i])) > 1e-6 {
			t.Fatalf("Downmix[%d] = %v, want %v", i, out[i], want[i])
		}
	}
}

func TestSetHeadroomRejectsOutOfRange(t *testing.T) {
	p := impl.NewSurroundDownmixPlanner()
	for _, bad := range []float64{-61, 1, 12} {
		if err := p.SetHeadroom(bad); !errors.Is(err, impl.ErrHeadroomRange) {
			t.Fatalf("SetHeadroom(%v) = %v, want ErrHeadroomRange", bad, err)
		}
	}
	if err := p.SetHeadroom(-6); err != nil {
		t.Fatalf("SetHeadroom(-6) = %v, want nil", err)
	}
}

func TestExplainReportsMatrixShape(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	m, err := p.Explain()
	if err != nil {
		t.Fatalf("Explain() = %v, want nil", err)
	}
	wantSources := []string{"L", "R", "C", "LFE", "Ls", "Rs"}
	if len(m.Sources) != len(wantSources) {
		t.Fatalf("Explain() has %d sources, want %d", len(m.Sources), len(wantSources))
	}
	for i := range wantSources {
		if m.Sources[i] != wantSources[i] {
			t.Fatalf("Sources[%d] = %q, want %q", i, m.Sources[i], wantSources[i])
		}
	}
	if len(m.Targets) != 2 || m.Targets[0] != "L" || m.Targets[1] != "R" {
		t.Fatalf("Explain() targets = %v, want [L R]", m.Targets)
	}
	if len(m.Gains) != len(wantSources) {
		t.Fatalf("Explain() has %d gain rows, want %d", len(m.Gains), len(wantSources))
	}
	for i, row := range m.Gains {
		if len(row) != 2 {
			t.Fatalf("Gains[%d] has %d columns, want 2", i, len(row))
		}
	}
}

func TestResetRestoresDefaultMatrix(t *testing.T) {
	p := impl.NewSurroundDownmixPlanner()
	if err := p.SetLayout(impl.Layout71); err != nil {
		t.Fatalf("SetLayout(7.1) = %v, want nil", err)
	}
	if err := p.SetTarget(impl.TargetMono); err != nil {
		t.Fatalf("SetTarget(mono) = %v, want nil", err)
	}
	if err := p.SetCoefficients("C", []float64{0.5}); err != nil {
		t.Fatalf("SetCoefficients = %v, want nil", err)
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("Reset() = %v, want nil", err)
	}
	m, err := p.Explain()
	if err != nil {
		t.Fatalf("Explain() after Reset = %v, want nil", err)
	}
	if len(m.Sources) != 6 || len(m.Targets) != 2 {
		t.Fatalf("after Reset matrix is %dx%d, want 6x2", len(m.Sources), len(m.Targets))
	}
}

func TestSnapshotRestoreKeepsConfiguration(t *testing.T) {
	p := plannerAt(t, impl.Layout71, impl.TargetMono)
	if err := p.SetCoefficients("C", []float64{0.5}); err != nil {
		t.Fatalf("SetCoefficients = %v, want nil", err)
	}
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v, want nil", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot() returned no bytes")
	}
	restored := impl.NewSurroundDownmixPlanner()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore() = %v, want nil", err)
	}
	m, err := restored.Explain()
	if err != nil {
		t.Fatalf("Explain() after Restore = %v, want nil", err)
	}
	if len(m.Sources) != 8 || len(m.Targets) != 1 {
		t.Fatalf("restored matrix is %dx%d, want 8x1", len(m.Sources), len(m.Targets))
	}
	if math.Abs(m.Gains[2][0]-0.5) > 1e-6 {
		t.Fatalf("restored C gain = %v, want 0.5", m.Gains[2][0])
	}
	out, err := restored.Downmix(make([]float32, 8), 1)
	if err != nil {
		t.Fatalf("Downmix after Restore = %v, want nil", err)
	}
	if len(out) != 1 {
		t.Fatalf("Downmix after Restore returned %d samples, want 1", len(out))
	}
}

func TestConcurrentDownmixAndCoefficientUpdate(t *testing.T) {
	p := plannerAt(t, impl.Layout51, impl.TargetStereo)
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				out, err := p.Downmix(make([]float32, 6), 1)
				if err != nil {
					failures <- err
					return
				}
				if len(out) != 2 {
					failures <- errShortOutput
					return
				}
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			gain := 0.1 * float64(idx+1)
			for j := 0; j < 50; j++ {
				if err := p.SetCoefficients("L", []float64{gain, -gain}); err != nil {
					failures <- err
					return
				}
				if err := p.SetHeadroom(-6); err != nil {
					failures <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent downmix: %v", err)
	}
}

var errShortOutput = errors.New("downmix returned wrong sample count")
