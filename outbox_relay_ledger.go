package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankAggregate = errors.New("aggregate is required")
	ErrEmptyPayload   = errors.New("payload is required")
	ErrRecordLimit    = errors.New("outbox record limit reached")
	ErrBytesLimit     = errors.New("outbox byte limit reached")
	ErrBacklogLimit   = errors.New("aggregate backlog limit reached")
	ErrInvalidLimit   = errors.New("invalid relay limit")
	ErrUnknownRecord  = errors.New("outbox record not found")
	ErrBadSnapshot    = errors.New("invalid outbox snapshot")
)

type OutboxLimits struct {
	MaxRecords             int
	MaxBytes               int64
	MaxPendingPerAggregate int
}

type OutboxRecord struct {
	ID        string    `json:"id"`
	Aggregate string    `json:"aggregate"`
	Seq       int64     `json:"seq"`
	Position  int64     `json:"position"`
	Payload   []byte    `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
	Confirmed bool      `json:"confirmed"`
}

type RelayStats struct {
	Records   int   `json:"records"`
	Pending   int   `json:"pending"`
	Watermark int64 `json:"watermark"`
	Bytes     int64 `json:"bytes"`
}

type OutboxRelayLedger struct {
	mu        sync.Mutex
	limits    OutboxLimits
	records   []OutboxRecord
	watermark int64
}

func NewOutboxRelayLedger(limits OutboxLimits) *OutboxRelayLedger {
	return &OutboxRelayLedger{limits: limits}
}

func (l *OutboxRelayLedger) Append(aggregate string, payload []byte, now time.Time) (OutboxRecord, error) {
	return OutboxRecord{}, errNotImplemented
}

func (l *OutboxRelayLedger) Relay(max int) ([]OutboxRecord, error) {
	return nil, errNotImplemented
}

func (l *OutboxRelayLedger) Ack(aggregate string, seq int64) error {
	return errNotImplemented
}

func (l *OutboxRelayLedger) Pending(aggregate string) int {
	return 0
}

func (l *OutboxRelayLedger) NextSeq(aggregate string) int64 {
	return 0
}

func (l *OutboxRelayLedger) Watermark() int64 {
	return 0
}

func (l *OutboxRelayLedger) AckedThrough(aggregate string) int64 {
	return 0
}

func (l *OutboxRelayLedger) Records() []OutboxRecord {
	return nil
}

func (l *OutboxRelayLedger) Cleanup(through int64) (int, error) {
	return 0, errNotImplemented
}

func (l *OutboxRelayLedger) Stats() RelayStats {
	return RelayStats{}
}

func (l *OutboxRelayLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *OutboxRelayLedger) Restore(data []byte) error {
	return errNotImplemented
}
