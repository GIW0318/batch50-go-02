package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrUnknownTransfer   = errors.New("unknown transfer function")
	ErrUnknownGamut      = errors.New("unknown color gamut")
	ErrUnknownWhitePoint = errors.New("unknown white point")
	ErrNonFinite         = errors.New("color channel is not finite")
	ErrBadSnapshot       = errors.New("invalid snapshot payload")
)

type ConverterConfig struct {
	Transfer   string
	GamutFrom  string
	GamutTo    string
	WhitePoint string
	CacheLimit int
}

type ColorSpaceConverter struct {
	cfg ConverterConfig
}

func NewColorSpaceConverter(cfg ConverterConfig) *ColorSpaceConverter {
	return &ColorSpaceConverter{cfg: cfg}
}

func (c *ColorSpaceConverter) SetTransfer(name string) error {
	return errNotImplemented
}

func (c *ColorSpaceConverter) Transfer() string {
	return ""
}

func (c *ColorSpaceConverter) Decode(v [3]float64) ([3]float64, error) {
	return [3]float64{}, errNotImplemented
}

func (c *ColorSpaceConverter) Encode(v [3]float64) ([3]float64, error) {
	return [3]float64{}, errNotImplemented
}

func (c *ColorSpaceConverter) SetGamut(from, to string) error {
	return errNotImplemented
}

func (c *ColorSpaceConverter) Gamut() (string, string) {
	return "", ""
}

func (c *ColorSpaceConverter) Convert(v [3]float64) ([3]float64, error) {
	return [3]float64{}, errNotImplemented
}

func (c *ColorSpaceConverter) Premultiply(rgba [4]float64) [4]float64 {
	return [4]float64{}
}

func (c *ColorSpaceConverter) Unpremultiply(rgba [4]float64) [4]float64 {
	return [4]float64{}
}

func (c *ColorSpaceConverter) SetWhitePoint(name string) error {
	return errNotImplemented
}

func (c *ColorSpaceConverter) WhitePoint() string {
	return ""
}

func (c *ColorSpaceConverter) CacheSize() int {
	return 0
}

func (c *ColorSpaceConverter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *ColorSpaceConverter) Restore(data []byte) error {
	return errNotImplemented
}
