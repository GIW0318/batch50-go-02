package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidFrameSize  = errors.New("invalid frame size")
	ErrFrameSizeMismatch = errors.New("luma length does not match frame size")
	ErrFrameOrder        = errors.New("frame index is not increasing")
	ErrPTSOrder          = errors.New("presentation time is not increasing")
	ErrFrameLimit        = errors.New("frame window limit reached")
	ErrFrameNotFound     = errors.New("frame not found")
	ErrUnsupportedPool   = errors.New("unsupported pooling method")
	ErrBadWeights        = errors.New("invalid weights")
	ErrNoFrames          = errors.New("no frames recorded")
	ErrBadSnapshot       = errors.New("invalid snapshot")
)

const (
	MinDimension = 8
	MaxDimension = 4096
	MaxPixels    = 1 << 24
	MaxFrames    = 256
)

// Weights controls how the four objective metrics combine into a score.
type Weights struct {
	Blockiness float64
	Blur       float64
	Freeze     float64
	Black      float64
}

// VideoQualityAggregator scores decoded luma planes frame by frame.
type VideoQualityAggregator struct {
	width   int
	height  int
	weights Weights
}

func NewVideoQualityAggregator() *VideoQualityAggregator {
	return &VideoQualityAggregator{
		weights: Weights{Blockiness: 0.4, Blur: 0.3, Freeze: 0.2, Black: 0.1},
	}
}

func (v *VideoQualityAggregator) SetFrameSize(w, h int) error { return errNotImplemented }

func (v *VideoQualityAggregator) AddFrame(index int, pts int64, luma []byte, sceneCut bool) error {
	return errNotImplemented
}

func (v *VideoQualityAggregator) Blockiness(index int) (float64, error) {
	return 0, errNotImplemented
}

func (v *VideoQualityAggregator) Blur(index int) (float64, error) {
	return 0, errNotImplemented
}

func (v *VideoQualityAggregator) FreezeRatio() float64 { return 0 }

func (v *VideoQualityAggregator) BlackRatio() float64 { return 0 }

func (v *VideoQualityAggregator) Pool(method string) (float64, error) {
	return 0, errNotImplemented
}

func (v *VideoQualityAggregator) Score() (float64, error) { return 0, errNotImplemented }

func (v *VideoQualityAggregator) Grade(score float64) string { return "" }

func (v *VideoQualityAggregator) SetWeights(w Weights) error { return errNotImplemented }

func (v *VideoQualityAggregator) Reset() error { return errNotImplemented }

func (v *VideoQualityAggregator) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (v *VideoQualityAggregator) Restore(data []byte) error { return errNotImplemented }
