package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBlankSubject     = errors.New("subject is required")
	ErrEmptyDatasets    = errors.New("at least one dataset is required")
	ErrDuplicateDataset = errors.New("dataset listed more than once")
	ErrDatasetLimit     = errors.New("dataset limit reached")
	ErrScopeLimit       = errors.New("scope limit reached")
	ErrBlankReason      = errors.New("reason is required")
	ErrUnknownRequest   = errors.New("erasure request not found")
	ErrUnknownStep      = errors.New("erasure step not found")
	ErrUnknownScope     = errors.New("scope not registered for the request")
	ErrHoldWindow       = errors.New("hold expiry must be in the future")
	ErrHoldExists       = errors.New("scope already on legal hold")
	ErrHoldLimit        = errors.New("legal hold limit reached")
	ErrNoHold           = errors.New("scope is not on legal hold")
	ErrStepDone         = errors.New("step already completed")
	ErrAttemptLimit     = errors.New("retry limit reached")
	ErrBadSnapshot      = errors.New("invalid ledger snapshot")
)

const (
	StepPending = "pending"
	StepDone    = "done"
	StepHeld    = "held"
	StepFailed  = "failed"
)

const (
	RequestPending  = "pending"
	RequestPartial  = "partial"
	RequestComplete = "complete"
)

type ID string

type Request struct {
	Subject  string   `json:"subject"`
	Datasets []string `json:"datasets"`
	Reason   string   `json:"reason"`
	Scopes   []string `json:"scopes"`
}

type Step struct {
	Name        string `json:"name"`
	Dataset     string `json:"dataset"`
	Scope       string `json:"scope"`
	State       string `json:"state"`
	Attempts    int    `json:"attempts"`
	Tombstone   bool   `json:"tombstone"`
	LegalBasis  string `json:"legal_basis"`
	RetainUntil int64  `json:"retain_until"`
}

type Status struct {
	ID       ID     `json:"id"`
	State    string `json:"state"`
	Total    int    `json:"total"`
	Done     int    `json:"done"`
	Held     int    `json:"held"`
	Failed   int    `json:"failed"`
	Attempts int    `json:"attempts"`
}

type Report struct {
	ID               ID       `json:"id"`
	Complete         bool     `json:"complete"`
	Total            int      `json:"total"`
	Done             int      `json:"done"`
	Held             int      `json:"held"`
	Failed           int      `json:"failed"`
	TombstoneDigests []string `json:"tombstone_digests"`
}

type LedgerConfig struct {
	MaxDatasetsPerRequest int
	MaxScopesPerRequest   int
	MaxAttempts           int
	MaxHolds              int
}

type LedgerStats struct {
	Requests int `json:"requests"`
	Steps    int `json:"steps"`
	Done     int `json:"done"`
	Held     int `json:"held"`
	Failed   int `json:"failed"`
	Replays  int `json:"replays"`
}

type ErasureRequestLedger struct {
	cfg LedgerConfig
}

func NewErasureRequestLedger(cfg LedgerConfig) *ErasureRequestLedger {
	return &ErasureRequestLedger{cfg: cfg}
}

func (l *ErasureRequestLedger) SetNow(now int64) {
}

func (l *ErasureRequestLedger) Submit(req Request) (ID, error) {
	return "", errNotImplemented
}

func (l *ErasureRequestLedger) Plan(id ID) ([]Step, error) {
	return nil, errNotImplemented
}

func (l *ErasureRequestLedger) Apply(id ID, step string) (Step, error) {
	return Step{}, errNotImplemented
}

func (l *ErasureRequestLedger) Hold(id ID, scope string, until int64) error {
	return errNotImplemented
}

func (l *ErasureRequestLedger) Release(id ID, scope string) error {
	return errNotImplemented
}

func (l *ErasureRequestLedger) Status(id ID) (Status, error) {
	return Status{}, errNotImplemented
}

func (l *ErasureRequestLedger) Verify(id ID) (Report, error) {
	return Report{}, errNotImplemented
}

func (l *ErasureRequestLedger) Retry(id ID) error {
	return errNotImplemented
}

func (l *ErasureRequestLedger) Stats() LedgerStats {
	return LedgerStats{}
}

func (l *ErasureRequestLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *ErasureRequestLedger) Restore(data []byte) error {
	return errNotImplemented
}
