package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrNoHeader           = errors.New("header row is required")
	ErrRaggedRows         = errors.New("row width does not match the header")
	ErrColumnLimit        = errors.New("column limit reached")
	ErrCellTooLong        = errors.New("cell exceeds the length limit")
	ErrUnknownColumn      = errors.New("column not found")
	ErrInvalidType        = errors.New("unknown column type")
	ErrNoDowngrade        = errors.New("column type cannot be narrowed")
	ErrInvalidSampleLimit = errors.New("sample limit must be positive")
	ErrBadValue           = errors.New("value does not match the column type")
	ErrNoSchema           = errors.New("no schema has been inferred")
	ErrBadSnapshot        = errors.New("invalid planner snapshot")
)

type ColumnType int

const (
	ColumnInt ColumnType = iota
	ColumnDecimal
	ColumnBool
	ColumnDateTime
	ColumnString
)

func (t ColumnType) String() string { return "" }

// Column is one inferred column of the schema.
type Column struct {
	Name    string     `json:"name"`
	Type    ColumnType `json:"type"`
	Missing int64      `json:"missing"`
	Samples int64      `json:"samples"`
	Index   int        `json:"index"`
}

// Schema is the inferred structure of the sampled data.
type Schema struct {
	Columns []Column `json:"columns"`
}

// Trace explains how one column reached its current type.
type Trace struct {
	Column  string     `json:"column"`
	Type    ColumnType `json:"type"`
	Missing int64      `json:"missing"`
	Samples int64      `json:"samples"`
	Reason  string     `json:"reason"`
}

// Limits caps the sampled schema.
type Limits struct {
	MaxColumns  int
	MaxCellLen  int
	SampleLimit int
}

// SchemaInferencePlanner infers column types from sample rows and produces a
// stable schema that can be coerced and restored.
type SchemaInferencePlanner struct {
	mu      sync.Mutex
	limits  Limits
	columns []Column
	names   map[string]int
	started bool
	rows    int64
	frozen  bool
}

func NewSchemaInferencePlanner(limits Limits) *SchemaInferencePlanner {
	return &SchemaInferencePlanner{limits: limits}
}

func (p *SchemaInferencePlanner) Feed(rows [][]string) error {
	return errNotImplemented
}

func (p *SchemaInferencePlanner) Schema() (Schema, error) {
	return Schema{}, errNotImplemented
}

func (p *SchemaInferencePlanner) Column(name string) (ColumnType, bool) {
	return 0, false
}

func (p *SchemaInferencePlanner) Promote(column string, t ColumnType) error {
	return errNotImplemented
}

func (p *SchemaInferencePlanner) SetSampleLimit(n int) error {
	return errNotImplemented
}

func (p *SchemaInferencePlanner) Finalize() (Schema, error) {
	return Schema{}, errNotImplemented
}

func (p *SchemaInferencePlanner) Coerce(row []string) ([]any, error) {
	return nil, errNotImplemented
}

func (p *SchemaInferencePlanner) Explain(column string) (Trace, error) {
	return Trace{}, errNotImplemented
}

func (p *SchemaInferencePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *SchemaInferencePlanner) Restore(data []byte) error {
	return errNotImplemented
}
