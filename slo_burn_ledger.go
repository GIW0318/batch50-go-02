package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// ReasonBurnRate is recorded when both the long and the short window breach.
const ReasonBurnRate = "burn_rate"

var (
	ErrBlankSLO       = errors.New("slo name is required")
	ErrInvalidTarget  = errors.New("slo target must be inside (0,1)")
	ErrSLOExists      = errors.New("slo already defined")
	ErrSLONotFound    = errors.New("slo not found")
	ErrSLOLimit       = errors.New("slo limit reached")
	ErrInvalidWindows = errors.New("window definition is invalid")
	ErrWindowLimit    = errors.New("window limit reached")
	ErrInvalidCounts  = errors.New("observation counts are invalid")
	ErrBlankReason    = errors.New("freeze reason is required")
	ErrBadSnapshot    = errors.New("invalid ledger snapshot")
)

// Limits bounds the ledger tables.
type Limits struct {
	MaxSLOs         int `json:"max_slos"`
	MaxWindows      int `json:"max_windows"`
	MaxObservations int `json:"max_observations"`
	UnfreezeWindows int `json:"unfreeze_windows"`
}

// Window is one burn-rate evaluation window of an SLO.
type Window struct {
	Name      string  `json:"name"`
	Seconds   int64   `json:"seconds"`
	Threshold float64 `json:"threshold"`
	Long      bool    `json:"long"`
}

// Rate is the burn rate of one window at a point in time.
type Rate struct {
	Window   string  `json:"window"`
	Total    int64   `json:"total"`
	Failed   int64   `json:"failed"`
	BurnRate float64 `json:"burn_rate"`
	Exceeded bool    `json:"exceeded"`
}

// State is the freeze state of one SLO.
type State struct {
	Name        string `json:"name"`
	Frozen      bool   `json:"frozen"`
	Reason      string `json:"reason"`
	FreezeSeq   int64  `json:"freeze_seq"`
	GoodWindows int    `json:"good_windows"`
}

// Budget is the error budget of one SLO.
type Budget struct {
	Name      string  `json:"name"`
	Target    float64 `json:"target"`
	Total     int64   `json:"total"`
	Failed    int64   `json:"failed"`
	Allowed   float64 `json:"allowed"`
	Consumed  float64 `json:"consumed"`
	Remaining float64 `json:"remaining"`
}

// Observation is one good/total sample taken at a point in time.
type Observation struct {
	At    int64 `json:"at"`
	Good  int64 `json:"good"`
	Total int64 `json:"total"`
}

// SloBurnLedger tracks error budgets and freeze state for a set of SLOs.
type SloBurnLedger struct {
	limits Limits
}

func NewSloBurnLedger(limits Limits) *SloBurnLedger {
	return &SloBurnLedger{limits: limits}
}

func (l *SloBurnLedger) DefineSLO(name string, target float64) error {
	return errNotImplemented
}

func (l *SloBurnLedger) SetWindows(name string, ws []Window) error {
	return errNotImplemented
}

func (l *SloBurnLedger) Observe(name string, good, total int64, at int64) error {
	return errNotImplemented
}

func (l *SloBurnLedger) Burn(name string, at int64) ([]Rate, error) {
	return nil, errNotImplemented
}

func (l *SloBurnLedger) State(name string, at int64) (State, error) {
	return State{}, errNotImplemented
}

func (l *SloBurnLedger) Freeze(name string, reason string) error {
	return errNotImplemented
}

func (l *SloBurnLedger) Unfreeze(name string) error {
	return errNotImplemented
}

func (l *SloBurnLedger) Budget(name string, at int64) (Budget, error) {
	return Budget{}, errNotImplemented
}

func (l *SloBurnLedger) Observations(name string) ([]Observation, error) {
	return nil, errNotImplemented
}

func (l *SloBurnLedger) SLONames() []string {
	return nil
}

func (l *SloBurnLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *SloBurnLedger) Restore(data []byte) error {
	return errNotImplemented
}
