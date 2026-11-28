package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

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

type bakeLayer struct {
	periodX int
	periodY int
	amp     float64
}

// TileableNoiseBaker bakes seamlessly tileable noise tiles.
type TileableNoiseBaker struct {
	mu      sync.RWMutex
	params  NoiseParams
	octaves []OctaveSpec

	baked   []uint8
	covered []bool
	hasFull bool
	budget  BakeBudget
}

// NewTileableNoiseBaker validates the parameters and builds a baker.
func NewTileableNoiseBaker(params NoiseParams) (*TileableNoiseBaker, error) {
	if params.Width <= 0 || params.Height <= 0 {
		return nil, ErrInvalidSize
	}
	if params.Octaves < 0 {
		return nil, ErrInvalidOctaves
	}
	if params.MaxSamples <= 0 {
		return nil, ErrInvalidBudget
	}
	return &TileableNoiseBaker{
		params: params,
		budget: BakeBudget{Limit: params.MaxSamples},
	}, nil
}

// SetSeed replaces the lattice seed.
func (b *TileableNoiseBaker) SetSeed(seed uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.params.Seed = seed
	b.invalidateBakedLocked()
	return nil
}

// SetFrequency replaces the base frequency.
func (b *TileableNoiseBaker) SetFrequency(f float64) error {
	if !validPositive(f) {
		return ErrInvalidFrequency
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.params.Frequency = f
	b.invalidateBakedLocked()
	return nil
}

// AddOctave appends one noise layer.
func (b *TileableNoiseBaker) AddOctave(spec OctaveSpec) error {
	if !validPositive(spec.Frequency) {
		return ErrInvalidFrequency
	}
	if !validPositive(spec.Amplitude) {
		return ErrInvalidAmplitude
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.octaves) >= b.params.Octaves {
		return ErrOctaveLimit
	}
	b.octaves = append(b.octaves, spec)
	b.invalidateBakedLocked()
	return nil
}

// Octaves lists the registered layers in registration order.
func (b *TileableNoiseBaker) Octaves() []OctaveSpec {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]OctaveSpec(nil), b.octaves...)
}

// Bake renders the whole tile.
func (b *TileableNoiseBaker) Bake() (Tile, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	area, ok := checkedArea(b.params.Width, b.params.Height)
	if !ok {
		return Tile{}, ErrInvalidSize
	}
	layers, dropped, err := b.planLayersLocked(area)
	if err != nil {
		return Tile{}, err
	}
	data := b.renderLocked(0, 0, b.params.Width, b.params.Height, layers)

	b.baked = append([]uint8(nil), data...)
	b.covered = make([]bool, area)
	for i := range b.covered {
		b.covered[i] = true
	}
	b.hasFull = true
	b.budget = BakeBudget{
		Limit:         b.params.MaxSamples,
		Samples:       area * len(layers),
		DroppedLayers: dropped,
	}
	return Tile{Width: b.params.Width, Height: b.params.Height, Data: append([]uint8(nil), data...)}, nil
}

// BakeRect renders one rectangle of the tile.
func (b *TileableNoiseBaker) BakeRect(x, y, w, h int) (Tile, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	rectArea, ok := checkedArea(w, h)
	if !ok {
		return Tile{}, ErrInvalidSize
	}
	fullArea, ok := checkedArea(b.params.Width, b.params.Height)
	if !ok {
		return Tile{}, ErrInvalidSize
	}
	wrappedX := wrapInt(x, b.params.Width)
	wrappedY := wrapInt(y, b.params.Height)
	layers, dropped, err := b.planLayersLocked(fullArea)
	if err != nil {
		return Tile{}, err
	}
	data := b.renderLocked(wrappedX, wrappedY, w, h, layers)

	if b.baked == nil {
		b.baked = make([]uint8, fullArea)
		b.covered = make([]bool, fullArea)
	}
	for row := 0; row < h; row++ {
		dstY := wrapInt(wrappedY+row, b.params.Height)
		for col := 0; col < w; col++ {
			dstX := wrapInt(wrappedX+col, b.params.Width)
			idx := dstY*b.params.Width + dstX
			b.baked[idx] = data[row*w+col]
			b.covered[idx] = true
		}
	}
	b.hasFull = allCovered(b.covered)
	sampledPixels := rectArea
	if sampledPixels > fullArea {
		sampledPixels = fullArea
	}
	b.budget = BakeBudget{
		Limit:         b.params.MaxSamples,
		Samples:       sampledPixels * len(layers),
		DroppedLayers: dropped,
	}
	return Tile{Width: w, Height: h, Data: data}, nil
}

// Sample reads one pixel of the baked tile.
func (b *TileableNoiseBaker) Sample(x, y int) (uint8, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.baked == nil {
		return 0, ErrNotBaked
	}
	wx := wrapInt(x, b.params.Width)
	wy := wrapInt(y, b.params.Height)
	idx := wy*b.params.Width + wx
	if idx < 0 || idx >= len(b.baked) || idx >= len(b.covered) || !b.covered[idx] {
		return 0, ErrNotBaked
	}
	return b.baked[idx], nil
}

// Border returns the one pixel ring used for atlas edge bleed.
func (b *TileableNoiseBaker) Border() ([]uint8, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.baked == nil || len(b.baked) == 0 || !b.hasFull {
		return nil, ErrNotBaked
	}

	w, h := b.params.Width, b.params.Height
	if w == 1 && h == 1 {
		return []uint8{b.baked[0]}, nil
	}
	if h == 1 {
		return append([]uint8(nil), b.baked[:w]...), nil
	}
	if w == 1 {
		ring := make([]uint8, h)
		for y := 0; y < h; y++ {
			ring[y] = b.baked[y*w]
		}
		return ring, nil
	}

	ring := make([]uint8, 0, 2*w+2*h-4)
	for x := 0; x < w; x++ {
		ring = append(ring, b.baked[x])
	}
	for y := 1; y < h; y++ {
		ring = append(ring, b.baked[y*w+w-1])
	}
	for x := w - 2; x >= 0; x-- {
		ring = append(ring, b.baked[(h-1)*w+x])
	}
	for y := h - 2; y >= 1; y-- {
		ring = append(ring, b.baked[y*w])
	}
	return ring, nil
}

// Budget reports the sample count of the last bake.
func (b *TileableNoiseBaker) Budget() (BakeBudget, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.budget, nil
}

// Params returns the current parameter set.
func (b *TileableNoiseBaker) Params() (NoiseParams, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.params, nil
}

type bakerSnapshot struct {
	Version  int          `json:"version"`
	Params   NoiseParams  `json:"params"`
	Octaves  []OctaveSpec `json:"octaves"`
	Checksum uint64       `json:"checksum"`
}

// Snapshot serialises the current baker state.
func (b *TileableNoiseBaker) Snapshot() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	snap := bakerSnapshot{
		Version: 1,
		Params:  b.params,
		Octaves: append([]OctaveSpec(nil), b.octaves...),
	}
	snap.Checksum = snapshotChecksum(snap)
	return json.Marshal(snap)
}

// Restore replaces the current state with a serialised one.
func (b *TileableNoiseBaker) Restore(data []byte) error {
	var snap bakerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Version != 1 || snap.Checksum != snapshotChecksum(snap) {
		return ErrBadSnapshot
	}
	if snap.Params.Width <= 0 || snap.Params.Height <= 0 {
		return ErrBadSnapshot
	}
	if snap.Params.Octaves < 0 || len(snap.Octaves) > snap.Params.Octaves {
		return ErrBadSnapshot
	}
	if snap.Params.MaxSamples <= 0 {
		return ErrBadSnapshot
	}
	for _, spec := range snap.Octaves {
		if !validPositive(spec.Frequency) || !validPositive(spec.Amplitude) {
			return ErrBadSnapshot
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.params = snap.Params
	b.octaves = append([]OctaveSpec(nil), snap.Octaves...)
	b.baked = nil
	b.covered = nil
	b.hasFull = false
	b.budget = BakeBudget{Limit: b.params.MaxSamples}
	return nil
}

func (b *TileableNoiseBaker) invalidateBakedLocked() {
	b.baked = nil
	b.covered = nil
	b.hasFull = false
	b.budget = BakeBudget{Limit: b.params.MaxSamples}
}

func (b *TileableNoiseBaker) planLayersLocked(fullArea int) ([]bakeLayer, int, error) {
	if fullArea <= 0 || b.params.MaxSamples <= 0 {
		return nil, 0, ErrInvalidBudget
	}
	maxLayers := b.params.MaxSamples / fullArea

	if len(b.octaves) > 0 {
		specs := append([]OctaveSpec(nil), b.octaves...)
		sort.Slice(specs, func(i, j int) bool {
			if specs[i].Frequency != specs[j].Frequency {
				return specs[i].Frequency > specs[j].Frequency
			}
			return specs[i].Amplitude > specs[j].Amplitude
		})
		total := len(specs)
		keep := total
		if keep > maxLayers {
			keep = maxLayers
		}
		if keep <= 0 {
			return nil, total, nil
		}
		decay := octaveDecay(b.params.Persistence)
		layers := make([]bakeLayer, 0, keep)
		for rank := 0; rank < keep; rank++ {
			spec := specs[rank]
			layers = append(layers, bakeLayer{
				periodX: scaledPeriod(b.params.Width, spec.Frequency),
				periodY: scaledPeriod(b.params.Height, spec.Frequency),
				amp:     spec.Amplitude * math.Pow(decay, float64(rank)),
			})
		}
		return layers, total - keep, nil
	}

	total := b.params.Octaves
	keep := total
	if keep > maxLayers {
		keep = maxLayers
	}
	if keep <= 0 {
		return nil, total, nil
	}
	base := b.params.Frequency
	if !validPositive(base) {
		base = 1
	}
	decay := octaveDecay(b.params.Persistence)
	layers := make([]bakeLayer, 0, keep)
	for rank := 0; rank < keep; rank++ {
		index := total - 1 - rank
		freq := math.Ldexp(base, index)
		layers = append(layers, bakeLayer{
			periodX: scaledPeriod(b.params.Width, freq),
			periodY: scaledPeriod(b.params.Height, freq),
			amp:     math.Pow(decay, float64(index)),
		})
	}
	return layers, total - keep, nil
}

func (b *TileableNoiseBaker) renderLocked(x, y, w, h int, layers []bakeLayer) []uint8 {
	data := make([]uint8, w*h)
	if len(layers) == 0 {
		value := uint8(mix64(b.params.Seed^0xa0761d6478bd642f) >> 56)
		for i := range data {
			data[i] = value
		}
		return data
	}

	for row := 0; row < h; row++ {
		py := wrapInt(y+row, b.params.Height)
		for col := 0; col < w; col++ {
			px := wrapInt(x+col, b.params.Width)
			sum := 0.0
			weight := 0.0
			for _, layer := range layers {
				sum += periodicValue(b.params.Seed, px, py, b.params.Width, b.params.Height, layer.periodX, layer.periodY) * layer.amp
				weight += layer.amp
			}
			value := 0.5
			if weight > 0 && !math.IsNaN(weight) {
				value = sum / weight
			}
			if math.IsNaN(value) {
				value = 0.5
			}
			if value < 0 {
				value = 0
			} else if value > 1 {
				value = 1
			}
			data[row*w+col] = uint8(math.Round(value * 255))
		}
	}
	return data
}

func periodicValue(seed uint64, px, py, width, height, periodX, periodY int) float64 {
	if periodX <= 0 {
		periodX = 1
	}
	if periodY <= 0 {
		periodY = 1
	}
	u := float64(px) * float64(periodX) / float64(width)
	v := float64(py) * float64(periodY) / float64(height)
	x0f := math.Floor(u)
	y0f := math.Floor(v)
	x0 := int64(x0f)
	y0 := int64(y0f)
	tx := smoothStep(u - x0f)
	ty := smoothStep(v - y0f)
	x1 := x0 + 1
	y1 := y0 + 1
	gx0 := int64(wrapInt64(x0, int64(periodX)))
	gx1 := int64(wrapInt64(x1, int64(periodX)))
	gy0 := int64(wrapInt64(y0, int64(periodY)))
	gy1 := int64(wrapInt64(y1, int64(periodY)))
	v00 := latticeValue(seed, gx0, gy0)
	v10 := latticeValue(seed, gx1, gy0)
	v01 := latticeValue(seed, gx0, gy1)
	v11 := latticeValue(seed, gx1, gy1)
	top := v00 + (v10-v00)*tx
	bottom := v01 + (v11-v01)*tx
	return top + (bottom-top)*ty
}

func latticeValue(seed uint64, x, y int64) float64 {
	h := seed ^ mix64(uint64(x)+0x9e3779b97f4a7c15) ^ mix64(uint64(y)+0x632be59bd9b4e019)
	return float64(mix64(h)>>40) / float64(uint64(1)<<24)
}

func smoothStep(v float64) float64 {
	return v * v * (3 - 2*v)
}

func scaledPeriod(size int, frequency float64) int {
	if size <= 0 || !validPositive(frequency) {
		return 1
	}
	scaled := float64(size) * frequency
	if math.IsInf(scaled, 0) || scaled >= float64(maxPeriod) {
		return maxPeriod
	}
	if scaled <= 1 {
		return 1
	}
	return int(math.Round(scaled))
}

const maxPeriod = 1 << 30

func validPositive(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

func octaveDecay(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0.5
	}
	return v
}

func checkedArea(w, h int) (int, bool) {
	if w <= 0 || h <= 0 {
		return 0, false
	}
	maxInt := int(^uint(0) >> 1)
	if w > maxInt/h {
		return 0, false
	}
	return w * h, true
}

func wrapInt(v, n int) int {
	r := v % n
	if r < 0 {
		r += n
	}
	return r
}

func wrapInt64(v, n int64) int64 {
	r := v % n
	if r < 0 {
		r += n
	}
	return r
}

func allCovered(covered []bool) bool {
	if len(covered) == 0 {
		return false
	}
	for _, ok := range covered {
		if !ok {
			return false
		}
	}
	return true
}

func mix64(v uint64) uint64 {
	v += 0x9e3779b97f4a7c15
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return v ^ (v >> 31)
}

func snapshotChecksum(snap bakerSnapshot) uint64 {
	h := uint64(0xcbf29ce484222325)
	add := func(v uint64) {
		h ^= v
		h *= 0x100000001b3
		h = mix64(h)
	}
	add(uint64(snap.Version))
	add(snap.Params.Seed)
	add(uint64(int64(snap.Params.Width)))
	add(uint64(int64(snap.Params.Height)))
	add(math.Float64bits(snap.Params.Frequency))
	add(uint64(int64(snap.Params.Octaves)))
	add(math.Float64bits(snap.Params.Persistence))
	add(uint64(int64(snap.Params.MaxSamples)))
	add(uint64(len(snap.Octaves)))
	for _, spec := range snap.Octaves {
		add(math.Float64bits(spec.Frequency))
		add(math.Float64bits(spec.Amplitude))
	}
	return h
}
