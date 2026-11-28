package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch50-go-game-render2-05"
)

func newBaker(t *testing.T) *impl.TileableNoiseBaker {
	t.Helper()
	b, err := impl.NewTileableNoiseBaker(impl.NoiseParams{
		Seed:        42,
		Width:       8,
		Height:      8,
		Frequency:   1,
		Octaves:     3,
		Persistence: 0.5,
		MaxSamples:  100000,
	})
	if err != nil {
		t.Fatalf("NewTileableNoiseBaker: %v", err)
	}
	return b
}

func mustBake(t *testing.T, b *impl.TileableNoiseBaker) impl.Tile {
	t.Helper()
	tile, err := b.Bake()
	if err != nil {
		t.Fatalf("Bake: %v", err)
	}
	return tile
}

func TestNewRejectsInvalidSize(t *testing.T) {
	b, err := impl.NewTileableNoiseBaker(impl.NoiseParams{Width: 0, Height: 8, Frequency: 1, MaxSamples: 1024})
	if !errors.Is(err, impl.ErrInvalidSize) || b != nil {
		t.Fatalf("zero width New = (%v, %v), want nil and ErrInvalidSize", b, err)
	}
}

func TestNewRejectsNegativeOctaves(t *testing.T) {
	_, err := impl.NewTileableNoiseBaker(impl.NoiseParams{Width: 8, Height: 8, Frequency: 1, Octaves: -1, MaxSamples: 1024})
	if !errors.Is(err, impl.ErrInvalidOctaves) {
		t.Fatalf("negative octaves New = %v, want ErrInvalidOctaves", err)
	}
}

func TestSetFrequencyRejectsNonPositive(t *testing.T) {
	b := newBaker(t)
	for _, f := range []float64{0, -2} {
		if err := b.SetFrequency(f); !errors.Is(err, impl.ErrInvalidFrequency) {
			t.Fatalf("SetFrequency(%v) = %v, want ErrInvalidFrequency", f, err)
		}
	}
	if err := b.SetFrequency(4); err != nil {
		t.Fatalf("SetFrequency(4) = %v, want nil", err)
	}
}

func TestAddOctaveRejectsNonPositive(t *testing.T) {
	b := newBaker(t)
	if err := b.AddOctave(impl.OctaveSpec{Frequency: 0, Amplitude: 1}); !errors.Is(err, impl.ErrInvalidFrequency) {
		t.Fatalf("zero octave frequency = %v, want ErrInvalidFrequency", err)
	}
	if err := b.AddOctave(impl.OctaveSpec{Frequency: 2, Amplitude: 0}); !errors.Is(err, impl.ErrInvalidAmplitude) {
		t.Fatalf("zero octave amplitude = %v, want ErrInvalidAmplitude", err)
	}
}

func TestAddOctaveRejectsBeyondLimit(t *testing.T) {
	b, err := impl.NewTileableNoiseBaker(impl.NoiseParams{
		Seed: 1, Width: 8, Height: 8, Frequency: 1, Octaves: 2, Persistence: 0.5, MaxSamples: 100000,
	})
	if err != nil {
		t.Fatalf("NewTileableNoiseBaker: %v", err)
	}
	for _, f := range []float64{1, 2} {
		if err := b.AddOctave(impl.OctaveSpec{Frequency: f, Amplitude: 1}); err != nil {
			t.Fatalf("AddOctave(%v): %v", f, err)
		}
	}
	if err := b.AddOctave(impl.OctaveSpec{Frequency: 4, Amplitude: 1}); !errors.Is(err, impl.ErrOctaveLimit) {
		t.Fatalf("third AddOctave = %v, want ErrOctaveLimit", err)
	}
}

func TestAddOctaveRegistersOctaves(t *testing.T) {
	b := newBaker(t)
	if err := b.AddOctave(impl.OctaveSpec{Frequency: 1, Amplitude: 1}); err != nil {
		t.Fatalf("first AddOctave: %v", err)
	}
	if err := b.AddOctave(impl.OctaveSpec{Frequency: 2, Amplitude: 0.5}); err != nil {
		t.Fatalf("second AddOctave: %v", err)
	}
	layers := b.Octaves()
	if len(layers) != 2 {
		t.Fatalf("octaves = %d, want 2", len(layers))
	}
	if layers[1].Frequency != 2 || layers[1].Amplitude != 0.5 {
		t.Fatalf("second layer = %+v, want frequency 2 amplitude 0.5", layers[1])
	}
}

func TestBakeIsDeterministic(t *testing.T) {
	b := newBaker(t)
	first := mustBake(t, b)
	second := mustBake(t, b)
	if len(first.Data) != len(second.Data) {
		t.Fatalf("tile sizes differ: %d vs %d", len(first.Data), len(second.Data))
	}
	for i := range first.Data {
		if first.Data[i] != second.Data[i] {
			t.Fatalf("pixel %d differs between bakes: %d vs %d", i, first.Data[i], second.Data[i])
		}
	}
}

func TestDifferentSeedChangesTile(t *testing.T) {
	b := newBaker(t)
	if err := b.SetSeed(1); err != nil {
		t.Fatalf("SetSeed(1): %v", err)
	}
	first := mustBake(t, b)
	if err := b.SetSeed(2); err != nil {
		t.Fatalf("SetSeed(2): %v", err)
	}
	second := mustBake(t, b)
	if len(first.Data) != len(second.Data) {
		t.Fatalf("tile sizes differ: %d vs %d", len(first.Data), len(second.Data))
	}
	if bytes.Equal(first.Data, second.Data) {
		t.Fatalf("two seeds produced identical tiles")
	}
}

func TestBakeTileHasFullArea(t *testing.T) {
	b := newBaker(t)
	if err := b.SetSeed(7); err != nil {
		t.Fatalf("SetSeed(7): %v", err)
	}
	tile := mustBake(t, b)
	if tile.Width != 8 || tile.Height != 8 {
		t.Fatalf("tile size = %dx%d, want 8x8", tile.Width, tile.Height)
	}
	if len(tile.Data) != 64 {
		t.Fatalf("tile pixels = %d, want 64", len(tile.Data))
	}
}

func TestBakeRectMatchesFullBake(t *testing.T) {
	b := newBaker(t)
	full := mustBake(t, b)
	part, err := b.BakeRect(2, 1, 4, 3)
	if err != nil {
		t.Fatalf("BakeRect: %v", err)
	}
	if part.Width != 4 || part.Height != 3 {
		t.Fatalf("rect size = %dx%d, want 4x3", part.Width, part.Height)
	}
	for row := 0; row < 3; row++ {
		for col := 0; col < 4; col++ {
			got := part.Data[row*4+col]
			want := full.Data[(1+row)*8+(2+col)]
			if got != want {
				t.Fatalf("rect pixel (%d,%d) = %d, want %d", col, row, got, want)
			}
		}
	}
}

func TestBorderRingLength(t *testing.T) {
	b := newBaker(t)
	tile := mustBake(t, b)
	ring, err := b.Border()
	if err != nil {
		t.Fatalf("Border: %v", err)
	}
	if len(ring) != 28 {
		t.Fatalf("border ring = %d pixels, want 28", len(ring))
	}
	if ring[0] != tile.Data[0] {
		t.Fatalf("ring top-left = %d, want %d", ring[0], tile.Data[0])
	}
}

func TestSampleBeforeBakeReturnsNotBaked(t *testing.T) {
	b := newBaker(t)
	if _, err := b.Sample(0, 0); !errors.Is(err, impl.ErrNotBaked) {
		t.Fatalf("Sample before Bake = %v, want ErrNotBaked", err)
	}
}

func TestBudgetReportsConfiguredLimit(t *testing.T) {
	b := newBaker(t)
	if _, err := b.Bake(); err != nil {
		t.Fatalf("Bake: %v", err)
	}
	budget, err := b.Budget()
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.Limit != 100000 {
		t.Fatalf("budget limit = %d, want 100000", budget.Limit)
	}
	if budget.Samples <= 0 {
		t.Fatalf("budget samples = %d, want a positive count", budget.Samples)
	}
}

func TestSnapshotRestorePreservesParams(t *testing.T) {
	b := newBaker(t)
	if err := b.SetSeed(7); err != nil {
		t.Fatalf("SetSeed(7): %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other, err := impl.NewTileableNoiseBaker(impl.NoiseParams{
		Seed: 3, Width: 8, Height: 8, Frequency: 2, Octaves: 2, Persistence: 0.5, MaxSamples: 5000,
	})
	if err != nil {
		t.Fatalf("NewTileableNoiseBaker: %v", err)
	}
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	params, err := other.Params()
	if err != nil {
		t.Fatalf("Params: %v", err)
	}
	if params.Seed != 7 {
		t.Fatalf("restored seed = %d, want 7", params.Seed)
	}
	if params.Width != 8 || params.MaxSamples != 100000 {
		t.Fatalf("restored params = %+v, want width 8 and budget 100000", params)
	}
}

func TestRestoreRejectsBadPayload(t *testing.T) {
	b := newBaker(t)
	if err := b.Restore([]byte("<<<bad>>>")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(bad payload) = %v, want ErrBadSnapshot", err)
	}
}
