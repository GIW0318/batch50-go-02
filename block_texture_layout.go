package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

type Format struct {
	Name          string `json:"name"`
	BlockWidth    int    `json:"block_width"`
	BlockHeight   int    `json:"block_height"`
	BlockDepth    int    `json:"block_depth"`
	BytesPerBlock int    `json:"bytes_per_block"`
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

type BlockTextureLayout struct {
	cfg LayoutConfig
}

func NewBlockTextureLayout(cfg LayoutConfig) *BlockTextureLayout {
	return &BlockTextureLayout{cfg: cfg}
}

func (t *BlockTextureLayout) SetFormat(format string) error {
	return errNotImplemented
}

func (t *BlockTextureLayout) SetDimensions(w, h, depth int) error {
	return errNotImplemented
}

func (t *BlockTextureLayout) SetMaxMips(n int) error {
	return errNotImplemented
}

func (t *BlockTextureLayout) SetBudget(b int64) error {
	return errNotImplemented
}

func (t *BlockTextureLayout) Format() string {
	return ""
}

func (t *BlockTextureLayout) FormatInfo() (Format, error) {
	return Format{}, errNotImplemented
}

func (t *BlockTextureLayout) Dimensions() (int, int, int) {
	return 0, 0, 0
}

func (t *BlockTextureLayout) MipCount() int {
	return 0
}

func (t *BlockTextureLayout) LayerCount() int {
	return 0
}

func (t *BlockTextureLayout) Subresource(mip, layer int) (Layout, error) {
	return Layout{}, errNotImplemented
}

func (t *BlockTextureLayout) Offset(mip, layer int) (int64, error) {
	return 0, errNotImplemented
}

func (t *BlockTextureLayout) RowPitch(mip int) (int, error) {
	return 0, errNotImplemented
}

func (t *BlockTextureLayout) TotalSize() (int64, error) {
	return 0, errNotImplemented
}

func (t *BlockTextureLayout) Validate() error {
	return errNotImplemented
}

func (t *BlockTextureLayout) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (t *BlockTextureLayout) Restore(data []byte) error {
	return errNotImplemented
}
