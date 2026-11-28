package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrUnsupportedRate = errors.New("unsupported frame rate")
	ErrInvalidTimecode = errors.New("invalid timecode")
	ErrFrameRange      = errors.New("frame number out of range")
	ErrBackwardRange   = errors.New("range runs backwards")
	ErrBadSnapshot     = errors.New("invalid snapshot")
)

const (
	Rate23976  = "23.976"
	Rate24     = "24"
	Rate25     = "25"
	Rate2997   = "29.97"
	Rate2997DF = "29.97df"
	Rate30     = "30"
	Rate5994   = "59.94"
	Rate5994DF = "59.94df"
)

// SmpteTimecodeArbiter converts between drop/non-drop SMPTE timecodes and
// absolute frame numbers for a single configured time base.
type SmpteTimecodeArbiter struct {
	rate string
	wrap bool
}

func NewSmpteTimecodeArbiter() *SmpteTimecodeArbiter {
	return &SmpteTimecodeArbiter{rate: Rate25}
}

func (t *SmpteTimecodeArbiter) SetRate(rate string) error { return errNotImplemented }

func (t *SmpteTimecodeArbiter) ToFrames(tc string) (int64, error) { return 0, errNotImplemented }

func (t *SmpteTimecodeArbiter) FromFrames(n int64) (string, error) { return "", errNotImplemented }

func (t *SmpteTimecodeArbiter) Add(tc string, frames int64) (string, error) {
	return "", errNotImplemented
}

func (t *SmpteTimecodeArbiter) Duration(from, to string) (int64, error) {
	return 0, errNotImplemented
}

func (t *SmpteTimecodeArbiter) Compare(a, b string) (int, error) { return 0, errNotImplemented }

func (t *SmpteTimecodeArbiter) Validate(tc string) error { return errNotImplemented }

func (t *SmpteTimecodeArbiter) Normalize(tc string) (string, error) { return "", errNotImplemented }

func (t *SmpteTimecodeArbiter) SetWrap(enabled bool) error { return errNotImplemented }

func (t *SmpteTimecodeArbiter) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (t *SmpteTimecodeArbiter) Restore(data []byte) error { return errNotImplemented }
