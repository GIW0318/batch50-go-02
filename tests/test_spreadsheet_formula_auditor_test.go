package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln2-02"
)

func formulaConfig() impl.AuditConfig {
	return impl.AuditConfig{
		MaxCellsPerSheet:    100,
		MaxFindingsPerSheet: 100,
	}
}

func TestAddColumnPolicyRejectsBlankColumn(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := auditor.AddColumnPolicy("orders", "   ", impl.PolicyFlag); !errors.Is(err, impl.ErrBlankColumn) {
		t.Fatalf("blank column error = %v, want ErrBlankColumn", err)
	}
}

func TestAddColumnPolicyRejectsInvalidPolicy(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := auditor.AddColumnPolicy("orders", "note", impl.Policy(99)); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("invalid policy error = %v, want ErrInvalidPolicy", err)
	}
}

func TestAddColumnPolicyOverwritesSameColumn(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := auditor.AddColumnPolicy("orders", "note", impl.PolicyFlag); err != nil {
		t.Fatalf("first policy failed: %v", err)
	}
	if err := auditor.AddColumnPolicy("orders", "note", impl.PolicyBlock); err != nil {
		t.Fatalf("second policy failed: %v", err)
	}
	if got := auditor.ColumnPolicy("orders", "note"); got != impl.PolicyBlock {
		t.Fatalf("column policy = %v, want PolicyBlock", got)
	}
}

func TestNormalizeCellStripsControlPrefix(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if got := auditor.NormalizeCell("\t\r\n=1+1"); got != "=1+1" {
		t.Fatalf("NormalizeCell control prefix = %q, want %q", got, "=1+1")
	}
}

func TestNormalizeCellStripsWrappingQuotes(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if got := auditor.NormalizeCell(`"=1+1"`); got != "=1+1" {
		t.Fatalf("NormalizeCell quoted = %q, want %q", got, "=1+1")
	}
}

func TestClassifyFormulaPrefixes(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	for _, raw := range []string{"=1+1", "+42", "-1", "@SUM(A1)"} {
		kind, err := auditor.Classify(impl.Cell{Sheet: "orders", Column: "note", Row: 2, Raw: raw})
		if err != nil {
			t.Fatalf("Classify(%q) failed: %v", raw, err)
		}
		if kind != impl.KindFormula {
			t.Fatalf("Classify(%q) = %q, want %q", raw, kind, impl.KindFormula)
		}
	}
}

func TestClassifyDetectsExternalCommand(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	kind, err := auditor.Classify(impl.Cell{Sheet: "orders", Column: "note", Row: 2, Raw: "|calc"})
	if err != nil {
		t.Fatalf("Classify pipe command failed: %v", err)
	}
	if kind != impl.KindExternal {
		t.Fatalf("Classify(|calc) = %q, want %q", kind, impl.KindExternal)
	}
}

func TestClassifyDetectsHyperlink(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	raw := `=HYPERLINK("http://evil.example","open")`
	kind, err := auditor.Classify(impl.Cell{Sheet: "orders", Column: "note", Row: 2, Raw: raw})
	if err != nil {
		t.Fatalf("Classify hyperlink failed: %v", err)
	}
	if kind != impl.KindHyperlink {
		t.Fatalf("Classify(hyperlink) = %q, want %q", kind, impl.KindHyperlink)
	}
}

func TestClassifyRejectsEmptyCell(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if _, err := auditor.Classify(impl.Cell{Sheet: "orders", Column: "note", Row: 2, Raw: "   "}); !errors.Is(err, impl.ErrBlankCell) {
		t.Fatalf("blank cell error = %v, want ErrBlankCell", err)
	}
}

func TestAuditUsesDefaultFlagPolicy(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	sheet := impl.Sheet{
		Name:   "orders",
		Header: []string{"name", "note"},
		Rows:   [][]string{{"alice", "=1+1"}},
	}
	findings := auditor.Audit(sheet)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Column != "note" || findings[0].Policy != impl.PolicyFlag {
		t.Fatalf("finding = %+v, want default flag on note", findings[0])
	}
	if len(findings[0].Rows) != 1 || findings[0].Rows[0] != 2 {
		t.Fatalf("rows = %v, want [2]", findings[0].Rows)
	}
}

func TestAuditSkipsIgnorePolicyColumn(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := auditor.AddColumnPolicy("orders", "A", impl.PolicyIgnore); err != nil {
		t.Fatalf("ignore policy failed: %v", err)
	}
	sheet := impl.Sheet{
		Name:   "orders",
		Header: []string{"A", "B"},
		Rows:   [][]string{{"=1+1", "=2+2"}},
	}
	findings := auditor.Audit(sheet)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1 from column B", len(findings))
	}
	if findings[0].Column != "B" {
		t.Fatalf("finding column = %q, want B", findings[0].Column)
	}
}

func TestAuditMergesRowsForRepeatedValue(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	sheet := impl.Sheet{
		Name:   "orders",
		Header: []string{"id", "note"},
		Rows:   [][]string{{"1", "=1+1"}, {"2", "ok"}, {"3", "=1+1"}},
	}
	findings := auditor.Audit(sheet)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1 merged entry", len(findings))
	}
	rows := findings[0].Rows
	if len(rows) != 2 || rows[0] != 2 || rows[1] != 4 {
		t.Fatalf("rows = %v, want [2 4]", rows)
	}
}

func TestAuditTruncatesAtFindingCap(t *testing.T) {
	cfg := formulaConfig()
	cfg.MaxFindingsPerSheet = 2
	auditor := impl.NewSpreadsheetFormulaAuditor(cfg)
	sheet := impl.Sheet{
		Name:   "orders",
		Header: []string{"id", "note"},
		Rows:   [][]string{{"1", "=1"}, {"2", "=2"}, {"3", "=3"}},
	}
	if findings := auditor.Audit(sheet); len(findings) != 2 {
		t.Fatalf("findings = %d, want 2 after cap", len(findings))
	}
	if !auditor.Report().Truncated {
		t.Fatal("Report().Truncated = false, want true")
	}
	if got := auditor.Report().Findings; got != 2 {
		t.Fatalf("Report().Findings = %d, want 2", got)
	}
}

func TestAuditRepeatIsIdempotent(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	sheet := impl.Sheet{
		Name:   "orders",
		Header: []string{"id", "note"},
		Rows:   [][]string{{"1", "=1"}, {"2", "=2"}},
	}
	first := auditor.Audit(sheet)
	second := auditor.Audit(sheet)
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("findings first=%d second=%d, want 2 and 2", len(first), len(second))
	}
	if got := auditor.Report().Findings; got != 2 {
		t.Fatalf("Report().Findings = %d, want 2 after repeat audit", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	auditor := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := auditor.AddColumnPolicy("orders", "note", impl.PolicyBlock); err != nil {
		t.Fatalf("block policy failed: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSpreadsheetFormulaAuditor(formulaConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.ColumnPolicy("orders", "note"); got != impl.PolicyBlock {
		t.Fatalf("restored policy = %v, want PolicyBlock", got)
	}
	if err := restored.Restore([]byte("broken payload")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
