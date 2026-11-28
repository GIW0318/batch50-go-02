package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankName        = errors.New("histogram name is required")
	ErrInvalidBounds    = errors.New("bounds must be finite and strictly increasing")
	ErrBucketLimit      = errors.New("bucket limit reached")
	ErrHistogramLimit   = errors.New("histogram limit reached")
	ErrUnknownHistogram = errors.New("histogram not found")
	ErrBoundsConflict   = errors.New("bounds conflict with the registered histogram")
	ErrValueOutOfRange  = errors.New("value is below the first bound")
	ErrInvalidValue     = errors.New("value must be finite")
	ErrInvalidQuantile  = errors.New("quantile must be between 0 and 1")
	ErrEmptyHistogram   = errors.New("histogram has no observations")
	ErrBucketMismatch   = errors.New("bucket bounds do not match")
	ErrBadSnapshot      = errors.New("invalid histogram ledger snapshot")
)

// Limits caps how much bookkeeping a single ledger may hold.
type Limits struct {
	MaxHistograms int
	MaxBuckets    int
}

// Bucket is one interval of a histogram. Lower is inclusive and Upper is
// exclusive; the last bucket of every histogram has an infinite upper bound.
type Bucket struct {
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
	Count int64   `json:"count"`
}

// Snapshot is the cumulative report of a single histogram as published by one
// source. Counts holds the per-bucket cumulative value reported by that source.
type Snapshot struct {
	Name   string    `json:"name"`
	Bounds []float64 `json:"bounds"`
	Counts []int64   `json:"counts"`
	Total  int64     `json:"total"`
	Sum    float64   `json:"sum"`
}

// HistogramMergeLedger keeps a set of bucketed histograms that can be observed,
// merged from cumulative snapshots, queried for quantiles and restored.
type HistogramMergeLedger struct {
	mu     sync.Mutex
	limits Limits
	sets   map[string]*ledgerSet
}

type ledgerSet struct {
	bounds  []float64
	counts  []int64
	high    []int64
	total   int64
	sum     float64
	sumHigh float64
}

func NewHistogramMergeLedger(limits Limits) *HistogramMergeLedger {
	return &HistogramMergeLedger{limits: limits}
}

func (l *HistogramMergeLedger) Define(name string, bounds []float64) error {
	return errNotImplemented
}

func (l *HistogramMergeLedger) Observe(name string, v float64) error {
	return errNotImplemented
}

func (l *HistogramMergeLedger) Merge(name string, other Snapshot) error {
	return errNotImplemented
}

func (l *HistogramMergeLedger) Quantile(name string, q float64) (float64, error) {
	return 0, errNotImplemented
}

func (l *HistogramMergeLedger) Count(name string) int64 {
	return 0
}

func (l *HistogramMergeLedger) Sum(name string) float64 {
	return 0
}

func (l *HistogramMergeLedger) Buckets(name string) []Bucket {
	return nil
}

func (l *HistogramMergeLedger) Reset(name string) error {
	return errNotImplemented
}

func (l *HistogramMergeLedger) Names() []string {
	return nil
}

func (l *HistogramMergeLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *HistogramMergeLedger) Restore(data []byte) error {
	return errNotImplemented
}
