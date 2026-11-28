package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrUnsupportedLayout   = errors.New("unsupported channel layout")
	ErrUnsupportedTarget   = errors.New("unsupported target layout")
	ErrBadCoefficients     = errors.New("invalid coefficients")
	ErrUnsupportedMode     = errors.New("unsupported mode")
	ErrBlockLengthMismatch = errors.New("block length does not match layout")
	ErrFrameRange          = errors.New("invalid frame count")
	ErrHeadroomRange       = errors.New("headroom out of range")
	ErrBadSnapshot         = errors.New("invalid snapshot")
)

const (
	Layout51   = "5.1"
	Layout71   = "7.1"
	LayoutMono = "mono"

	TargetStereo = "stereo"
	TargetMono   = "mono"

	LfeOff         = "off"
	LfePassthrough = "passthrough"
	LfeAttenuated  = "attenuated"

	NormNone = "none"
	NormAuto = "auto"
)

// Matrix is the effective downmix coefficient table: Gains[source][target].
type Matrix struct {
	Sources []string
	Targets []string
	Gains   [][]float64
}

// SurroundDownmixPlanner builds and applies a multichannel downmix matrix.
type SurroundDownmixPlanner struct {
	layout     string
	target     string
	lfeMode    string
	normMode   string
	headroomDB float64
}

func NewSurroundDownmixPlanner() *SurroundDownmixPlanner {
	return &SurroundDownmixPlanner{
		layout:   Layout51,
		target:   TargetStereo,
		lfeMode:  LfeOff,
		normMode: NormNone,
	}
}

func (p *SurroundDownmixPlanner) SetLayout(layout string) error { return errNotImplemented }

func (p *SurroundDownmixPlanner) SetTarget(target string) error { return errNotImplemented }

func (p *SurroundDownmixPlanner) SetCoefficients(ch string, gains []float64) error {
	return errNotImplemented
}

func (p *SurroundDownmixPlanner) SetLfeMode(mode string) error { return errNotImplemented }

func (p *SurroundDownmixPlanner) SetNormalization(mode string) error { return errNotImplemented }

func (p *SurroundDownmixPlanner) Downmix(block []float32, frames int) ([]float32, error) {
	return nil, errNotImplemented
}

func (p *SurroundDownmixPlanner) Peak() float64 { return 0 }

func (p *SurroundDownmixPlanner) SetHeadroom(db float64) error { return errNotImplemented }

func (p *SurroundDownmixPlanner) Explain() (Matrix, error) { return Matrix{}, errNotImplemented }

func (p *SurroundDownmixPlanner) Reset() error { return errNotImplemented }

func (p *SurroundDownmixPlanner) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (p *SurroundDownmixPlanner) Restore(data []byte) error { return errNotImplemented }
