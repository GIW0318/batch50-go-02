package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidSize      = errors.New("tile size must be positive")
	ErrInvalidFrequency = errors.New("frequency must be positive")
	ErrInvalidAmplitude = errors.New("amplitude must be positive")
	ErrInvalidOctaves   = errors.New("octave count must not be negative")
	ErrOctaveLimit      = errors.New("octave count exceeds the limit")
	ErrInvalidBudget    = errors.New("sample budget must be positive")
	ErrNotBaked         = errors.New("tile is not baked")
	ErrBadSnapshot      = errors.New("invalid snapshot payload")
)

// NoiseParams carries the global settings of the baker.
type NoiseParams struct {
	Seed        uint64  `json:"seed"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Frequency   float64 `json:"frequency"`
	Octaves     int     `json:"octaves"`
	Persistence float64 `json:"persistence"`
	MaxSamples  int     `json:"max_samples"`
}

// OctaveSpec is one layer of the noise sum.
type OctaveSpec struct {
	Frequency float64 `json:"frequency"`
	Amplitude float64 `json:"amplitude"`
}

// Tile is one baked noise tile.
type Tile struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Data   []uint8 `json:"data"`
}

// BakeBudget reports how many lattice samples a bake consumed.
type BakeBudget struct {
	Limit         int `json:"limit"`
	Samples       int `json:"samples"`
	DroppedLayers int `json:"dropped_layers"`
}

// TileableNoiseBaker bakes seamlessly tileable noise tiles.
type TileableNoiseBaker struct {
	params NoiseParams
}

// NewTileableNoiseBaker validates the parameters and builds a baker.
func NewTileableNoiseBaker(params NoiseParams) (*TileableNoiseBaker, error) {
	return &TileableNoiseBaker{params: params}, nil
}

// SetSeed replaces the lattice seed.
func (b *TileableNoiseBaker) SetSeed(seed uint64) error {
	return errNotImplemented
}

// SetFrequency replaces the base frequency.
func (b *TileableNoiseBaker) SetFrequency(f float64) error {
	return errNotImplemented
}

// AddOctave appends one noise layer.
func (b *TileableNoiseBaker) AddOctave(spec OctaveSpec) error {
	return errNotImplemented
}

// Octaves lists the registered layers in registration order.
func (b *TileableNoiseBaker) Octaves() []OctaveSpec {
	return nil
}

// Bake renders the whole tile.
func (b *TileableNoiseBaker) Bake() (Tile, error) {
	return Tile{}, errNotImplemented
}

// BakeRect renders one rectangle of the tile.
func (b *TileableNoiseBaker) BakeRect(x, y, w, h int) (Tile, error) {
	return Tile{}, errNotImplemented
}

// Sample reads one pixel of the baked tile.
func (b *TileableNoiseBaker) Sample(x, y int) (uint8, error) {
	return 0, errNotImplemented
}

// Border returns the one pixel ring used for atlas edge bleed.
func (b *TileableNoiseBaker) Border() ([]uint8, error) {
	return nil, errNotImplemented
}

// Budget reports the sample count of the last bake.
func (b *TileableNoiseBaker) Budget() (BakeBudget, error) {
	return BakeBudget{}, errNotImplemented
}

// Params returns the current parameter set.
func (b *TileableNoiseBaker) Params() (NoiseParams, error) {
	return NoiseParams{}, errNotImplemented
}

// Snapshot serialises the current baker state.
func (b *TileableNoiseBaker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the current state with a serialised one.
func (b *TileableNoiseBaker) Restore(data []byte) error {
	return errNotImplemented
}
