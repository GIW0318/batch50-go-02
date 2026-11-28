package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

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
	mu             sync.Mutex
	limits         OutboxLimits
	records        map[int64]*OutboxRecord
	positions      []int64
	byAggSeq       map[string]map[int64]int64
	aggregates     map[string]*aggregateState
	lastPosition   int64
	watermark      int64
	aheadConfirmed map[int64]bool
	pending        int
	totalBytes     int64
}

type aggregateState struct {
	nextSeq        int64
	ackedThrough   int64
	pending        int
	aheadConfirmed map[int64]bool
}

func newAggregateState() *aggregateState {
	return &aggregateState{nextSeq: 1, aheadConfirmed: make(map[int64]bool)}
}

func NewOutboxRelayLedger(limits OutboxLimits) *OutboxRelayLedger {
	return &OutboxRelayLedger{
		limits:         limits,
		records:        make(map[int64]*OutboxRecord),
		byAggSeq:       make(map[string]map[int64]int64),
		aggregates:     make(map[string]*aggregateState),
		aheadConfirmed: make(map[int64]bool),
	}
}

func (l *OutboxRelayLedger) Append(aggregate string, payload []byte, now time.Time) (OutboxRecord, error) {
	if strings.TrimSpace(aggregate) == "" {
		return OutboxRecord{}, ErrBlankAggregate
	}
	if len(payload) == 0 {
		return OutboxRecord{}, ErrEmptyPayload
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.limits.MaxRecords > 0 && len(l.records)+1 > l.limits.MaxRecords {
		return OutboxRecord{}, ErrRecordLimit
	}
	if l.limits.MaxBytes > 0 && l.totalBytes+int64(len(payload)) > l.limits.MaxBytes {
		return OutboxRecord{}, ErrBytesLimit
	}
	agg := l.aggregates[aggregate]
	if agg == nil {
		agg = newAggregateState()
		l.aggregates[aggregate] = agg
	}
	if l.limits.MaxPendingPerAggregate > 0 && agg.pending+1 > l.limits.MaxPendingPerAggregate {
		return OutboxRecord{}, ErrBacklogLimit
	}

	seq := agg.nextSeq
	agg.nextSeq++
	l.lastPosition++
	record := &OutboxRecord{
		ID:        fmt.Sprintf("%s#%d", aggregate, seq),
		Aggregate: aggregate,
		Seq:       seq,
		Position:  l.lastPosition,
		Payload:   append([]byte(nil), payload...),
		CreatedAt: now,
	}
	l.records[record.Position] = record
	l.positions = append(l.positions, record.Position)
	seqIndex := l.byAggSeq[aggregate]
	if seqIndex == nil {
		seqIndex = make(map[int64]int64)
		l.byAggSeq[aggregate] = seqIndex
	}
	seqIndex[seq] = record.Position
	agg.pending++
	l.pending++
	l.totalBytes += int64(len(payload))
	return *record, nil
}

func (l *OutboxRelayLedger) Relay(max int) ([]OutboxRecord, error) {
	if max <= 0 {
		return nil, ErrInvalidLimit
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	batch := make([]OutboxRecord, 0, max)
	for _, position := range l.positions {
		if len(batch) >= max {
			break
		}
		record := l.records[position]
		if record == nil || record.Confirmed {
			continue
		}
		batch = append(batch, *record)
	}
	return batch, nil
}

func (l *OutboxRelayLedger) Ack(aggregate string, seq int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	agg := l.aggregates[aggregate]
	if agg == nil {
		return ErrUnknownRecord
	}
	if seq <= agg.ackedThrough {
		return nil
	}
	seqIndex := l.byAggSeq[aggregate]
	position, ok := seqIndex[seq]
	if !ok {
		return ErrUnknownRecord
	}
	record := l.records[position]
	if record == nil {
		return ErrUnknownRecord
	}
	if record.Confirmed {
		return nil
	}
	record.Confirmed = true
	agg.pending--
	l.pending--

	agg.aheadConfirmed[seq] = true
	for agg.aheadConfirmed[agg.ackedThrough+1] {
		delete(agg.aheadConfirmed, agg.ackedThrough+1)
		agg.ackedThrough++
	}

	l.aheadConfirmed[position] = true
	for l.aheadConfirmed[l.watermark+1] {
		delete(l.aheadConfirmed, l.watermark+1)
		l.watermark++
	}
	return nil
}

func (l *OutboxRelayLedger) Pending(aggregate string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if agg := l.aggregates[aggregate]; agg != nil {
		return agg.pending
	}
	return 0
}

func (l *OutboxRelayLedger) NextSeq(aggregate string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if agg := l.aggregates[aggregate]; agg != nil {
		return agg.nextSeq
	}
	return 1
}

func (l *OutboxRelayLedger) Watermark() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.watermark
}

func (l *OutboxRelayLedger) AckedThrough(aggregate string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if agg := l.aggregates[aggregate]; agg != nil {
		return agg.ackedThrough
	}
	return 0
}

func (l *OutboxRelayLedger) Records() []OutboxRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	records := make([]OutboxRecord, 0, len(l.positions))
	for _, position := range l.positions {
		if record := l.records[position]; record != nil {
			records = append(records, *record)
		}
	}
	return records
}

func (l *OutboxRelayLedger) Cleanup(through int64) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := through
	if l.watermark < cutoff {
		cutoff = l.watermark
	}
	removed := 0
	kept := l.positions[:0]
	for _, position := range l.positions {
		record := l.records[position]
		if record == nil {
			continue
		}
		if record.Confirmed && record.Position <= cutoff {
			delete(l.records, position)
			delete(l.byAggSeq[record.Aggregate], record.Seq)
			l.totalBytes -= int64(len(record.Payload))
			removed++
			continue
		}
		kept = append(kept, position)
	}
	l.positions = kept
	return removed, nil
}

func (l *OutboxRelayLedger) Stats() RelayStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return RelayStats{
		Records:   len(l.records),
		Pending:   l.pending,
		Watermark: l.watermark,
		Bytes:     l.totalBytes,
	}
}

type aggregateSnapshot struct {
	NextSeq      int64 `json:"next_seq"`
	AckedThrough int64 `json:"acked_through"`
}

type ledgerSnapshot struct {
	Watermark    int64                        `json:"watermark"`
	LastPosition int64                        `json:"last_position"`
	Pending      int                          `json:"pending"`
	TotalBytes   int64                        `json:"total_bytes"`
	Aggregates   map[string]aggregateSnapshot `json:"aggregates"`
	Records      []OutboxRecord               `json:"records"`
}

func (l *OutboxRelayLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := ledgerSnapshot{
		Watermark:    l.watermark,
		LastPosition: l.lastPosition,
		Pending:      l.pending,
		TotalBytes:   l.totalBytes,
		Aggregates:   make(map[string]aggregateSnapshot, len(l.aggregates)),
		Records:      make([]OutboxRecord, 0, len(l.positions)),
	}
	for name, agg := range l.aggregates {
		snapshot.Aggregates[name] = aggregateSnapshot{
			NextSeq:      agg.nextSeq,
			AckedThrough: agg.ackedThrough,
		}
	}
	for _, position := range l.positions {
		if record := l.records[position]; record != nil {
			snapshot.Records = append(snapshot.Records, *record)
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *OutboxRelayLedger) Restore(data []byte) error {
	var snapshot ledgerSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Watermark < 0 || snapshot.LastPosition < 0 || snapshot.Pending < 0 || snapshot.TotalBytes < 0 {
		return ErrBadSnapshot
	}

	records := make(map[int64]*OutboxRecord, len(snapshot.Records))
	positions := make([]int64, 0, len(snapshot.Records))
	byAggSeq := make(map[string]map[int64]int64)
	aggregates := make(map[string]*aggregateState, len(snapshot.Aggregates))
	var pending int
	var totalBytes int64
	var maxPosition int64

	for i := range snapshot.Records {
		record := snapshot.Records[i]
		if strings.TrimSpace(record.Aggregate) == "" || len(record.Payload) == 0 {
			return ErrBadSnapshot
		}
		if record.Seq < 1 || record.Position < 1 {
			return ErrBadSnapshot
		}
		if _, exists := records[record.Position]; exists {
			return ErrBadSnapshot
		}
		seqIndex := byAggSeq[record.Aggregate]
		if seqIndex == nil {
			seqIndex = make(map[int64]int64)
			byAggSeq[record.Aggregate] = seqIndex
		}
		if _, exists := seqIndex[record.Seq]; exists {
			return ErrBadSnapshot
		}
		stored := record
		stored.Payload = append([]byte(nil), record.Payload...)
		records[record.Position] = &stored
		positions = append(positions, record.Position)
		seqIndex[record.Seq] = record.Position
		if record.Position > maxPosition {
			maxPosition = record.Position
		}
		if !record.Confirmed {
			pending++
		}
		totalBytes += int64(len(record.Payload))
	}
	if snapshot.LastPosition < maxPosition || snapshot.Watermark > snapshot.LastPosition {
		return ErrBadSnapshot
	}
	if pending != snapshot.Pending || totalBytes != snapshot.TotalBytes {
		return ErrBadSnapshot
	}

	for name, aggSnapshot := range snapshot.Aggregates {
		if strings.TrimSpace(name) == "" || aggSnapshot.NextSeq < 1 || aggSnapshot.AckedThrough < 0 {
			return ErrBadSnapshot
		}
		agg := newAggregateState()
		agg.nextSeq = aggSnapshot.NextSeq
		agg.ackedThrough = aggSnapshot.AckedThrough
		aggregates[name] = agg
	}
	for name, seqIndex := range byAggSeq {
		agg := aggregates[name]
		if agg == nil {
			return ErrBadSnapshot
		}
		var maxSeq int64
		for seq, position := range seqIndex {
			if seq > maxSeq {
				maxSeq = seq
			}
			if records[position].Confirmed {
				continue
			}
			agg.pending++
		}
		if agg.nextSeq <= maxSeq {
			return ErrBadSnapshot
		}
	}

	sort.Slice(positions, func(i, j int) bool { return positions[i] < positions[j] })

	aheadConfirmed := make(map[int64]bool)
	for _, position := range positions {
		record := records[position]
		if record.Confirmed && record.Position > snapshot.Watermark {
			aheadConfirmed[position] = true
		}
		agg := aggregates[record.Aggregate]
		if record.Confirmed && record.Seq > agg.ackedThrough {
			agg.aheadConfirmed[record.Seq] = true
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = records
	l.positions = positions
	l.byAggSeq = byAggSeq
	l.aggregates = aggregates
	l.lastPosition = snapshot.LastPosition
	l.watermark = snapshot.Watermark
	l.aheadConfirmed = aheadConfirmed
	l.pending = pending
	l.totalBytes = totalBytes
	return nil
}
