package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyChannelID   = errors.New("channel id is required")
	ErrDuplicateChannel = errors.New("channel already registered")
	ErrSampleOrder      = errors.New("samples are not strictly ordered")
	ErrInvalidTolerance = errors.New("tolerance must be positive")
	ErrUnknownChannel   = errors.New("channel not found")
	ErrNotCompressed    = errors.New("channel is not compressed")
	ErrTrimTooSmall     = errors.New("trim target must keep two keys")
	ErrBadSnapshot      = errors.New("invalid snapshot payload")
)

// CurveKind tells the compactor how samples of a channel are reconstructed.
type CurveKind int

const (
	// CurveScalar keeps the X field of Vec4 and reads it as a plain scalar.
	CurveScalar CurveKind = iota
	// CurveQuaternion reads Vec4 as a unit quaternion (X, Y, Z, W).
	CurveQuaternion
)

// Vec4 is either a scalar carried in X or a quaternion in X, Y, Z, W order.
type Vec4 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
	W float64 `json:"w"`
}

// Sample is one baked frame of a channel.
type Sample struct {
	Time  float64 `json:"time"`
	Value Vec4    `json:"value"`
}

// ChannelSpec is the input track handed to the compactor.
type ChannelSpec struct {
	ID      string    `json:"id"`
	Kind    CurveKind `json:"kind"`
	Loop    bool      `json:"loop"`
	Samples []Sample  `json:"samples"`
}

// ChannelStats reports what one compression pass did to a channel.
type ChannelStats struct {
	ID       string  `json:"id"`
	Input    int     `json:"input"`
	Keys     int     `json:"keys"`
	Removed  int     `json:"removed"`
	MaxError float64 `json:"max_error"`
}

// CompactorConfig carries the tolerances and hard limits of the compactor.
type CompactorConfig struct {
	Tolerance    float64
	ChunkSamples int
	MaxKeys      int
}

// AnimationCurveCompactor compresses baked animation channels into key tracks.
type AnimationCurveCompactor struct {
	cfg CompactorConfig
}

// NewAnimationCurveCompactor validates the configuration and builds a compactor.
func NewAnimationCurveCompactor(cfg CompactorConfig) (*AnimationCurveCompactor, error) {
	return &AnimationCurveCompactor{cfg: cfg}, nil
}

// AddChannel registers a sampled channel.
func (c *AnimationCurveCompactor) AddChannel(spec ChannelSpec) error {
	return errNotImplemented
}

// SetTolerance replaces the maximum allowed reconstruction error per segment.
func (c *AnimationCurveCompactor) SetTolerance(tol float64) error {
	return errNotImplemented
}

// Compress reduces one channel to a key track and reports the outcome.
func (c *AnimationCurveCompactor) Compress(channelID string) (ChannelStats, error) {
	return ChannelStats{}, errNotImplemented
}

// CompressAll compresses every registered channel in registration order.
func (c *AnimationCurveCompactor) CompressAll() ([]ChannelStats, error) {
	return nil, errNotImplemented
}

// Evaluate reconstructs the channel value at an arbitrary time.
func (c *AnimationCurveCompactor) Evaluate(channelID string, at float64) (Vec4, error) {
	return Vec4{}, errNotImplemented
}

// LoopPin marks a looping channel so both end keys survive compression.
func (c *AnimationCurveCompactor) LoopPin(channelID string) error {
	return errNotImplemented
}

// Keys returns the surviving keys of a compressed channel.
func (c *AnimationCurveCompactor) Keys(channelID string) ([]Sample, error) {
	return nil, errNotImplemented
}

// Stats returns the statistics of the last compression of a channel.
func (c *AnimationCurveCompactor) Stats(channelID string) (ChannelStats, error) {
	return ChannelStats{}, errNotImplemented
}

// Trim caps the key count of a compressed channel from the tail of the budget.
func (c *AnimationCurveCompactor) Trim(channelID string, maxKeys int) error {
	return errNotImplemented
}

// Channels lists registered channel identifiers in registration order.
func (c *AnimationCurveCompactor) Channels() []string {
	return nil
}

// Snapshot serialises the current compactor state.
func (c *AnimationCurveCompactor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the current state with a serialised one.
func (c *AnimationCurveCompactor) Restore(data []byte) error {
	return errNotImplemented
}
