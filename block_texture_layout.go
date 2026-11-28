package task

import (
	"encoding/json"
	"errors"
	"sync"
)

var (
	ErrUnknownFormat      = errors.New("unknown block format")
	ErrInvalidDimensions  = errors.New("texture dimensions must be positive")
	ErrDimensionsTooLarge = errors.New("texture dimensions exceed the hard cap")
	ErrInvalidMaxMips     = errors.New("mip limit must be positive")
	ErrInvalidBudget      = errors.New("size budget must be positive")
	ErrSubresourceRange   = errors.New("subresource index out of range")
	ErrNotConfigured      = errors.New("format or dimensions are not configured")
	ErrOverBudget         = errors.New("layout exceeds the size budget")
	ErrBadSnapshot        = errors.New("invalid snapshot payload")
)

const (
	maxDimension  = 16384
	rowPitchAlign = 256
)

type Format struct {
	Name          string `json:"name"`
	BlockWidth    int    `json:"block_width"`
	BlockHeight   int    `json:"block_height"`
	BlockDepth    int    `json:"block_depth"`
	BytesPerBlock int    `json:"bytes_per_block"`
}

var blockFormats = map[string]Format{
	"bc1":       {Name: "bc1", BlockWidth: 4, BlockHeight: 4, BlockDepth: 1, BytesPerBlock: 8},
	"bc3":       {Name: "bc3", BlockWidth: 4, BlockHeight: 4, BlockDepth: 1, BytesPerBlock: 16},
	"bc7":       {Name: "bc7", BlockWidth: 4, BlockHeight: 4, BlockDepth: 1, BytesPerBlock: 16},
	"astc4x4x4": {Name: "astc4x4x4", BlockWidth: 4, BlockHeight: 4, BlockDepth: 4, BytesPerBlock: 16},
}

type Layout struct {
	Mip        int    `json:"mip"`
	Layer      int    `json:"layer"`
	Offset     int64  `json:"offset"`
	RowPitch   int    `json:"row_pitch"`
	SlicePitch int    `json:"slice_pitch"`
	BlocksX    int    `json:"blocks_x"`
	BlocksY    int    `json:"blocks_y"`
	BlocksZ    int    `json:"blocks_z"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Depth      int    `json:"depth"`
	Bytes      int64  `json:"bytes"`
	FormatName string `json:"format"`
}

type LayoutConfig struct {
	Format  string
	Width   int
	Height  int
	Depth   int
	MaxMips int
	Budget  int64
}

type layoutState struct {
	format  string
	width   int
	height  int
	depth   int
	maxMips int
	budget  int64
}

type BlockTextureLayout struct {
	mu sync.RWMutex
	st layoutState
}

func NewBlockTextureLayout(cfg LayoutConfig) *BlockTextureLayout {
	t := &BlockTextureLayout{}
	_ = t.SetFormat(cfg.Format)
	_ = t.SetDimensions(cfg.Width, cfg.Height, cfg.Depth)
	if cfg.MaxMips > 0 {
		_ = t.SetMaxMips(cfg.MaxMips)
	}
	if cfg.Budget > 0 {
		_ = t.SetBudget(cfg.Budget)
	}
	return t
}

func (t *BlockTextureLayout) SetFormat(format string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := blockFormats[format]; !ok {
		t.st.format = ""
		return ErrUnknownFormat
	}
	t.st.format = format
	return nil
}

func (t *BlockTextureLayout) SetDimensions(w, h, depth int) error {
	if w <= 0 || h <= 0 || depth <= 0 {
		return ErrInvalidDimensions
	}
	if w > maxDimension || h > maxDimension || depth > maxDimension {
		return ErrDimensionsTooLarge
	}
	t.mu.Lock()
	t.st.width = w
	t.st.height = h
	t.st.depth = depth
	t.mu.Unlock()
	return nil
}

func (t *BlockTextureLayout) SetMaxMips(n int) error {
	if n <= 0 {
		return ErrInvalidMaxMips
	}
	t.mu.Lock()
	t.st.maxMips = n
	t.mu.Unlock()
	return nil
}

func (t *BlockTextureLayout) SetBudget(b int64) error {
	if b <= 0 {
		return ErrInvalidBudget
	}
	t.mu.Lock()
	t.st.budget = b
	t.mu.Unlock()
	return nil
}

func (t *BlockTextureLayout) Format() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.st.format
}

func (t *BlockTextureLayout) FormatInfo() (Format, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	f, ok := blockFormats[t.st.format]
	if !ok {
		return Format{}, ErrNotConfigured
	}
	return f, nil
}

func (t *BlockTextureLayout) Dimensions() (int, int, int) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.st.width, t.st.height, t.st.depth
}

func (t *BlockTextureLayout) MipCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.st.mipCount()
}

func (t *BlockTextureLayout) LayerCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.st.depth
}

func (t *BlockTextureLayout) Subresource(mip, layer int) (Layout, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.st.configured() {
		return Layout{}, ErrNotConfigured
	}
	if err := t.st.checkRange(mip, layer); err != nil {
		return Layout{}, err
	}
	return t.st.layout(mip, layer), nil
}

func (t *BlockTextureLayout) Offset(mip, layer int) (int64, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.st.configured() {
		return 0, ErrNotConfigured
	}
	if err := t.st.checkRange(mip, layer); err != nil {
		return 0, err
	}
	return t.st.offset(mip, layer), nil
}

func (t *BlockTextureLayout) RowPitch(mip int) (int, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.st.configured() {
		return 0, ErrNotConfigured
	}
	if mip < 0 || mip >= t.st.mipCount() {
		return 0, ErrSubresourceRange
	}
	return t.st.mipGeometry(mip).rowPitch, nil
}

func (t *BlockTextureLayout) TotalSize() (int64, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.st.configured() {
		return 0, ErrNotConfigured
	}
	return t.st.totalSize(), nil
}

func (t *BlockTextureLayout) Validate() error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.st.configured() {
		return ErrNotConfigured
	}
	if t.st.budget > 0 && t.st.totalSize() > t.st.budget {
		return ErrOverBudget
	}
	return nil
}

type snapshot struct {
	Format  string `json:"format"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Depth   int    `json:"depth"`
	MaxMips int    `json:"max_mips"`
	Budget  int64  `json:"budget"`
}

func (t *BlockTextureLayout) Snapshot() ([]byte, error) {
	t.mu.RLock()
	s := snapshot{
		Format:  t.st.format,
		Width:   t.st.width,
		Height:  t.st.height,
		Depth:   t.st.depth,
		MaxMips: t.st.maxMips,
		Budget:  t.st.budget,
	}
	t.mu.RUnlock()
	return json.Marshal(s)
}

func (t *BlockTextureLayout) Restore(data []byte) error {
	var s snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return ErrBadSnapshot
	}
	if _, ok := blockFormats[s.Format]; s.Format != "" && !ok {
		return ErrBadSnapshot
	}
	dims := []int{s.Width, s.Height, s.Depth}
	zero := 0
	for _, d := range dims {
		if d < 0 || d > maxDimension {
			return ErrBadSnapshot
		}
		if d == 0 {
			zero++
		}
	}
	if zero != 0 && zero != len(dims) {
		return ErrBadSnapshot
	}
	if s.MaxMips < 0 || s.Budget < 0 {
		return ErrBadSnapshot
	}
	t.mu.Lock()
	t.st = layoutState{
		format:  s.Format,
		width:   s.Width,
		height:  s.Height,
		depth:   s.Depth,
		maxMips: s.MaxMips,
		budget:  s.Budget,
	}
	t.mu.Unlock()
	return nil
}

func (s layoutState) configured() bool {
	if _, ok := blockFormats[s.format]; !ok {
		return false
	}
	return s.width > 0 && s.height > 0 && s.depth > 0
}

func (s layoutState) mipCount() int {
	if s.width <= 0 || s.height <= 0 {
		return 0
	}
	edge := s.width
	if s.height > edge {
		edge = s.height
	}
	n := 0
	for edge > 0 {
		n++
		edge >>= 1
	}
	if s.maxMips > 0 && s.maxMips < n {
		n = s.maxMips
	}
	return n
}

func (s layoutState) checkRange(mip, layer int) error {
	if mip < 0 || mip >= s.mipCount() {
		return ErrSubresourceRange
	}
	if layer < 0 || layer >= s.depth {
		return ErrSubresourceRange
	}
	return nil
}

type mipGeometry struct {
	width      int
	height     int
	blocksX    int
	blocksY    int
	blocksZ    int
	rowPitch   int
	slicePitch int
	bytes      int64
}

func ceilDiv(a, b int) int {
	return (a + b - 1) / b
}

func (s layoutState) mipGeometry(mip int) mipGeometry {
	f := blockFormats[s.format]
	w := s.width >> mip
	if w < 1 {
		w = 1
	}
	h := s.height >> mip
	if h < 1 {
		h = 1
	}
	blocksX := ceilDiv(w, f.BlockWidth)
	blocksY := ceilDiv(h, f.BlockHeight)
	blocksZ := ceilDiv(s.depth, f.BlockDepth)
	rowPitch := ceilDiv(blocksX*f.BytesPerBlock, rowPitchAlign) * rowPitchAlign
	slicePitch := rowPitch * blocksY
	return mipGeometry{
		width:      w,
		height:     h,
		blocksX:    blocksX,
		blocksY:    blocksY,
		blocksZ:    blocksZ,
		rowPitch:   rowPitch,
		slicePitch: slicePitch,
		bytes:      int64(slicePitch) * int64(blocksZ),
	}
}

func (s layoutState) offset(mip, layer int) int64 {
	var off int64
	for m := 0; m < mip; m++ {
		off += s.mipGeometry(m).bytes * int64(s.depth)
	}
	off += int64(layer) * s.mipGeometry(mip).bytes
	return off
}

func (s layoutState) layout(mip, layer int) Layout {
	g := s.mipGeometry(mip)
	return Layout{
		Mip:        mip,
		Layer:      layer,
		Offset:     s.offset(mip, layer),
		RowPitch:   g.rowPitch,
		SlicePitch: g.slicePitch,
		BlocksX:    g.blocksX,
		BlocksY:    g.blocksY,
		BlocksZ:    g.blocksZ,
		Width:      g.width,
		Height:     g.height,
		Depth:      s.depth,
		Bytes:      g.bytes,
		FormatName: s.format,
	}
}

func (s layoutState) totalSize() int64 {
	var total int64
	for m := 0; m < s.mipCount(); m++ {
		total += s.mipGeometry(m).bytes
	}
	return total * int64(s.depth)
}
