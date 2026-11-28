package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	BatchActive   = "active"
	BatchRevoking = "revoking"
	BatchRevoked  = "revoked"
)

const (
	TokenActive  = "active"
	TokenExpired = "expired"
	TokenRevoked = "revoked"
)

var (
	ErrBlankBatch     = errors.New("batch id is required")
	ErrBlankRecipient = errors.New("recipient is required")
	ErrBadCount       = errors.New("token count must be positive")
	ErrBatchCapacity  = errors.New("token count exceeds per batch capacity")
	ErrBatchReused    = errors.New("batch already issued with a different size")
	ErrRecipientLimit = errors.New("recipient batch limit reached")
	ErrBatchNotFound  = errors.New("batch not found")
	ErrTokenNotFound  = errors.New("canary token not found")
	ErrBatchRevoked   = errors.New("batch is revoked")
	ErrTokenRevoked   = errors.New("canary token is revoked")
	ErrBadExtension   = errors.New("extension must move expiry later")
	ErrSampleTooLong  = errors.New("sample exceeds scan limit")
	ErrBadSnapshot    = errors.New("invalid token ledger snapshot")
)

// LedgerLimits bounds one ledger instance. All caps are hard limits.
type LedgerLimits struct {
	TokensPerBatch      int
	BatchesPerRecipient int
	TokenTTLHours       int
	MaxSampleBytes      int
}

// TokenRecord is the registration of one canary token.
type TokenRecord struct {
	Token     string    `json:"token"`
	BatchID   string    `json:"batch_id"`
	Recipient string    `json:"recipient"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Revoked   bool      `json:"revoked"`
}

// TokenHit is one token found inside an outside sample.
type TokenHit struct {
	Token   string `json:"token"`
	BatchID string `json:"batch_id"`
	Status  string `json:"status"`
}

// Detection is the scan result for one outside sample.
type Detection struct {
	Hits    []TokenHit `json:"hits"`
	Batches []string   `json:"batches"`
	Unknown int        `json:"unknown"`
	Expired int        `json:"expired"`
}

// Attribution is the historical owner of a token.
type Attribution struct {
	BatchID   string    `json:"batch_id"`
	Recipient string    `json:"recipient"`
	Status    string    `json:"status"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// LedgerStats is a monotonic counter block for one ledger instance.
type LedgerStats struct {
	Batches    int
	Tokens     int
	Hits       int
	Detections int
	Revoked    int
}

type batchEntry struct {
	BatchID   string
	Recipient string
	Count     int
	State     string
	Tokens    []string
	IssuedAt  time.Time
}

// CanaryTokenLedger keeps issued canary tokens, batches and detections.
type CanaryTokenLedger struct {
	mu          sync.Mutex
	limits      LedgerLimits
	now         time.Time
	batches     map[string]*batchEntry
	tokens      map[string]TokenRecord
	byRecipient map[string][]string
	stats       LedgerStats
}

func NewCanaryTokenLedger(limits LedgerLimits) *CanaryTokenLedger {
	return &CanaryTokenLedger{
		limits:      limits,
		batches:     make(map[string]*batchEntry),
		tokens:      make(map[string]TokenRecord),
		byRecipient: make(map[string][]string),
	}
}

func (l *CanaryTokenLedger) SetNow(now time.Time) {
	l.now = now
}

func (l *CanaryTokenLedger) IssueBatch(batchID, recipient string, count int) ([]string, error) {
	return nil, errNotImplemented
}

func (l *CanaryTokenLedger) Tokens(batchID string) []string {
	return nil
}

func (l *CanaryTokenLedger) TokenRecordOf(token string) (TokenRecord, bool) {
	return TokenRecord{}, false
}

func (l *CanaryTokenLedger) Attribute(token string) (Attribution, bool) {
	return Attribution{}, false
}

func (l *CanaryTokenLedger) Detect(sample string) (Detection, error) {
	return Detection{}, errNotImplemented
}

func (l *CanaryTokenLedger) RevokeBatch(batchID string) error {
	return errNotImplemented
}

func (l *CanaryTokenLedger) RevokeToken(token string) error {
	return errNotImplemented
}

func (l *CanaryTokenLedger) BatchState(batchID string) string {
	return ""
}

func (l *CanaryTokenLedger) RecipientBatches(recipient string) []string {
	return nil
}

func (l *CanaryTokenLedger) Extend(token string, until time.Time) error {
	return errNotImplemented
}

func (l *CanaryTokenLedger) Stats() LedgerStats {
	return LedgerStats{}
}

func (l *CanaryTokenLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *CanaryTokenLedger) Restore(data []byte) error {
	return errNotImplemented
}
