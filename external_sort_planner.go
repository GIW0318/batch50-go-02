package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyKey       = errors.New("record key is required")
	ErrInvalidSeq     = errors.New("record sequence must not be negative")
	ErrRecordTooLarge = errors.New("record exceeds memory budget")
	ErrMemoryBudget   = errors.New("memory budget must be positive")
	ErrTempBudget     = errors.New("temp bytes exceed budget")
	ErrRunLimit       = errors.New("run count exceeds limit")
	ErrFanInExceeded  = errors.New("merge fan-in exceeded")
	ErrUnknownRun     = errors.New("unknown run id")
	ErrUnknownLevel   = errors.New("unknown merge level")
	ErrBadSnapshot    = errors.New("invalid planner snapshot")
)

type Record struct {
	Key     string `json:"key"`
	Seq     int64  `json:"seq"`
	Payload string `json:"payload"`
	Bytes   int    `json:"bytes"`
}

type SortLimits struct {
	MemoryBytes    int `json:"memory_bytes"`
	MaxFanIn       int `json:"max_fan_in"`
	MaxRuns        int `json:"max_runs"`
	TempBytesLimit int `json:"temp_bytes_limit"`
}

type Run struct {
	ID       int    `json:"id"`
	StartKey string `json:"start_key"`
	EndKey   string `json:"end_key"`
	Count    int    `json:"count"`
	Bytes    int    `json:"bytes"`
}

type SortPlan struct {
	Runs        []Run `json:"runs"`
	MergePasses int   `json:"merge_passes"`
	TotalBytes  int   `json:"total_bytes"`
	Records     int   `json:"records"`
}

type ExternalSortPlanner struct {
	limits SortLimits
}

func NewExternalSortPlanner(limits SortLimits) *ExternalSortPlanner {
	return &ExternalSortPlanner{limits: limits}
}

func (p *ExternalSortPlanner) Plan(records []Record) (SortPlan, error) {
	return SortPlan{}, errNotImplemented
}

func (p *ExternalSortPlanner) Runs() []Run { return nil }

func (p *ExternalSortPlanner) MergePasses() int { return 0 }

func (p *ExternalSortPlanner) MergeLevel(level int) ([][]int, error) { return nil, errNotImplemented }

func (p *ExternalSortPlanner) MergeBatch(runIDs []int) ([]Record, error) {
	return nil, errNotImplemented
}

func (p *ExternalSortPlanner) SortedKeys() []string { return nil }

func (p *ExternalSortPlanner) RunFor(seq int64) (Run, bool) { return Run{}, false }

func (p *ExternalSortPlanner) TempBytes() int { return 0 }

func (p *ExternalSortPlanner) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (p *ExternalSortPlanner) Restore(data []byte) error { return errNotImplemented }

func (p *ExternalSortPlanner) Reset() error { return errNotImplemented }
