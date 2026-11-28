package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBlankColumn           = errors.New("column name is required")
	ErrDuplicateColumn       = errors.New("column already registered")
	ErrColumnConflict        = errors.New("column registered in another role")
	ErrColumnLimit           = errors.New("quasi identifier column limit reached")
	ErrInvalidK              = errors.New("k must be at least 2")
	ErrUnknownColumn         = errors.New("unknown quasi identifier column")
	ErrBadHierarchy          = errors.New("invalid hierarchy")
	ErrMissingHierarchy      = errors.New("hierarchy missing for quasi identifier column")
	ErrMissingColumn         = errors.New("row is missing a quasi identifier column")
	ErrEmptyRows             = errors.New("row set is empty")
	ErrSuppressRatioExceeded = errors.New("suppression ratio exceeded")
	ErrTooManyClasses        = errors.New("class limit reached")
	ErrDatasetExists         = errors.New("dataset already published")
	ErrBadSnapshot           = errors.New("invalid guard snapshot")
)

const DefaultGeneralizationLevel = 1

type GuardConfig struct {
	K                  int
	MaxQuasiColumns    int
	MaxHierarchyLevels int
	MaxClasses         int
	MaxSuppressRatio   float64
}

type Row map[string]string

type Hierarchy struct {
	Levels []map[string]string `json:"levels"`
}

type Class struct {
	Key      string `json:"key"`
	Rows     []Row  `json:"rows"`
	Size     int    `json:"size"`
	Level    int    `json:"level"`
	Released bool   `json:"released"`
}

type Result struct {
	Classes        []Class `json:"classes"`
	ClassCount     int     `json:"class_count"`
	ReleasedRows   int     `json:"released_rows"`
	SuppressedRows int     `json:"suppressed_rows"`
	Level          int     `json:"level"`
}

type Report struct {
	K              int      `json:"k"`
	RowCount       int      `json:"row_count"`
	ClassCount     int      `json:"class_count"`
	MinClassSize   int      `json:"min_class_size"`
	SuppressedRows int      `json:"suppressed_rows"`
	Passed         bool     `json:"passed"`
	Violations     []string `json:"violations"`
}

type GuardStats struct {
	K                int `json:"k"`
	QuasiColumns     int `json:"quasi_columns"`
	SensitiveColumns int `json:"sensitive_columns"`
	PublishedBatches int `json:"published_batches"`
	PublishedRows    int `json:"published_rows"`
	SuppressedRows   int `json:"suppressed_rows"`
}

type KAnonymityGuard struct {
	cfg GuardConfig
}

func NewKAnonymityGuard(cfg GuardConfig) *KAnonymityGuard {
	return &KAnonymityGuard{cfg: cfg}
}

func (g *KAnonymityGuard) DefineQuasi(columns []string) error {
	return errNotImplemented
}

func (g *KAnonymityGuard) DefineSensitive(columns []string) error {
	return errNotImplemented
}

func (g *KAnonymityGuard) SetK(k int) error {
	return errNotImplemented
}

func (g *KAnonymityGuard) SetHierarchy(column string, h Hierarchy) error {
	return errNotImplemented
}

func (g *KAnonymityGuard) Generalize(row Row) (Row, error) {
	return nil, errNotImplemented
}

func (g *KAnonymityGuard) Partition(rows []Row) ([]Class, error) {
	return nil, errNotImplemented
}

func (g *KAnonymityGuard) Suppress(rows []Row) (Result, error) {
	return Result{}, errNotImplemented
}

func (g *KAnonymityGuard) Check(rows []Row) (Report, error) {
	return Report{}, errNotImplemented
}

func (g *KAnonymityGuard) Publish(id string, rows []Row) (Result, error) {
	return Result{}, errNotImplemented
}

func (g *KAnonymityGuard) PublishedClass(id, key string) (Class, bool) {
	return Class{}, false
}

func (g *KAnonymityGuard) Stats() GuardStats {
	return GuardStats{}
}

func (g *KAnonymityGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *KAnonymityGuard) Restore(data []byte) error {
	return errNotImplemented
}
