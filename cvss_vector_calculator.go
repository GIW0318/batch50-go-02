package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

type Metrics struct {
	AV  string
	AC  string
	PR  string
	UI  string
	S   string
	C   string
	I   string
	A   string
	E   string
	RL  string
	RC  string
	MAV string
	MAC string
	MPR string
	MUI string
	MS  string
	MC  string
	MI  string
	MA  string
	CR  string
	IR  string
	AR  string
}

type Env struct {
	Profile string
	MAV     string
	MAC     string
	MPR     string
	MUI     string
	MS      string
	MC      string
	MI      string
	MA      string
	CR      string
	IR      string
	AR      string
}

type Factor struct {
	Metric string
	Value  string
	Weight float64
	Note   string
}

type Config struct {
	MaxProfiles      int
	MaxCachedVectors int
}

var (
	ErrEmptyVector     = errors.New("vector is empty")
	ErrBadPrefix       = errors.New("vector prefix must be CVSS:3.1")
	ErrMalformedVector = errors.New("vector is malformed")
	ErrUnknownMetric   = errors.New("unknown metric")
	ErrDuplicateMetric = errors.New("duplicate metric")
	ErrMissingMetric   = errors.New("missing base metric")
	ErrBadMetricValue  = errors.New("invalid metric value")
	ErrScoreRange      = errors.New("score is out of range")
	ErrBlankProfile    = errors.New("profile name is required")
	ErrProfileExists   = errors.New("profile already registered")
	ErrProfileUnknown  = errors.New("profile not registered")
	ErrProfileLimit    = errors.New("profile limit reached")
	ErrBadSnapshot     = errors.New("invalid calculator snapshot")
)

type CvssVectorCalculator struct {
	mu       sync.Mutex
	cfg      Config
	profiles map[string]Env
	cache    map[string]Metrics
	order    []string
}

func NewCvssVectorCalculator(cfg Config) *CvssVectorCalculator {
	return &CvssVectorCalculator{
		cfg:      cfg,
		profiles: make(map[string]Env),
		cache:    make(map[string]Metrics),
	}
}

func (c *CvssVectorCalculator) Parse(vector string) (Metrics, error) {
	return Metrics{}, errNotImplemented
}

func (c *CvssVectorCalculator) BaseScore(m Metrics) (float64, error) {
	return 0, errNotImplemented
}

func (c *CvssVectorCalculator) TemporalScore(m Metrics) (float64, error) {
	return 0, errNotImplemented
}

func (c *CvssVectorCalculator) EnvironmentalScore(m Metrics, env Env) (float64, error) {
	return 0, errNotImplemented
}

func (c *CvssVectorCalculator) Severity(score float64) string {
	return ""
}

func (c *CvssVectorCalculator) Normalize(vector string) (string, error) {
	return "", errNotImplemented
}

func (c *CvssVectorCalculator) Explain(m Metrics) ([]Factor, error) {
	return nil, errNotImplemented
}

func (c *CvssVectorCalculator) RegisterProfile(name string, env Env) error {
	return errNotImplemented
}

func (c *CvssVectorCalculator) Compare(a, b string) (int, error) {
	return 0, errNotImplemented
}

func (c *CvssVectorCalculator) Cached() int {
	return 0
}

func (c *CvssVectorCalculator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *CvssVectorCalculator) Restore(data []byte) error {
	return errNotImplemented
}
