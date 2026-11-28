package task

import "errors"

var errNotImplemented = errors.New("not implemented")

type Policy int

const (
	PolicyFlag Policy = iota + 1
	PolicyIgnore
	PolicyBlock
)

type Kind string

const (
	KindClean     Kind = "clean"
	KindFormula   Kind = "formula"
	KindExternal  Kind = "external_command"
	KindHyperlink Kind = "hyperlink"
)

var (
	ErrBlankColumn   = errors.New("sheet and column are required")
	ErrInvalidPolicy = errors.New("unknown column policy")
	ErrBlankCell     = errors.New("cell value is empty")
	ErrBadSnapshot   = errors.New("invalid auditor snapshot")
)

type AuditConfig struct {
	MaxCellsPerSheet    int
	MaxFindingsPerSheet int
}

type Cell struct {
	Sheet  string
	Column string
	Row    int
	Raw    string
}

type Sheet struct {
	Name   string
	Header []string
	Rows   [][]string
}

type Finding struct {
	Sheet  string
	Column string
	Kind   Kind
	Value  string
	Rows   []int
	Policy Policy
}

type Report struct {
	Sheets    int
	Findings  int
	Truncated bool
	Clean     bool
}

type SpreadsheetFormulaAuditor struct {
	cfg AuditConfig
}

func NewSpreadsheetFormulaAuditor(cfg AuditConfig) *SpreadsheetFormulaAuditor {
	return &SpreadsheetFormulaAuditor{cfg: cfg}
}

func (a *SpreadsheetFormulaAuditor) AddColumnPolicy(sheet, column string, p Policy) error {
	return errNotImplemented
}

func (a *SpreadsheetFormulaAuditor) ColumnPolicy(sheet, column string) Policy {
	return 0
}

func (a *SpreadsheetFormulaAuditor) NormalizeCell(raw string) string {
	return ""
}

func (a *SpreadsheetFormulaAuditor) Unescape(raw string) (string, bool) {
	return "", false
}

func (a *SpreadsheetFormulaAuditor) Classify(cell Cell) (Kind, error) {
	return KindClean, errNotImplemented
}

func (a *SpreadsheetFormulaAuditor) Audit(sheet Sheet) []Finding {
	return nil
}

func (a *SpreadsheetFormulaAuditor) Dedupe(findings []Finding) []Finding {
	return nil
}

func (a *SpreadsheetFormulaAuditor) Report() Report {
	return Report{}
}

func (a *SpreadsheetFormulaAuditor) UncoveredColumns(sheet string) []string {
	return nil
}

func (a *SpreadsheetFormulaAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *SpreadsheetFormulaAuditor) Restore(data []byte) error {
	return errNotImplemented
}
