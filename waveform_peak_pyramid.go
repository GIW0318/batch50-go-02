package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidConfig      = errors.New("invalid pyramid config")
	ErrLevelOutOfRange    = errors.New("level out of range")
	ErrRangeInvalid       = errors.New("invalid bucket range")
	ErrInvalidSampleCount = errors.New("invalid sample count")
	ErrTrimBeyond         = errors.New("trim exceeds sample count")
	ErrBadSnapshot        = errors.New("invalid waveform snapshot")
)

// PeakBucket is the min/max aggregate of one waveform bucket.
type PeakBucket struct {
	Min   float64
	Max   float64
	Count int
}

// WaveformPeakPyramid stores several aggregation levels of a sample stream.
type WaveformPeakPyramid struct {
	mu      sync.RWMutex
	fanout  int
	levels  int
	samples int
	peaks   [][]PeakBucket
}

func NewWaveformPeakPyramid(fanout, levels int) (*WaveformPeakPyramid, error) {
	return &WaveformPeakPyramid{fanout: fanout, levels: levels}, nil
}

func (p *WaveformPeakPyramid) Build(samples []float64) error {
	return errNotImplemented
}

func (p *WaveformPeakPyramid) Append(samples []float64) error {
	return errNotImplemented
}

func (p *WaveformPeakPyramid) Level(level int) ([]PeakBucket, error) {
	return nil, errNotImplemented
}

func (p *WaveformPeakPyramid) LevelCount() int {
	return 0
}

func (p *WaveformPeakPyramid) BucketAt(level, bucket int) (PeakBucket, bool) {
	return PeakBucket{}, false
}

func (p *WaveformPeakPyramid) Range(level, from, to int) (PeakBucket, error) {
	return PeakBucket{}, errNotImplemented
}

func (p *WaveformPeakPyramid) Trim(sampleCount int) error {
	return errNotImplemented
}

func (p *WaveformPeakPyramid) Samples() int {
	return 0
}

func (p *WaveformPeakPyramid) Reset() error {
	return errNotImplemented
}

func (p *WaveformPeakPyramid) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *WaveformPeakPyramid) Restore(data []byte) error {
	return errNotImplemented
}
