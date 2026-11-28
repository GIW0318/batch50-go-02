package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// OpenEnd marks a version interval that has no upper bound yet.
const OpenEnd int64 = 1 << 62

var (
	ErrEmptyKey      = errors.New("business key is required")
	ErrEmptyChange   = errors.New("change id is required")
	ErrEmptyValue    = errors.New("value is required")
	ErrInvalidDay    = errors.New("event day must not be negative")
	ErrVersionLimit  = errors.New("version limit per key reached")
	ErrTotalLimit    = errors.New("total version limit reached")
	ErrUnknownKey    = errors.New("business key not found")
	ErrInvalidLimits = errors.New("ledger limits must be positive")
	ErrBadSnapshot   = errors.New("invalid ledger snapshot")
)

type Change struct {
	ChangeID  string `json:"change_id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValidFrom int64  `json:"valid_from"`
	Deleted   bool   `json:"deleted"`
}

type Version struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValidFrom int64  `json:"valid_from"`
	ValidTo   int64  `json:"valid_to"`
	Current   bool   `json:"current"`
	Revision  int    `json:"revision"`
}

type LedgerLimits struct {
	MaxVersionsPerKey int `json:"max_versions_per_key"`
	MaxTotalVersions  int `json:"max_total_versions"`
}

type Scd2VersionLedger struct {
	limits LedgerLimits
}

func NewScd2VersionLedger(limits LedgerLimits) *Scd2VersionLedger {
	return &Scd2VersionLedger{limits: limits}
}

func (l *Scd2VersionLedger) Apply(change Change) (Version, error) {
	return Version{}, errNotImplemented
}

func (l *Scd2VersionLedger) AsOf(key string, day int64) (Version, bool) {
	return Version{}, false
}

func (l *Scd2VersionLedger) History(key string) []Version { return nil }

func (l *Scd2VersionLedger) Current(key string) (Version, bool) { return Version{}, false }

func (l *Scd2VersionLedger) Delete(key string, day int64) error { return errNotImplemented }

func (l *Scd2VersionLedger) VersionCount(key string) int { return 0 }

func (l *Scd2VersionLedger) TotalVersions() int { return 0 }

func (l *Scd2VersionLedger) Continuity(key string) (int, error) { return 0, errNotImplemented }

func (l *Scd2VersionLedger) AppliedCount() int { return 0 }

func (l *Scd2VersionLedger) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (l *Scd2VersionLedger) Restore(data []byte) error { return errNotImplemented }
