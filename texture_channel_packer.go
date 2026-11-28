package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyID         = errors.New("identifier is required")
	ErrDuplicateTarget = errors.New("target already registered")
	ErrDuplicateSource = errors.New("source already registered")
	ErrTargetLimit     = errors.New("target count exceeds the limit")
	ErrSourceLimit     = errors.New("source count exceeds the limit")
	ErrUnknownTarget   = errors.New("target not found")
	ErrUnknownSource   = errors.New("source not found")
	ErrSlotUnavailable = errors.New("format has no such channel slot")
	ErrOverBudget      = errors.New("byte budget exceeded")
	ErrVersionConflict = errors.New("commit version conflict")
	ErrBadSnapshot     = errors.New("invalid snapshot payload")
)

// Channel names one destination slot of a packed texture.
type Channel int

const (
	ChR Channel = iota
	ChG
	ChB
	ChA
)

// PixelFormat is the destination texture format.
type PixelFormat int

const (
	FormatRGBA8 PixelFormat = iota
	FormatRGB565
	FormatRGBA4444
)

// TargetSpec describes one packed destination texture.
type TargetSpec struct {
	ID       string      `json:"id"`
	Format   PixelFormat `json:"format"`
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	MaxSlots int         `json:"max_slots"`
}

// SourceSpec describes one source texture feeding the packer.
type SourceSpec struct {
	ID            string    `json:"id"`
	Priority      int       `json:"priority"`
	BytesPerPixel int       `json:"bytes_per_pixel"`
	Channels      []Channel `json:"channels"`
	Opaque        bool      `json:"opaque"`
}

// SlotBinding is one destination slot filled from a source channel.
type SlotBinding struct {
	Slot          Channel `json:"slot"`
	Source        string  `json:"source"`
	SourceChannel Channel `json:"source_channel"`
}

// PackPlan is the planned channel layout of one target.
type PackPlan struct {
	Target      string        `json:"target"`
	Version     int           `json:"version"`
	Bindings    []SlotBinding `json:"bindings"`
	BudgetBytes int           `json:"budget_bytes"`
}

// ByteBudget reports the cost of the current plan of one target.
type ByteBudget struct {
	Bytes     int `json:"bytes"`
	Sources   int `json:"sources"`
	Slots     int `json:"slots"`
	Conflicts int `json:"conflicts"`
}

// PackerConfig carries the hard limits of the packer.
type PackerConfig struct {
	MaxTargets int
	MaxSources int
	MaxBytes   int
}

// TextureChannelPacker merges source channels into packed textures.
type TextureChannelPacker struct {
	cfg PackerConfig
}

// NewTextureChannelPacker validates the configuration and builds a packer.
func NewTextureChannelPacker(cfg PackerConfig) (*TextureChannelPacker, error) {
	return &TextureChannelPacker{cfg: cfg}, nil
}

// Register adds a destination texture.
func (p *TextureChannelPacker) Register(spec TargetSpec) error {
	return errNotImplemented
}

// AddSource adds a source texture.
func (p *TextureChannelPacker) AddSource(spec SourceSpec) error {
	return errNotImplemented
}

// AddOverride pins one destination slot to a source channel.
func (p *TextureChannelPacker) AddOverride(targetID string, slot Channel, sourceID string) error {
	return errNotImplemented
}

// Plan computes the channel layout of one target.
func (p *TextureChannelPacker) Plan(targetID string) (PackPlan, error) {
	return PackPlan{}, errNotImplemented
}

// Validate checks the planned layout of one target.
func (p *TextureChannelPacker) Validate(targetID string) error {
	return errNotImplemented
}

// Commit applies the plan of one target and returns the new version.
func (p *TextureChannelPacker) Commit(targetID string, expectedVersion int) (int, error) {
	return 0, errNotImplemented
}

// Budget reports the byte cost of the current plan of one target.
func (p *TextureChannelPacker) Budget(targetID string) (ByteBudget, error) {
	return ByteBudget{}, errNotImplemented
}

// Swizzle returns the active slot bindings of one target.
func (p *TextureChannelPacker) Swizzle(targetID string) ([]SlotBinding, error) {
	return nil, errNotImplemented
}

// Version returns the active version of one target.
func (p *TextureChannelPacker) Version(targetID string) (int, error) {
	return 0, errNotImplemented
}

// Targets lists registered destinations in registration order.
func (p *TextureChannelPacker) Targets() []string {
	return nil
}

// Sources lists registered sources in registration order.
func (p *TextureChannelPacker) Sources() []string {
	return nil
}

// Snapshot serialises the current packer state.
func (p *TextureChannelPacker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the current state with a serialised one.
func (p *TextureChannelPacker) Restore(data []byte) error {
	return errNotImplemented
}
