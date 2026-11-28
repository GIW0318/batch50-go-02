package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBadType         = errors.New("bad type")
	ErrBadRange        = errors.New("bad range")
	ErrBadValue        = errors.New("bad value")
	ErrUnknownKey      = errors.New("unknown key")
	ErrDuplicateKey    = errors.New("duplicate key")
	ErrTooManyKeys     = errors.New("too many keys")
	ErrNoProfile       = errors.New("no profile")
	ErrOutOfRange      = errors.New("out of range")
	ErrDependencyCycle = errors.New("dependency cycle")
	ErrApplyFailed     = errors.New("apply failed")
	ErrResultUnknown   = errors.New("result unknown")
	ErrResultClosed    = errors.New("result closed")
	ErrBadSnapshot     = errors.New("bad snapshot")
)

// ArbiterConfig carries the hard limits for the baseline registry.
type ArbiterConfig struct {
	MaxKeys        int
	MaxProfileKeys int
}

// KeySpec is the typed definition of one kernel parameter.
type KeySpec struct {
	Key       string
	Type      string
	Min       int
	Max       int
	DependsOn string
}

// Drift is one difference between the baseline and the observed value.
type Drift struct {
	Key      string
	Expected string
	Actual   string
}

// Step is one write in dependency order.
type Step struct {
	Key   string
	Value string
}

// Result is the receipt of one apply attempt.
type Result struct {
	ID        string
	Applied   []string
	FailedKey string
	Values    map[string]string
	Closed    bool
}

// SysctlBaselineArbiter compiles and applies typed kernel parameters.
type SysctlBaselineArbiter struct {
	cfg      ArbiterConfig
	specs    map[string]KeySpec
	profiles map[string]map[string]string
	results  map[string]*Result
	order    []string
}

func NewSysctlBaselineArbiter(cfg ArbiterConfig) *SysctlBaselineArbiter {
	return &SysctlBaselineArbiter{cfg: cfg}
}

func (a *SysctlBaselineArbiter) Define(key, typ string, min, max int) error {
	return errNotImplemented
}

func (a *SysctlBaselineArbiter) Depends(key, dependsOn string) error {
	return errNotImplemented
}

func (a *SysctlBaselineArbiter) LoadProfile(name string, values map[string]string) error {
	return errNotImplemented
}

func (a *SysctlBaselineArbiter) Validate(profile string) error {
	return errNotImplemented
}

func (a *SysctlBaselineArbiter) Diff(profile string, current map[string]string) ([]Drift, error) {
	return nil, errNotImplemented
}

func (a *SysctlBaselineArbiter) Plan(profile string) ([]Step, error) {
	return nil, errNotImplemented
}

func (a *SysctlBaselineArbiter) Apply(profile string, current map[string]string) (Result, error) {
	return Result{}, errNotImplemented
}

func (a *SysctlBaselineArbiter) Rollback(resultID string) error {
	return errNotImplemented
}

func (a *SysctlBaselineArbiter) History() []Result {
	return nil
}

func (a *SysctlBaselineArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *SysctlBaselineArbiter) Restore(data []byte) error {
	return errNotImplemented
}
