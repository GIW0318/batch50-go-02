package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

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
	return &HistogramMergeLedger{
		limits: limits,
		sets:   make(map[string]*ledgerSet),
	}
}

func (l *HistogramMergeLedger) Define(name string, bounds []float64) error {
	if strings.TrimSpace(name) == "" {
		return ErrBlankName
	}
	if !validBounds(bounds) {
		return ErrInvalidBounds
	}

	copied := append([]float64(nil), bounds...)

	l.mu.Lock()
	defer l.mu.Unlock()

	if existing, ok := l.sets[name]; ok {
		if sameBounds(existing.bounds, copied) {
			return nil
		}
		return ErrBoundsConflict
	}
	if len(copied) > l.limits.MaxBuckets {
		return ErrBucketLimit
	}
	if len(l.sets) >= l.limits.MaxHistograms {
		return ErrHistogramLimit
	}
	if l.sets == nil {
		l.sets = make(map[string]*ledgerSet)
	}

	l.sets[name] = &ledgerSet{
		bounds: copied,
		counts: make([]int64, len(copied)),
		high:   make([]int64, len(copied)),
	}
	return nil
}

func (l *HistogramMergeLedger) Observe(name string, v float64) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.sets[name]
	if !ok {
		return ErrUnknownHistogram
	}
	if !isFinite(v) {
		return ErrInvalidValue
	}
	if v < set.bounds[0] {
		return ErrValueOutOfRange
	}

	index := sort.Search(len(set.bounds), func(i int) bool {
		return set.bounds[i] > v
	}) - 1
	set.counts[index]++
	set.total++
	set.sum += v
	return nil
}

func (l *HistogramMergeLedger) Merge(name string, other Snapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.sets[name]
	if !ok {
		return ErrUnknownHistogram
	}
	if (other.Name != "" && other.Name != name) ||
		!sameBounds(set.bounds, other.Bounds) ||
		len(other.Counts) != len(set.bounds) {
		return ErrBucketMismatch
	}
	if !isFinite(other.Sum) {
		return ErrInvalidValue
	}

	var totalDelta int64
	var sumDelta float64
	for i, count := range other.Counts {
		if count > set.high[i] {
			delta := count - set.high[i]
			set.counts[i] += delta
			set.high[i] = count
			totalDelta += delta
		}
	}
	if other.Sum > set.sumHigh {
		sumDelta = other.Sum - set.sumHigh
		set.sumHigh = other.Sum
	}
	set.total += totalDelta
	set.sum += sumDelta
	return nil
}

func (l *HistogramMergeLedger) Quantile(name string, q float64) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.sets[name]
	if !ok {
		return 0, ErrUnknownHistogram
	}
	if !(q >= 0 && q <= 1) {
		return 0, ErrInvalidQuantile
	}
	if set.total == 0 {
		return 0, ErrEmptyHistogram
	}
	if q == 1 {
		return set.bounds[len(set.bounds)-1], nil
	}

	target := q * float64(set.total)
	var cumulative int64
	for i, count := range set.counts {
		if count == 0 {
			continue
		}
		next := cumulative + count
		if float64(next) >= target {
			if i == len(set.bounds)-1 {
				return set.bounds[i], nil
			}
			fraction := (target - float64(cumulative)) / float64(count)
			return set.bounds[i] + fraction*(set.bounds[i+1]-set.bounds[i]), nil
		}
		cumulative = next
	}

	return set.bounds[len(set.bounds)-1], nil
}

func (l *HistogramMergeLedger) Count(name string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	if set, ok := l.sets[name]; ok {
		return set.total
	}
	return 0
}

func (l *HistogramMergeLedger) Sum(name string) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	if set, ok := l.sets[name]; ok {
		return set.sum
	}
	return 0
}

func (l *HistogramMergeLedger) Buckets(name string) []Bucket {
	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.sets[name]
	if !ok {
		return nil
	}
	buckets := make([]Bucket, len(set.bounds))
	for i, lower := range set.bounds {
		upper := math.Inf(1)
		if i+1 < len(set.bounds) {
			upper = set.bounds[i+1]
		}
		buckets[i] = Bucket{
			Lower: lower,
			Upper: upper,
			Count: set.counts[i],
		}
	}
	return buckets
}

func (l *HistogramMergeLedger) Reset(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.sets[name]
	if !ok {
		return ErrUnknownHistogram
	}
	for i := range set.counts {
		set.counts[i] = 0
		set.high[i] = 0
	}
	set.total = 0
	set.sum = 0
	set.sumHigh = 0
	return nil
}

func (l *HistogramMergeLedger) Names() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	names := make([]string, 0, len(l.sets))
	for name := range l.sets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (l *HistogramMergeLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	doc := ledgerSnapshot{
		Version:    ledgerSnapshotVersion,
		Histograms: make([]histogramSnapshot, 0, len(l.sets)),
	}
	names := make([]string, 0, len(l.sets))
	for name := range l.sets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		set := l.sets[name]
		doc.Histograms = append(doc.Histograms, histogramSnapshot{
			Name:    name,
			Bounds:  append([]float64(nil), set.bounds...),
			Counts:  append([]int64(nil), set.counts...),
			High:    append([]int64(nil), set.high...),
			Total:   set.total,
			Sum:     set.sum,
			SumHigh: set.sumHigh,
		})
	}
	return json.Marshal(doc)
}

func (l *HistogramMergeLedger) Restore(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var doc ledgerSnapshot
	if err := json.Unmarshal(data, &doc); err != nil || doc.Version != ledgerSnapshotVersion {
		return ErrBadSnapshot
	}

	if len(doc.Histograms) > l.limits.MaxHistograms {
		return ErrBadSnapshot
	}
	restored := make(map[string]*ledgerSet, len(doc.Histograms))
	for _, saved := range doc.Histograms {
		if strings.TrimSpace(saved.Name) == "" || !validBounds(saved.Bounds) ||
			len(saved.Bounds) > l.limits.MaxBuckets ||
			len(saved.Counts) != len(saved.Bounds) ||
			len(saved.High) != len(saved.Bounds) ||
			saved.Total < 0 || !isFinite(saved.Sum) || !isFinite(saved.SumHigh) {
			return ErrBadSnapshot
		}
		if _, exists := restored[saved.Name]; exists {
			return ErrBadSnapshot
		}

		var total int64
		for i, count := range saved.Counts {
			if count < 0 || saved.High[i] < 0 || saved.High[i] > count {
				return ErrBadSnapshot
			}
			total += count
		}
		if total != saved.Total {
			return ErrBadSnapshot
		}

		restored[saved.Name] = &ledgerSet{
			bounds:  append([]float64(nil), saved.Bounds...),
			counts:  append([]int64(nil), saved.Counts...),
			high:    append([]int64(nil), saved.High...),
			total:   saved.Total,
			sum:     saved.Sum,
			sumHigh: saved.SumHigh,
		}
	}
	l.sets = restored
	return nil
}

const ledgerSnapshotVersion = 1

type ledgerSnapshot struct {
	Version    int                 `json:"version"`
	Histograms []histogramSnapshot `json:"histograms"`
}

type histogramSnapshot struct {
	Name    string    `json:"name"`
	Bounds  []float64 `json:"bounds"`
	Counts  []int64   `json:"counts"`
	High    []int64   `json:"high"`
	Total   int64     `json:"total"`
	Sum     float64   `json:"sum"`
	SumHigh float64   `json:"sum_high"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validBounds(bounds []float64) bool {
	if len(bounds) < 2 {
		return false
	}
	for i, bound := range bounds {
		if !isFinite(bound) || (i > 0 && bound <= bounds[i-1]) {
			return false
		}
	}
	return true
}

func sameBounds(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
