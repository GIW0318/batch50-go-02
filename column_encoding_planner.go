package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	EncodingPlain      = "plain"
	EncodingDictionary = "dictionary"
	EncodingRLE        = "rle"
	EncodingDelta      = "delta"
	EncodingBitPack    = "bitpack"
)

var (
	ErrEmptyColumn     = errors.New("column name is required")
	ErrNoRows          = errors.New("column has no rows")
	ErrInvalidBudget   = errors.New("budget must be positive")
	ErrBlockTooLarge   = errors.New("block has too many columns")
	ErrUnknownEncoding = errors.New("unknown encoding")
	ErrBudgetTooSmall  = errors.New("budget cannot hold the block")
	ErrBadSnapshot     = errors.New("invalid planner snapshot")
)

type Column struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
	Nulls  int      `json:"nulls"`
}

type ColumnStats struct {
	Name      string `json:"name"`
	Rows      int    `json:"rows"`
	Distinct  int    `json:"distinct"`
	Runs      int    `json:"runs"`
	MaxRun    int    `json:"max_run"`
	SumLen    int    `json:"sum_len"`
	Nulls     int    `json:"nulls"`
	MinWidth  int    `json:"min_width"`
	Numeric   bool   `json:"numeric"`
	NullRatio int    `json:"null_ratio"`
}

type EncodingChoice struct {
	Column   string `json:"column"`
	Encoding string `json:"encoding"`
	Bytes    int    `json:"bytes"`
}

type BlockPlan struct {
	Columns    []EncodingChoice `json:"columns"`
	TotalBytes int              `json:"total_bytes"`
	Budget     int              `json:"budget"`
	Fallbacks  int              `json:"fallbacks"`
}

type PlanLimits struct {
	MaxColumns int `json:"max_columns"`
}

type ColumnEncodingPlanner struct {
	limits PlanLimits
}

func NewColumnEncodingPlanner(limits PlanLimits) *ColumnEncodingPlanner {
	return &ColumnEncodingPlanner{limits: limits}
}

func (p *ColumnEncodingPlanner) Analyze(col Column) (ColumnStats, error) {
	return ColumnStats{}, errNotImplemented
}

func (p *ColumnEncodingPlanner) ChooseEncoding(stats ColumnStats) (string, error) {
	return "", errNotImplemented
}

func (p *ColumnEncodingPlanner) EstimateBytes(encoding string, stats ColumnStats) (int, error) {
	return 0, errNotImplemented
}

func (p *ColumnEncodingPlanner) Plan(columns []Column, budget int) (BlockPlan, error) {
	return BlockPlan{}, errNotImplemented
}

func (p *ColumnEncodingPlanner) ColumnChoice(plan BlockPlan, name string) (EncodingChoice, bool) {
	return EncodingChoice{}, false
}

func (p *ColumnEncodingPlanner) Encodings() []string { return nil }

func (p *ColumnEncodingPlanner) PlanCount() int { return 0 }

func (p *ColumnEncodingPlanner) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (p *ColumnEncodingPlanner) Restore(data []byte) error { return errNotImplemented }

func (p *ColumnEncodingPlanner) Reset() error { return errNotImplemented }
