package task

import (
	"encoding/json"
	"errors"
	"sync"
)

var (
	ErrInvalidConfig      = errors.New("invalid pyramid config")
	ErrLevelOutOfRange    = errors.New("level out of range")
	ErrRangeInvalid       = errors.New("invalid bucket range")
	ErrInvalidSampleCount = errors.New("invalid sample count")
	ErrTrimBeyond         = errors.New("trim exceeds sample count")
	ErrBadSnapshot        = errors.New("invalid waveform snapshot")
)

const (
	minFanout     = 2
	minLevelCount = 1
	maxLevelCount = 8
)

// PeakBucket is the min/max aggregate of one waveform bucket.
type PeakBucket struct {
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Count int     `json:"count"`
}

// WaveformPeakPyramid stores several aggregation levels of a sample stream.
type WaveformPeakPyramid struct {
	mu      sync.RWMutex
	fanout  int
	levels  int
	samples int
	raw     []float64
	peaks   [][]PeakBucket
}

type snapshotPayload struct {
	Fanout  int            `json:"fanout"`
	Levels  int            `json:"levels"`
	Samples int            `json:"samples"`
	Peaks   [][]PeakBucket `json:"peaks"`
}

// NewWaveformPeakPyramid creates a pyramid with a fixed fanout and level count.
// No partial level set is ever produced for an invalid configuration.
func NewWaveformPeakPyramid(fanout, levels int) (*WaveformPeakPyramid, error) {
	if fanout < minFanout || levels < minLevelCount || levels > maxLevelCount {
		return nil, ErrInvalidConfig
	}
	return &WaveformPeakPyramid{
		fanout: fanout,
		levels: levels,
		peaks:  make([][]PeakBucket, levels),
	}, nil
}

func (p *WaveformPeakPyramid) aggregateLevel0(samples []float64) []PeakBucket {
	bucketCount := (len(samples) + p.fanout - 1) / p.fanout
	buckets := make([]PeakBucket, bucketCount)
	for index, value := range samples {
		bucket := &buckets[index/p.fanout]
		if bucket.Count == 0 {
			bucket.Min = value
			bucket.Max = value
		} else {
			if value < bucket.Min {
				bucket.Min = value
			}
			if value > bucket.Max {
				bucket.Max = value
			}
		}
		bucket.Count++
	}
	return buckets
}

func peakBucketsEqual(a, b PeakBucket) bool {
	return a.Min == b.Min && a.Max == b.Max && a.Count == b.Count
}

func mergePeakBuckets(part []PeakBucket) PeakBucket {
	merged := PeakBucket{}
	for _, bucket := range part {
		if bucket.Count == 0 {
			continue
		}
		if merged.Count == 0 {
			merged.Min = bucket.Min
			merged.Max = bucket.Max
		} else {
			if bucket.Min < merged.Min {
				merged.Min = bucket.Min
			}
			if bucket.Max > merged.Max {
				merged.Max = bucket.Max
			}
		}
		merged.Count += bucket.Count
	}
	return merged
}

func (p *WaveformPeakPyramid) aggregateUpperLevel(lower []PeakBucket) []PeakBucket {
	bucketCount := (len(lower) + p.fanout - 1) / p.fanout
	buckets := make([]PeakBucket, bucketCount)
	for bucket := range buckets {
		start := bucket * p.fanout
		end := start + p.fanout
		if end > len(lower) {
			end = len(lower)
		}
		buckets[bucket] = mergePeakBuckets(lower[start:end])
	}
	return buckets
}

func (p *WaveformPeakPyramid) rebuildLocked(samples []float64) {
	peaks := make([][]PeakBucket, p.levels)
	peaks[0] = p.aggregateLevel0(samples)
	for level := 1; level < p.levels; level++ {
		peaks[level] = p.aggregateUpperLevel(peaks[level-1])
	}
	p.peaks = peaks
}

// Build fully rebuilds every level from the supplied samples in input order.
func (p *WaveformPeakPyramid) Build(samples []float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	stored := make([]float64, len(samples))
	copy(stored, samples)
	p.raw = stored
	p.samples = len(stored)
	p.rebuildLocked(stored)
	return nil
}

// Append folds new samples into the affected tail buckets only; the result is
// identical to rebuilding from old and new samples together.
func (p *WaveformPeakPyramid) Append(samples []float64) error {
	if len(samples) == 0 {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	extended := make([]float64, len(p.raw), len(p.raw)+len(samples))
	copy(extended, p.raw)
	extended = append(extended, samples...)
	p.raw = extended
	p.samples = len(extended)

	if len(p.peaks[0]) == 0 {
		p.rebuildLocked(extended)
		return nil
	}

	level0 := p.peaks[0]
	oldBucketCount := len(level0)
	firstAffected := oldBucketCount - 1
	firstNewSample := p.samples - len(samples)
	for offset, value := range samples {
		sampleIndex := firstNewSample + offset
		bucketIndex := sampleIndex / p.fanout
		if bucketIndex == len(level0) {
			level0 = append(level0, PeakBucket{})
		}
		bucket := &level0[bucketIndex]
		if bucket.Count == 0 {
			bucket.Min = value
			bucket.Max = value
		} else {
			if value < bucket.Min {
				bucket.Min = value
			}
			if value > bucket.Max {
				bucket.Max = value
			}
		}
		bucket.Count++
	}
	p.peaks[0] = level0

	affected := firstAffected
	for level := 1; level < p.levels; level++ {
		lower := p.peaks[level-1]
		current := p.peaks[level]
		firstParent := affected / p.fanout
		lastParent := (len(lower) - 1) / p.fanout
		for len(current) <= lastParent {
			current = append(current, PeakBucket{})
		}
		for parent := firstParent; parent <= lastParent; parent++ {
			start := parent * p.fanout
			end := start + p.fanout
			if end > len(lower) {
				end = len(lower)
			}
			current[parent] = mergePeakBuckets(lower[start:end])
		}
		p.peaks[level] = current
		affected = firstParent
	}
	return nil
}

// Level returns a defensive copy of one level so callers can never observe a
// half-published frame or mutate pyramid state.
func (p *WaveformPeakPyramid) Level(level int) ([]PeakBucket, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if level < 0 || level >= p.levels {
		return nil, ErrLevelOutOfRange
	}
	buckets := p.peaks[level]
	copied := make([]PeakBucket, len(buckets))
	copy(copied, buckets)
	return copied, nil
}

// LevelCount returns the fixed configured number of levels.
func (p *WaveformPeakPyramid) LevelCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.levels
}

// BucketAt returns one bucket; out-of-range level or bucket yields false.
func (p *WaveformPeakPyramid) BucketAt(level, bucket int) (PeakBucket, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if level < 0 || level >= p.levels || bucket < 0 {
		return PeakBucket{}, false
	}
	buckets := p.peaks[level]
	if bucket >= len(buckets) {
		return PeakBucket{}, false
	}
	return buckets[bucket], true
}

// Range merges the closed interval [from, to] of one level into one bucket.
func (p *WaveformPeakPyramid) Range(level, from, to int) (PeakBucket, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if level < 0 || level >= p.levels {
		return PeakBucket{}, ErrLevelOutOfRange
	}
	buckets := p.peaks[level]
	if from < 0 || to < 0 || from >= len(buckets) || to >= len(buckets) || from > to {
		return PeakBucket{}, ErrRangeInvalid
	}
	return mergePeakBuckets(buckets[from : to+1]), nil
}

// Trim shrinks every level together. A non-boundary length keeps the enclosing
// whole tail bucket, so all levels converge on the same bucket boundaries.
func (p *WaveformPeakPyramid) Trim(sampleCount int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if sampleCount < 0 {
		return ErrInvalidSampleCount
	}
	if sampleCount > p.samples {
		return ErrTrimBeyond
	}

	if len(p.raw) > sampleCount {
		trimmed := make([]float64, sampleCount)
		copy(trimmed, p.raw[:sampleCount])
		p.raw = trimmed
	}
	p.samples = sampleCount

	keep := (sampleCount + p.fanout - 1) / p.fanout
	for level := 0; level < p.levels; level++ {
		if keep < len(p.peaks[level]) {
			p.peaks[level] = p.peaks[level][:keep]
		}
		if level > 0 {
			current := p.peaks[level]
			lower := p.peaks[level-1]
			if len(current) > 0 {
				lastParent := len(current) - 1
				start := lastParent * p.fanout
				end := start + p.fanout
				if end > len(lower) {
					end = len(lower)
				}
				current[lastParent] = mergePeakBuckets(lower[start:end])
			}
		}
		keep = (keep + p.fanout - 1) / p.fanout
	}
	return nil
}

// Samples returns the current number of samples.
func (p *WaveformPeakPyramid) Samples() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.samples
}

// Reset removes all samples and buckets while retaining the configuration.
func (p *WaveformPeakPyramid) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.raw = nil
	p.samples = 0
	for level := range p.peaks {
		p.peaks[level] = p.peaks[level][:0]
	}
	return nil
}

// Snapshot serializes configuration, sample count and every level.
func (p *WaveformPeakPyramid) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	payload := snapshotPayload{
		Fanout:  p.fanout,
		Levels:  p.levels,
		Samples: p.samples,
		Peaks:   make([][]PeakBucket, len(p.peaks)),
	}
	for level, buckets := range p.peaks {
		copied := make([]PeakBucket, len(buckets))
		copy(copied, buckets)
		payload.Peaks[level] = copied
	}
	return json.Marshal(payload)
}

// Restore replaces the whole pyramid atomically; a corrupt snapshot leaves the
// current valid state untouched.
func (p *WaveformPeakPyramid) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}

	p.mu.RLock()
	expectedFanout := p.fanout
	expectedLevels := p.levels
	p.mu.RUnlock()

	if payload.Fanout != expectedFanout || payload.Levels != expectedLevels {
		return ErrBadSnapshot
	}
	if payload.Samples < 0 || len(payload.Peaks) != payload.Levels {
		return ErrBadSnapshot
	}

	expectedLevel0 := (payload.Samples + payload.Fanout - 1) / payload.Fanout
	if len(payload.Peaks[0]) != expectedLevel0 {
		return ErrBadSnapshot
	}

	for level := range payload.Peaks {
		for _, bucket := range payload.Peaks[level] {
			if bucket.Count < 0 || (bucket.Count == 0 && (bucket.Min != 0 || bucket.Max != 0)) {
				return ErrBadSnapshot
			}
			if bucket.Count > 0 && bucket.Min > bucket.Max {
				return ErrBadSnapshot
			}
		}
		if level == 0 {
			continue
		}
		lower := payload.Peaks[level-1]
		expectedCount := (len(lower) + payload.Fanout - 1) / payload.Fanout
		if len(payload.Peaks[level]) != expectedCount {
			return ErrBadSnapshot
		}
		for index, bucket := range payload.Peaks[level] {
			start := index * payload.Fanout
			end := start + payload.Fanout
			if end > len(lower) {
				end = len(lower)
			}
			if !peakBucketsEqual(bucket, mergePeakBuckets(lower[start:end])) {
				return ErrBadSnapshot
			}
		}
	}

	totalCount := 0
	for _, bucket := range payload.Peaks[0] {
		totalCount += bucket.Count
	}
	if totalCount != payload.Samples {
		return ErrBadSnapshot
	}

	peaks := make([][]PeakBucket, payload.Levels)
	for level, buckets := range payload.Peaks {
		copied := make([]PeakBucket, len(buckets))
		copy(copied, buckets)
		peaks[level] = copied
	}

	p.mu.Lock()
	p.samples = payload.Samples
	p.peaks = peaks
	p.raw = nil
	p.mu.Unlock()
	return nil
}
