package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyKey        = errors.New("key is required")
	ErrInvalidCount    = errors.New("count must be positive")
	ErrInvalidCapacity = errors.New("capacity must be positive")
	ErrInvalidK        = errors.New("k must be positive")
	ErrInvalidMerge    = errors.New("merge source is invalid")
	ErrMergeLimit      = errors.New("merge limit reached")
	ErrInvalidFactor   = errors.New("decay factor must be positive")
	ErrDecayLimit      = errors.New("decay limit reached")
	ErrBadSnapshot     = errors.New("invalid tracker snapshot")
)

type Counter struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
	Error int64  `json:"error"`
}

type TrackerLimits struct {
	Capacity  int `json:"capacity"`
	MaxMerges int `json:"max_merges"`
	MaxDecays int `json:"max_decays"`
}

type HeavyHitterTracker struct {
	shardID string
	limits  TrackerLimits
}

func NewHeavyHitterTracker(shardID string, limits TrackerLimits) *HeavyHitterTracker {
	return &HeavyHitterTracker{shardID: shardID, limits: limits}
}

func (t *HeavyHitterTracker) Add(key string, n int64) error { return errNotImplemented }

func (t *HeavyHitterTracker) Estimate(key string) (int64, int64) { return 0, 0 }

func (t *HeavyHitterTracker) Total() int64 { return 0 }

func (t *HeavyHitterTracker) Distinct() int { return 0 }

func (t *HeavyHitterTracker) TopK(k int) ([]Counter, error) { return nil, errNotImplemented }

func (t *HeavyHitterTracker) Merge(other *HeavyHitterTracker) error { return errNotImplemented }

func (t *HeavyHitterTracker) Decay(factor int64) error { return errNotImplemented }

func (t *HeavyHitterTracker) Evictions() int { return 0 }

func (t *HeavyHitterTracker) MergeCount() int { return 0 }

func (t *HeavyHitterTracker) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (t *HeavyHitterTracker) Restore(data []byte) error { return errNotImplemented }

func (t *HeavyHitterTracker) Reset() error { return errNotImplemented }
