package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBlankDataset    = errors.New("dataset name is required")
	ErrInvalidCost     = errors.New("budget must be positive")
	ErrDatasetExists   = errors.New("dataset already registered")
	ErrDatasetLimit    = errors.New("dataset limit reached")
	ErrUnknownDataset  = errors.New("unknown dataset")
	ErrBlankQuery      = errors.New("query id is required")
	ErrBudgetExhausted = errors.New("privacy budget exhausted")
	ErrTicketNotFound  = errors.New("ticket not found")
	ErrTicketClosed    = errors.New("ticket already closed")
	ErrBlankReason     = errors.New("refund reason is required")
	ErrTicketMismatch  = errors.New("ticket belongs to another dataset")
	ErrBlankGroup      = errors.New("parallel group name is required")
	ErrActiveTickets   = errors.New("dataset still has open reservations")
	ErrBadSnapshot     = errors.New("invalid ledger snapshot")
)

const (
	TicketReserved  = "reserved"
	TicketCommitted = "committed"
	TicketRefunded  = "refunded"
	TicketExpired   = "expired"
)

type Budget struct {
	Milli int64 `json:"milli"`
}

type Ticket struct {
	ID      string `json:"id"`
	Dataset string `json:"dataset"`
	Query   string `json:"query"`
	Cost    Budget `json:"cost"`
	Group   string `json:"group"`
	State   string `json:"state"`
}

type LedgerConfig struct {
	MaxDatasets          int
	MaxTicketsPerDataset int
	ReservationTTL       int64
}

type LedgerStats struct {
	Datasets  int `json:"datasets"`
	Reserved  int `json:"reserved"`
	Committed int `json:"committed"`
	Refunded  int `json:"refunded"`
	Rejected  int `json:"rejected"`
	Expired   int `json:"expired"`
	Resets    int `json:"resets"`
}

type PrivacyBudgetLedger struct {
	cfg LedgerConfig
}

func NewPrivacyBudgetLedger(cfg LedgerConfig) *PrivacyBudgetLedger {
	return &PrivacyBudgetLedger{cfg: cfg}
}

func (l *PrivacyBudgetLedger) SetNow(now int64) {
}

func (l *PrivacyBudgetLedger) Register(dataset string, total Budget) error {
	return errNotImplemented
}

func (l *PrivacyBudgetLedger) Reserve(dataset, query string, cost Budget) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (l *PrivacyBudgetLedger) Commit(t Ticket) error {
	return errNotImplemented
}

func (l *PrivacyBudgetLedger) Refund(t Ticket, reason string) error {
	return errNotImplemented
}

func (l *PrivacyBudgetLedger) Remaining(dataset string) (Budget, error) {
	return Budget{}, errNotImplemented
}

func (l *PrivacyBudgetLedger) Compose(dataset string, tickets []Ticket) (Budget, error) {
	return Budget{}, errNotImplemented
}

func (l *PrivacyBudgetLedger) SetParallelGroup(dataset, group string) error {
	return errNotImplemented
}

func (l *PrivacyBudgetLedger) Reset(dataset string) error {
	return errNotImplemented
}

func (l *PrivacyBudgetLedger) Stats() LedgerStats {
	return LedgerStats{}
}

func (l *PrivacyBudgetLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *PrivacyBudgetLedger) Restore(data []byte) error {
	return errNotImplemented
}
