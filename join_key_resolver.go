package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankTable        = errors.New("table name is required")
	ErrBlankColumn       = errors.New("column name is required")
	ErrInvalidRule       = errors.New("invalid normalization rule")
	ErrRuleConflict      = errors.New("column rule conflicts with the registered rule")
	ErrUnknownTable      = errors.New("table is not registered")
	ErrMissingColumn     = errors.New("key column is missing from the row")
	ErrNoJoinKey         = errors.New("table has no join key")
	ErrJoinKeyMismatch   = errors.New("join key columns differ between tables")
	ErrInvalidLimit      = errors.New("limit must be positive")
	ErrInvalidNullPolicy = errors.New("unknown null policy")
	ErrFanoutLimit       = errors.New("key fanout limit exceeded")
	ErrRowLimit          = errors.New("result row limit exceeded")
	ErrNotNumeric        = errors.New("value is not a decimal number")
	ErrPrecisionExceeded = errors.New("value needs more decimal places than allowed")
	ErrNullKey           = errors.New("key value is null")
	ErrBadSnapshot       = errors.New("invalid resolver snapshot")
)

const (
	RuleText   = "text"
	RuleNumber = "number"
)

// Rule describes how one key column is normalized.
type Rule struct {
	Kind     string `json:"kind"`
	Fold     bool   `json:"fold"`
	Decimals int    `json:"decimals"`
}

// Row is one record of a table. A missing key column is treated as null.
type Row map[string]string

// Key is the normalized join key of one row.
type Key struct {
	Columns []string `json:"columns"`
	Fields  []string `json:"fields"`
}

func (k Key) String() string { return "" }

// Table is a named set of rows handed to Join.
type Table struct {
	Name string `json:"name"`
	Rows []Row  `json:"rows"`
}

// JoinedRow is one row of the join result.
type JoinedRow struct {
	Key     Key               `json:"key"`
	Columns map[string]string `json:"columns"`
}

// Result is the outcome of one Join call.
type Result struct {
	LeftRows  int         `json:"left_rows"`
	RightRows int         `json:"right_rows"`
	Expanded  int         `json:"expanded"`
	Rows      []JoinedRow `json:"rows"`
}

// Plan describes how two tables would be joined.
type Plan struct {
	Left      string   `json:"left"`
	Right     string   `json:"right"`
	Columns   []string `json:"columns"`
	Estimated int      `json:"estimated"`
	Reason    string   `json:"reason"`
}

// Stats is a counters view of the resolver.
type Stats struct {
	Tables int `json:"tables"`
	Rules  int `json:"rules"`
	Joins  int `json:"joins"`
	Rows   int `json:"rows"`
}

type NullPolicy int

const (
	NullPolicyExclude NullPolicy = iota
	NullPolicyMatch
)

// Limits caps fanout, result size and the number of registered tables.
type Limits struct {
	MaxFanout int
	MaxRows   int
	MaxTables int
}

// JoinKeyResolver normalizes join keys for two tables and expands matches
// within hard cardinality limits.
type JoinKeyResolver struct {
	mu     sync.Mutex
	limits Limits
	policy NullPolicy
	rules  map[string]map[string]Rule
	order  map[string][]string
	loaded map[string]Table
	stats  Stats
}

func NewJoinKeyResolver(limits Limits) *JoinKeyResolver {
	return &JoinKeyResolver{limits: limits}
}

func (r *JoinKeyResolver) DefineKey(table, column string, rule Rule) error {
	return errNotImplemented
}

func (r *JoinKeyResolver) Keys(table string) ([]string, error) {
	return nil, errNotImplemented
}

func (r *JoinKeyResolver) Normalize(table string, row Row) (Key, error) {
	return Key{}, errNotImplemented
}

func (r *JoinKeyResolver) Plan(left, right string) (Plan, error) {
	return Plan{}, errNotImplemented
}

func (r *JoinKeyResolver) Join(left, right Table, limit int) (Result, error) {
	return Result{}, errNotImplemented
}

func (r *JoinKeyResolver) Cardinality(left, right string) (int, error) {
	return 0, errNotImplemented
}

func (r *JoinKeyResolver) SetNullPolicy(p NullPolicy) error {
	return errNotImplemented
}

func (r *JoinKeyResolver) Explain(left, right string) (Plan, error) {
	return Plan{}, errNotImplemented
}

func (r *JoinKeyResolver) Stats() Stats {
	return Stats{}
}

func (r *JoinKeyResolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *JoinKeyResolver) Restore(data []byte) error {
	return errNotImplemented
}
