package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-av-01"
)

func arbiterAt(t *testing.T, rate string) *impl.SmpteTimecodeArbiter {
	t.Helper()
	a := impl.NewSmpteTimecodeArbiter()
	if err := a.SetRate(rate); err != nil {
		t.Fatalf("SetRate(%q) = %v, want nil", rate, err)
	}
	return a
}

func TestValidateAcceptsWellFormedTimecode(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	for _, tc := range []string{"00:00:00:00", "00:00:00:24", "23:59:59:24", "09:15:30:12"} {
		if err := a.Validate(tc); err != nil {
			t.Fatalf("Validate(%q) = %v, want nil", tc, err)
		}
	}
}

func TestValidateRejectsOutOfRangeFields(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	for _, tc := range []string{"00:60:00:00", "00:00:60:00", "24:00:00:00", "00:00:00:25", "00:00:00", "aa:00:00:00"} {
		if err := a.Validate(tc); !errors.Is(err, impl.ErrInvalidTimecode) {
			t.Fatalf("Validate(%q) = %v, want ErrInvalidTimecode", tc, err)
		}
	}
}

func TestSetRateRejectsUnknownLabel(t *testing.T) {
	a := impl.NewSmpteTimecodeArbiter()
	for _, bad := range []string{"23.98", "29.97df2", "", "60", "PAL"} {
		if err := a.SetRate(bad); !errors.Is(err, impl.ErrUnsupportedRate) {
			t.Fatalf("SetRate(%q) = %v, want ErrUnsupportedRate", bad, err)
		}
	}
	if err := a.SetRate(impl.Rate23976); err != nil {
		t.Fatalf("SetRate(%q) = %v, want nil", impl.Rate23976, err)
	}
}

func TestToFramesUsesNominalFramesPerSecond(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	n, err := a.ToFrames("00:00:01:00")
	if err != nil || n != 25 {
		t.Fatalf("ToFrames(00:00:01:00) at 25 = %d, %v; want 25, nil", n, err)
	}
	n, err = a.ToFrames("01:00:00:00")
	if err != nil || n != 90000 {
		t.Fatalf("ToFrames(01:00:00:00) at 25 = %d, %v; want 90000, nil", n, err)
	}
	b := arbiterAt(t, impl.Rate23976)
	n, err = b.ToFrames("00:00:10:00")
	if err != nil || n != 240 {
		t.Fatalf("ToFrames(00:00:10:00) at 23.976 = %d, %v; want 240, nil", n, err)
	}
}

func TestToFramesDropFrameSkipsTwoLabels(t *testing.T) {
	a := arbiterAt(t, impl.Rate2997DF)
	n, err := a.ToFrames("00:01:00:02")
	if err != nil {
		t.Fatalf("ToFrames(00:01:00:02) = %v, want nil", err)
	}
	if n != 1800 {
		t.Fatalf("ToFrames(00:01:00:02) = %d, want 1800", n)
	}
	for _, tc := range []string{"00:01:00:00", "00:01:00:01"} {
		if err := a.Validate(tc); !errors.Is(err, impl.ErrInvalidTimecode) {
			t.Fatalf("Validate(%q) = %v, want ErrInvalidTimecode", tc, err)
		}
	}
}

func TestFromFramesInverseOfDropFrame(t *testing.T) {
	a := arbiterAt(t, impl.Rate2997DF)
	tc, err := a.FromFrames(1800)
	if err != nil {
		t.Fatalf("FromFrames(1800) = %v, want nil", err)
	}
	if tc != "00:01:00:02" {
		t.Fatalf("FromFrames(1800) = %q, want %q", tc, "00:01:00:02")
	}
	tc, err = a.FromFrames(3600)
	if err != nil {
		t.Fatalf("FromFrames(3600) = %v, want nil", err)
	}
	if tc != "00:02:00:04" {
		t.Fatalf("FromFrames(3600) = %q, want %q", tc, "00:02:00:04")
	}
}

func TestAddWrapsAcrossMidnight(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	tc, err := a.Add("23:59:59:24", 1)
	if err != nil {
		t.Fatalf("Add forward = %v, want nil", err)
	}
	if tc != "00:00:00:00" {
		t.Fatalf("Add(23:59:59:24, 1) = %q, want %q", tc, "00:00:00:00")
	}
	tc, err = a.Add("00:00:00:00", -1)
	if err != nil {
		t.Fatalf("Add backward = %v, want nil", err)
	}
	if tc != "23:59:59:24" {
		t.Fatalf("Add(00:00:00:00, -1) = %q, want %q", tc, "23:59:59:24")
	}
}

func TestAddLargeOffsetStaysWithinDay(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	cases := []struct {
		base   string
		offset int64
		want   string
	}{
		{"12:00:00:00", 90000, "12:00:00:00"},
		{"00:00:00:00", 90001, "00:00:00:01"},
		{"00:00:00:00", -90000, "00:00:00:00"},
	}
	for _, c := range cases {
		tc, err := a.Add(c.base, c.offset)
		if err != nil {
			t.Fatalf("Add(%q, %d) = %v, want nil", c.base, c.offset, err)
		}
		if tc != c.want {
			t.Fatalf("Add(%q, %d) = %q, want %q", c.base, c.offset, tc, c.want)
		}
	}
}

func TestDurationForwardAndWrap(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	if err := a.SetWrap(false); err != nil {
		t.Fatalf("SetWrap(false) = %v, want nil", err)
	}
	d, err := a.Duration("00:00:00:00", "00:00:01:00")
	if err != nil || d != 25 {
		t.Fatalf("Duration forward = %d, %v; want 25, nil", d, err)
	}
	if _, err := a.Duration("00:00:01:00", "00:00:00:00"); !errors.Is(err, impl.ErrBackwardRange) {
		t.Fatalf("backward Duration = %v, want ErrBackwardRange", err)
	}
	if err := a.SetWrap(true); err != nil {
		t.Fatalf("SetWrap(true) = %v, want nil", err)
	}
	d, err = a.Duration("23:59:59:00", "00:00:01:00")
	if err != nil || d != 50 {
		t.Fatalf("wrapped Duration = %d, %v; want 50, nil", d, err)
	}
}

func TestCompareOrdersByFrameCount(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	cases := []struct {
		left  string
		right string
		want  int
	}{
		{"00:00:00:00", "00:00:00:24", -1},
		{"00:00:01:00", "00:00:00:24", 1},
		{"00:00:05:00", "00:00:05:00", 0},
	}
	for _, c := range cases {
		got, err := a.Compare(c.left, c.right)
		if err != nil {
			t.Fatalf("Compare(%q, %q) = %v, want nil", c.left, c.right, err)
		}
		if got != c.want {
			t.Fatalf("Compare(%q, %q) = %d, want %d", c.left, c.right, got, c.want)
		}
	}
}

func TestNormalizePadsFields(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	cases := []struct {
		in   string
		want string
	}{
		{" 1:2:3:4 ", "01:02:03:04"},
		{"00:00:00:24", "00:00:00:24"},
		{"9:15:30:7", "09:15:30:07"},
	}
	for _, c := range cases {
		got, err := a.Normalize(c.in)
		if err != nil {
			t.Fatalf("Normalize(%q) = %v, want nil", c.in, err)
		}
		if got != c.want {
			t.Fatalf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if _, err := a.Normalize("00:00:00"); !errors.Is(err, impl.ErrInvalidTimecode) {
		t.Fatalf("Normalize(00:00:00) = %v, want ErrInvalidTimecode", err)
	}
}

func TestFromFramesRejectsOutOfRange(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	if _, err := a.FromFrames(-1); !errors.Is(err, impl.ErrFrameRange) {
		t.Fatalf("FromFrames(-1) = %v, want ErrFrameRange", err)
	}
	if _, err := a.FromFrames(90000); !errors.Is(err, impl.ErrFrameRange) {
		t.Fatalf("FromFrames(90000) = %v, want ErrFrameRange", err)
	}
	tc, err := a.FromFrames(89999)
	if err != nil {
		t.Fatalf("FromFrames(89999) = %v, want nil", err)
	}
	if tc != "23:59:59:24" {
		t.Fatalf("FromFrames(89999) = %q, want %q", tc, "23:59:59:24")
	}
}

func TestSnapshotRestoreKeepsSettings(t *testing.T) {
	df := arbiterAt(t, impl.Rate2997DF)
	if err := df.SetWrap(true); err != nil {
		t.Fatalf("SetWrap(true) = %v, want nil", err)
	}
	snap, err := df.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v, want nil", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot() returned no bytes")
	}
	restored := impl.NewSmpteTimecodeArbiter()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore() = %v, want nil", err)
	}
	n, err := restored.ToFrames("00:01:00:02")
	if err != nil || n != 1800 {
		t.Fatalf("restored ToFrames = %d, %v; want 1800, nil", n, err)
	}

	pal := arbiterAt(t, impl.Rate25)
	if err := pal.SetWrap(true); err != nil {
		t.Fatalf("SetWrap(true) = %v, want nil", err)
	}
	palSnap, err := pal.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() = %v, want nil", err)
	}
	palRestored := impl.NewSmpteTimecodeArbiter()
	if err := palRestored.Restore(palSnap); err != nil {
		t.Fatalf("Restore() = %v, want nil", err)
	}
	d, err := palRestored.Duration("00:00:01:00", "00:00:00:00")
	if err != nil || d != 89975 {
		t.Fatalf("restored wrapped Duration = %d, %v; want 89975, nil", d, err)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	if err := a.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(broken) = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) = %v, want ErrBadSnapshot", err)
	}
	if err := a.Validate("00:00:00:24"); err != nil {
		t.Fatalf("Validate after failed Restore = %v, want nil", err)
	}
}

func TestConcurrentConversionsStayConsistent(t *testing.T) {
	a := arbiterAt(t, impl.Rate25)
	failures := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				n, err := a.ToFrames("00:01:00:00")
				if err != nil {
					failures <- fmt.Errorf("ToFrames: %w", err)
					return
				}
				if n != 1500 {
					failures <- fmt.Errorf("ToFrames = %d, want 1500", n)
					return
				}
				tc, err := a.FromFrames(1500)
				if err != nil {
					failures <- fmt.Errorf("FromFrames: %w", err)
					return
				}
				if tc != "00:01:00:00" {
					failures <- fmt.Errorf("FromFrames = %q, want 00:01:00:00", tc)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent conversion: %v", err)
	}
}
