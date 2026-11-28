package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	KeyStateInFlight  = "in_flight"
	KeyStateCompleted = "completed"
)

var (
	ErrBlankTenant         = errors.New("tenant is required")
	ErrBlankKey            = errors.New("idempotency key is required")
	ErrKeyLimit            = errors.New("idempotency key limit reached")
	ErrFingerprintConflict = errors.New("request fingerprint conflict")
	ErrResultConflict      = errors.New("completion result conflict")
	ErrNotInFlight         = errors.New("key is not in flight")
	ErrUnknownKey          = errors.New("idempotency key not found")
	ErrBadSnapshot         = errors.New("invalid ledger snapshot")
)

type LedgerConfig struct {
	MaxKeysPerTenant int
	Retention        time.Duration
	InFlightTimeout  time.Duration
}

type Request struct {
	Method string
	Path   string
	Body   []byte
}

type LedgerEntry struct {
	Tenant      string    `json:"tenant"`
	Key         string    `json:"key"`
	Fingerprint string    `json:"fingerprint"`
	State       string    `json:"state"`
	StatusCode  int       `json:"status_code"`
	Response    []byte    `json:"response"`
	Attempts    int       `json:"attempts"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
}

type IdempotencyKeyLedger struct {
	mu      sync.Mutex
	cfg     LedgerConfig
	entries map[string]LedgerEntry
}

func NewIdempotencyKeyLedger(cfg LedgerConfig) *IdempotencyKeyLedger {
	return &IdempotencyKeyLedger{cfg: cfg}
}

func (l *IdempotencyKeyLedger) Fingerprint(req Request) (string, error) {
	return "", errNotImplemented
}

func (l *IdempotencyKeyLedger) Begin(tenant, key string, req Request, now time.Time) (LedgerEntry, error) {
	return LedgerEntry{}, errNotImplemented
}

func (l *IdempotencyKeyLedger) Commit(tenant, key string, statusCode int, response []byte, now time.Time) (LedgerEntry, error) {
	return LedgerEntry{}, errNotImplemented
}

func (l *IdempotencyKeyLedger) Abort(tenant, key string, now time.Time) error {
	return errNotImplemented
}

func (l *IdempotencyKeyLedger) Get(tenant, key string) (LedgerEntry, bool) {
	return LedgerEntry{}, false
}

func (l *IdempotencyKeyLedger) Pending(tenant string) int {
	return 0
}

func (l *IdempotencyKeyLedger) Count(tenant string) int {
	return 0
}

func (l *IdempotencyKeyLedger) Reap(now time.Time) int {
	return 0
}

func (l *IdempotencyKeyLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *IdempotencyKeyLedger) Restore(data []byte) error {
	return errNotImplemented
}
