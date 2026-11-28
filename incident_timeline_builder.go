package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrSourceRequired = errors.New("source id is required")
	ErrSourceExists   = errors.New("source already registered")
	ErrSourceLimit    = errors.New("source limit reached")
	ErrSourceUnknown  = errors.New("source not found")
	ErrAnchorRequired = errors.New("anchor id and source id are required")
	ErrAnchorNotFound = errors.New("anchor not found")
	ErrEventRequired  = errors.New("event id, batch id and source id are required")
	ErrEventLimit     = errors.New("event limit reached")
	ErrBatchRequired  = errors.New("batch id is required")
	ErrExportLimit    = errors.New("export limit out of range")
	ErrBadSnapshot    = errors.New("invalid timeline snapshot")
)

// TimelineConfig carries event, source and export limits.
type TimelineConfig struct {
	MaxEvents    int
	MaxSources   int
	MaxExport    int
	GapThreshold time.Duration
}

// Source is one incident event producer with a stable priority.
type Source struct {
	ID       string
	Priority int
}

// Anchor is a confirmed event used to estimate a source clock offset.
type Anchor struct {
	ID       string
	SourceID string
	Observed time.Time
	Actual   time.Time
}

// Event is one raw incident event observed on a source clock.
type Event struct {
	ID       string
	BatchID  string
	SourceID string
	Observed time.Time
	Payload  string
}

// TimelineEntry is one corrected event or one explicit gap marker.
type TimelineEntry struct {
	EventID   string
	SourceID  string
	Corrected time.Time
	Observed  time.Time
	Priority  int
	GapBefore time.Duration
	IsGap     bool
}

// Timeline is the merged view of one incident batch.
type Timeline struct {
	BatchID   string
	Entries   []TimelineEntry
	Untrusted []string
	GapCount  int
}

// IncidentTimelineBuilder corrects multi-source clocks, merges duplicate
// events and marks explicit time gaps.
type IncidentTimelineBuilder struct {
	cfg TimelineConfig
	mu  sync.Mutex
}

func NewIncidentTimelineBuilder(cfg TimelineConfig) *IncidentTimelineBuilder {
	return &IncidentTimelineBuilder{cfg: cfg}
}

func (b *IncidentTimelineBuilder) AddSource(s Source) error {
	return errNotImplemented
}

func (b *IncidentTimelineBuilder) RecordAnchor(a Anchor) (time.Duration, error) {
	return 0, errNotImplemented
}

func (b *IncidentTimelineBuilder) RetractAnchor(anchorID string) error {
	return errNotImplemented
}

func (b *IncidentTimelineBuilder) Ingest(e Event) error {
	return errNotImplemented
}

func (b *IncidentTimelineBuilder) Build(batchID string) (Timeline, error) {
	return Timeline{}, errNotImplemented
}

func (b *IncidentTimelineBuilder) Export(batchID string, limit int) ([]TimelineEntry, error) {
	return nil, errNotImplemented
}

func (b *IncidentTimelineBuilder) Offset(sourceID string) (time.Duration, error) {
	return 0, errNotImplemented
}

func (b *IncidentTimelineBuilder) Trusted(sourceID string) bool {
	return false
}

func (b *IncidentTimelineBuilder) Count(batchID string) int {
	return 0
}

func (b *IncidentTimelineBuilder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (b *IncidentTimelineBuilder) Restore(data []byte) error {
	return errNotImplemented
}
