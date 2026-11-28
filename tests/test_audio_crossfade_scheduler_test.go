package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch50-go-game-av2-02"
)

func fadeConfig() impl.CrossfadeConfig {
	return impl.CrossfadeConfig{
		MinOverlapSamples:     100,
		DefaultOverlapSamples: 200,
		MaxOverlapSamples:     1000,
	}
}

func mustScheduler(t *testing.T, cfg impl.CrossfadeConfig) *impl.AudioCrossfadeScheduler {
	t.Helper()
	s, err := impl.NewAudioCrossfadeScheduler(cfg)
	if err != nil {
		t.Fatalf("NewAudioCrossfadeScheduler error = %v, want nil", err)
	}
	if s == nil {
		t.Fatal("NewAudioCrossfadeScheduler returned nil scheduler")
	}
	return s
}

func registerClip(t *testing.T, s *impl.AudioCrossfadeScheduler, id string, length int) {
	t.Helper()
	if err := s.RegisterClip(impl.Clip{ID: id, SampleRate: 48000, LengthSamples: length}); err != nil {
		t.Fatalf("RegisterClip(%s) error = %v", id, err)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	cases := []impl.CrossfadeConfig{
		{MinOverlapSamples: 0, DefaultOverlapSamples: 200, MaxOverlapSamples: 1000},
		{MinOverlapSamples: 100, DefaultOverlapSamples: 50, MaxOverlapSamples: 1000},
		{MinOverlapSamples: 100, DefaultOverlapSamples: 1200, MaxOverlapSamples: 1000},
		{MinOverlapSamples: 100, DefaultOverlapSamples: 200, MaxOverlapSamples: 0},
	}
	for i, cfg := range cases {
		if _, err := impl.NewAudioCrossfadeScheduler(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
}

func TestRegisterClipRejectsInvalidAndDuplicate(t *testing.T) {
	s := mustScheduler(t, fadeConfig())

	if err := s.RegisterClip(impl.Clip{ID: "", SampleRate: 48000, LengthSamples: 4800}); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("blank clip id error = %v, want ErrInvalidClip", err)
	}
	if err := s.RegisterClip(impl.Clip{ID: "a", SampleRate: 0, LengthSamples: 4800}); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("zero sample rate error = %v, want ErrInvalidClip", err)
	}
	if err := s.RegisterClip(impl.Clip{ID: "a", SampleRate: 48000, LengthSamples: 0}); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("zero length error = %v, want ErrInvalidClip", err)
	}

	registerClip(t, s, "a", 480000)
	if err := s.RegisterClip(impl.Clip{ID: "a", SampleRate: 44100, LengthSamples: 480000}); !errors.Is(err, impl.ErrDuplicateClip) {
		t.Fatalf("duplicate clip error = %v, want ErrDuplicateClip", err)
	}
}

func TestSetOverlapRejectsOutOfRange(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	if err := s.SetOverlap("a", "b", 50); !errors.Is(err, impl.ErrOverlapOutOfRange) {
		t.Fatalf("below minimum overlap error = %v, want ErrOverlapOutOfRange", err)
	}
	if err := s.SetOverlap("a", "b", 2000); !errors.Is(err, impl.ErrOverlapOutOfRange) {
		t.Fatalf("above maximum overlap error = %v, want ErrOverlapOutOfRange", err)
	}
}

func TestSetOverlapAppliesToNextSchedule(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	if err := s.SetOverlap("a", "b", 500); err != nil {
		t.Fatalf("SetOverlap(500) error = %v", err)
	}
	fade, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}
	if fade.OverlapSamples != 500 {
		t.Fatalf("overlap = %d, want 500", fade.OverlapSamples)
	}
	if fade.EndSample != 500 {
		t.Fatalf("end sample = %d, want 500", fade.EndSample)
	}
}

func TestScheduleRejectsSameClip(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)

	if _, err := s.Schedule("a", "a", 0); !errors.Is(err, impl.ErrSameClip) {
		t.Fatalf("same clip error = %v, want ErrSameClip", err)
	}
}

func TestScheduleRejectsUnknownClip(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)

	if _, err := s.Schedule("a", "ghost", 0); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("unknown target clip error = %v, want ErrInvalidClip", err)
	}
	if _, err := s.Schedule("ghost", "a", 0); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("unknown source clip error = %v, want ErrInvalidClip", err)
	}
}

func TestScheduleRejectsNegativePosition(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	if _, err := s.Schedule("a", "b", -1); !errors.Is(err, impl.ErrNegativePosition) {
		t.Fatalf("negative position error = %v, want ErrNegativePosition", err)
	}
}

func TestScheduleBuildsFadeWindow(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	fade, err := s.Schedule("a", "b", 1000)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}
	if fade.ID == "" {
		t.Fatal("Schedule returned an empty fade id")
	}
	if fade.From != "a" || fade.To != "b" {
		t.Fatalf("fade clips = %s->%s, want a->b", fade.From, fade.To)
	}
	if fade.StartSample != 1000 || fade.EndSample != 1200 {
		t.Fatalf("fade window = %d..%d, want 1000..1200", fade.StartSample, fade.EndSample)
	}
	if fade.OverlapSamples != 200 {
		t.Fatalf("overlap = %d, want default 200", fade.OverlapSamples)
	}
}

func TestScheduleIsIdempotent(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	first, err := s.Schedule("a", "b", 500)
	if err != nil {
		t.Fatalf("first Schedule error = %v", err)
	}
	second, err := s.Schedule("a", "b", 500)
	if err != nil {
		t.Fatalf("second Schedule error = %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("repeat Schedule ids = %q/%q, want identical", first.ID, second.ID)
	}
	if got := len(s.Fades()); got != 1 {
		t.Fatalf("fade count = %d, want 1 after repeat", got)
	}
}

func TestScheduleRejectsConflictAndKeepsPlan(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	kept, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("first Schedule error = %v", err)
	}
	if _, err := s.Schedule("b", "a", 100); !errors.Is(err, impl.ErrFadeConflict) {
		t.Fatalf("overlapping Schedule error = %v, want ErrFadeConflict", err)
	}
	fades := s.Fades()
	if len(fades) != 1 {
		t.Fatalf("fade count = %d, want 1 after rejection", len(fades))
	}
	if fades[0].ID != kept.ID || fades[0].StartSample != 0 || fades[0].EndSample != 200 {
		t.Fatalf("kept fade mutated: %+v", fades[0])
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate after rejection error = %v, want nil", err)
	}
}

func TestGainAtKeepsUnitPower(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)
	fade, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}

	positions := []float64{0.25, 0.5, 0.75}
	previousOut := math.Inf(1)
	for _, pos := range positions {
		gain, err := s.GainAt(fade.ID, pos)
		if err != nil {
			t.Fatalf("GainAt(%.2f) error = %v", pos, err)
		}
		power := gain.Out*gain.Out + gain.In*gain.In
		if math.Abs(power-1) > 1e-9 {
			t.Fatalf("GainAt(%.2f) power = %.12f, want 1", pos, power)
		}
		if gain.Out >= previousOut {
			t.Fatalf("GainAt(%.2f) out = %.6f, want below previous %.6f", pos, gain.Out, previousOut)
		}
		previousOut = gain.Out
	}
}

func TestGainAtRejectsOutOfRangePosition(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)
	fade, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}

	if _, err := s.GainAt(fade.ID, -0.1); !errors.Is(err, impl.ErrPositionOutOfRange) {
		t.Fatalf("negative position error = %v, want ErrPositionOutOfRange", err)
	}
	if _, err := s.GainAt(fade.ID, 1.2); !errors.Is(err, impl.ErrPositionOutOfRange) {
		t.Fatalf("position above one error = %v, want ErrPositionOutOfRange", err)
	}
}

func TestSpliceTruncatesAtClipBoundary(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 100)

	fade, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}
	result, err := s.Splice(fade.ID)
	if err != nil {
		t.Fatalf("Splice error = %v", err)
	}
	if result.FadeID != fade.ID {
		t.Fatalf("splice fade id = %q, want %q", result.FadeID, fade.ID)
	}
	if result.CrossStart != 0 || result.CrossEnd != 100 {
		t.Fatalf("cross window = %d..%d, want 0..100", result.CrossStart, result.CrossEnd)
	}
	if !result.Truncated {
		t.Fatal("Truncated = false, want true for a short target clip")
	}
	if result.TailSamples != 100 {
		t.Fatalf("tail samples = %d, want 100", result.TailSamples)
	}
}

func TestCancelRemovesFadeFromStats(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)

	first, err := s.Schedule("a", "b", 0)
	if err != nil {
		t.Fatalf("first Schedule error = %v", err)
	}
	if _, err := s.Schedule("a", "b", 1000); err != nil {
		t.Fatalf("second Schedule error = %v", err)
	}

	if err := s.Cancel(first.ID); err != nil {
		t.Fatalf("Cancel error = %v", err)
	}
	stats := s.Stats()
	if stats.Fades != 1 || stats.ActiveFades != 1 {
		t.Fatalf("stats after cancel = %+v, want 1 fade and 1 active", stats)
	}
	if len(s.Fades()) != 1 {
		t.Fatalf("fade list length = %d, want 1", len(s.Fades()))
	}
	if err := s.Cancel(first.ID); err != nil {
		t.Fatalf("repeat Cancel error = %v, want nil", err)
	}
	if err := s.Cancel("fade-missing"); !errors.Is(err, impl.ErrFadeNotFound) {
		t.Fatalf("unknown Cancel error = %v, want ErrFadeNotFound", err)
	}
}

func TestSnapshotRestoreKeepsFades(t *testing.T) {
	s := mustScheduler(t, fadeConfig())
	registerClip(t, s, "a", 480000)
	registerClip(t, s, "b", 480000)
	fade, err := s.Schedule("a", "b", 700)
	if err != nil {
		t.Fatalf("Schedule error = %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := mustScheduler(t, fadeConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore(valid) error = %v", err)
	}
	fades := restored.Fades()
	if len(fades) != 1 {
		t.Fatalf("restored fade count = %d, want 1", len(fades))
	}
	if fades[0].ID != fade.ID || fades[0].StartSample != 700 || fades[0].EndSample != 900 {
		t.Fatalf("restored fade = %+v, want window 700..900", fades[0])
	}

	if err := restored.Restore([]byte(`[1,2`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
	if got := len(restored.Fades()); got != 1 {
		t.Fatalf("corrupt Restore changed fade count to %d, want 1", got)
	}
}
