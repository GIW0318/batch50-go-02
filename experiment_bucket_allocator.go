package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Bucket groups reported by the allocator.
const (
	GroupControl   = "control"
	GroupTreatment = "treatment"
	GroupHoldout   = "holdout"
	GroupExcluded  = "excluded"
	GroupNone      = ""
)

var (
	ErrInvalidLayer       = errors.New("invalid layer definition")
	ErrLayerExists        = errors.New("layer already defined")
	ErrLayerLimit         = errors.New("layer limit reached")
	ErrLayerNotFound      = errors.New("layer not found")
	ErrInvalidExperiment  = errors.New("invalid experiment definition")
	ErrExperimentExists   = errors.New("experiment already defined")
	ErrExperimentLimit    = errors.New("experiment limit reached")
	ErrExperimentNotFound = errors.New("experiment not found")
	ErrInvalidRamp        = errors.New("invalid ramp percentage")
	ErrInvalidHoldout     = errors.New("invalid holdout percentage")
	ErrHoldoutTooLarge    = errors.New("holdout exceeds the configured share limit")
	ErrInvalidUnit        = errors.New("invalid unit id")
	ErrExclusionLimit     = errors.New("exclusion list exceeds the limit")
	ErrBadSnapshot        = errors.New("invalid allocator snapshot")
)

// Experiment is one season operation experiment.
type Experiment struct {
	Name     string `json:"name"`
	Layer    string `json:"layer"`
	Ramp     int    `json:"ramp"`
	Holdout  int    `json:"holdout"`
	Finished bool   `json:"finished"`
}

// Bucket is the stable assignment of one unit inside a layer.
type Bucket struct {
	Experiment string `json:"experiment"`
	Unit       string `json:"unit"`
	Group      string `json:"group"`
	Number     int    `json:"number"`
}

// Stats counts assignments of one experiment.
type Stats struct {
	Total     int `json:"total"`
	Control   int `json:"control"`
	Treatment int `json:"treatment"`
	Holdout   int `json:"holdout"`
	Excluded  int `json:"excluded"`
}

// AllocatorConfig carries the hard limits of one allocator instance.
type AllocatorConfig struct {
	MaxExperiments int
	MaxLayers      int
	MaxExclusions  int
	MaxHoldoutPct  int
}

// ExperimentBucketAllocator owns layers, experiments and sticky buckets.
type ExperimentBucketAllocator struct {
	cfg AllocatorConfig
}

func NewExperimentBucketAllocator(cfg AllocatorConfig) *ExperimentBucketAllocator {
	return &ExperimentBucketAllocator{cfg: cfg}
}

func (a *ExperimentBucketAllocator) DefineLayer(name string, salt string) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) DefineExperiment(e Experiment) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) Assign(unit, layer string) (Bucket, error) {
	return Bucket{}, errNotImplemented
}

func (a *ExperimentBucketAllocator) SetRamp(experiment string, pct int) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) Exclude(experiment, unit string) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) Holdout(experiment string, pct int) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) Report(experiment string) (Stats, error) {
	return Stats{}, errNotImplemented
}

func (a *ExperimentBucketAllocator) Finish(experiment string) error {
	return errNotImplemented
}

func (a *ExperimentBucketAllocator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *ExperimentBucketAllocator) Restore(data []byte) error {
	return errNotImplemented
}
