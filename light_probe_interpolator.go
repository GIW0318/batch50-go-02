package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankProbeID        = errors.New("probe id is required")
	ErrDuplicateProbe      = errors.New("probe already exists")
	ErrInvalidSH           = errors.New("spherical harmonics payload has the wrong size")
	ErrInvalidPosition     = errors.New("probe position is not finite")
	ErrProbeLimit          = errors.New("probe limit reached")
	ErrUnknownProbe        = errors.New("probe not found")
	ErrBlankCellID         = errors.New("cell id is required")
	ErrDuplicateCellMember = errors.New("cell must reference four distinct probes")
	ErrDegenerateCell      = errors.New("cell probes are coplanar")
	ErrCellLimit           = errors.New("cell limit reached")
	ErrOutsideCells        = errors.New("position is outside every probe cell")
	ErrNoCells             = errors.New("no probe cells are defined")
	ErrBadSnapshot         = errors.New("invalid snapshot payload")
)

type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type Sample struct {
	CellID   string     `json:"cell_id"`
	SH       []float64  `json:"sh"`
	Weights  [4]float64 `json:"weights"`
	Fallback bool       `json:"fallback"`
	Degraded bool       `json:"degraded"`
}

type ProbeConfig struct {
	SHSize    int
	MaxProbes int
	MaxCells  int
}

type LightProbeInterpolator struct {
	cfg ProbeConfig
}

func NewLightProbeInterpolator(cfg ProbeConfig) *LightProbeInterpolator {
	return &LightProbeInterpolator{cfg: cfg}
}

func (l *LightProbeInterpolator) AddProbe(id string, pos Vec3, sh []float64) error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) RemoveProbe(id string) error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) SetCell(cellID string, probes [4]string) error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) CellAt(pos Vec3) (string, error) {
	return "", errNotImplemented
}

func (l *LightProbeInterpolator) Sample(pos Vec3) (Sample, error) {
	return Sample{}, errNotImplemented
}

func (l *LightProbeInterpolator) Weights(pos Vec3) ([4]float64, error) {
	return [4]float64{}, errNotImplemented
}

func (l *LightProbeInterpolator) MarkInvalid(id string) error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) ClearInvalid(id string) error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) IsInvalid(id string) bool {
	return false
}

func (l *LightProbeInterpolator) Rebuild() error {
	return errNotImplemented
}

func (l *LightProbeInterpolator) ProbeCount() int {
	return 0
}

func (l *LightProbeInterpolator) CellCount() int {
	return 0
}

func (l *LightProbeInterpolator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *LightProbeInterpolator) Restore(data []byte) error {
	return errNotImplemented
}
