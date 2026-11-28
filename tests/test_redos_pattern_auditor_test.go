package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch50-go-safety-vuln-04"
)

func auditBudget() impl.Budget {
	return impl.Budget{MaxPatternLen: 64, MaxGroups: 4, MaxAudits: 100}
}

func TestAddRuleRejectsBlankIDAndPattern(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("", "a+"); !errors.Is(err, impl.ErrBlankRuleID) {
		t.Fatalf("blank id error = %v, want ErrBlankRuleID", err)
	}
	if err := auditor.AddRule("r1", "   "); !errors.Is(err, impl.ErrBlankPattern) {
		t.Fatalf("blank pattern error = %v, want ErrBlankPattern", err)
	}
}

func TestAddRuleRejectsDuplicate(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("r1", "^[a-z]+$"); err != nil {
		t.Fatalf("first AddRule failed: %v", err)
	}
	if err := auditor.AddRule("r1", "^[0-9]+$"); !errors.Is(err, impl.ErrDuplicateRule) {
		t.Fatalf("duplicate rule error = %v, want ErrDuplicateRule", err)
	}
}

func TestAddRuleRejectsInvalidPattern(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("r1", "(a"); !errors.Is(err, impl.ErrBadPattern) {
		t.Fatalf("invalid pattern error = %v, want ErrBadPattern", err)
	}
}

func TestAddRuleRejectsPatternOverBudget(t *testing.T) {
	tight := impl.NewRedosPatternAuditor(impl.Budget{MaxPatternLen: 8, MaxGroups: 4, MaxAudits: 100})
	if err := tight.AddRule("long", strings.Repeat("a", 9)); !errors.Is(err, impl.ErrPatternTooLong) {
		t.Fatalf("long pattern error = %v, want ErrPatternTooLong", err)
	}
	fewGroups := impl.NewRedosPatternAuditor(impl.Budget{MaxPatternLen: 64, MaxGroups: 2, MaxAudits: 100})
	if err := fewGroups.AddRule("groups", "((((a+))))"); !errors.Is(err, impl.ErrGroupLimit) {
		t.Fatalf("group limit error = %v, want ErrGroupLimit", err)
	}
}

func TestAnalyzeRejectsUnknownRule(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if _, err := auditor.Analyze("ghost"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown rule error = %v, want ErrRuleNotFound", err)
	}
}

func TestAnalyzeNestedQuantifierCritical(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("nested", "(a+)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	finding, err := auditor.Analyze("nested")
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if finding.Level != impl.LevelCritical {
		t.Fatalf("nested quantifier level = %v, want LevelCritical", finding.Level)
	}
}

func TestAnalyzeAmbiguousAlternationHigh(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("alternation", "(a|aa)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	finding, err := auditor.Analyze("alternation")
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if finding.Level != impl.LevelHigh {
		t.Fatalf("ambiguous alternation level = %v, want LevelHigh", finding.Level)
	}
}

func TestAnalyzeAdjacentQuantifiersMedium(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("adjacent", `\d+\d+$`); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	finding, err := auditor.Analyze("adjacent")
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if finding.Level != impl.LevelMedium {
		t.Fatalf("adjacent quantifier level = %v, want LevelMedium", finding.Level)
	}
}

func TestAnalyzeSafePatternNone(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("safe", "^[a-z]+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	finding, err := auditor.Analyze("safe")
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if finding.Level != impl.LevelNone {
		t.Fatalf("safe pattern level = %v, want LevelNone", finding.Level)
	}
}

func TestRiskReturnsAnalyzedLevelAndNoneForUnknown(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("nested", "(a+)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	if _, err := auditor.Analyze("nested"); err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if got := auditor.Risk("nested"); got != impl.LevelCritical {
		t.Fatalf("Risk(nested) = %v, want LevelCritical", got)
	}
	if got := auditor.Risk("ghost"); got != impl.LevelNone {
		t.Fatalf("Risk(ghost) = %v, want LevelNone", got)
	}
}

func TestRewriteBoundsNestedQuantifier(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("nested", "(a+)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	rewritten, err := auditor.Rewrite("nested")
	if err != nil {
		t.Fatalf("Rewrite failed: %v", err)
	}
	if rewritten != "(a+){1,256}$" {
		t.Fatalf("rewritten nested pattern = %q, want %q", rewritten, "(a+){1,256}$")
	}
	if err := auditor.AddRule("safe", "^[a-z]+$"); err != nil {
		t.Fatalf("AddRule safe failed: %v", err)
	}
	unchanged, err := auditor.Rewrite("safe")
	if err != nil {
		t.Fatalf("Rewrite safe failed: %v", err)
	}
	if unchanged != "^[a-z]+$" {
		t.Fatalf("safe pattern rewritten to %q", unchanged)
	}
}

func TestCompileRiskyPatternStillWorks(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("nested", "(a+)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	re, err := auditor.Compile("nested")
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if re == nil {
		t.Fatal("Compile returned nil regexp")
	}
	if !re.MatchString("aaaa") || re.MatchString("b") {
		t.Fatalf("compiled pattern behavior is wrong")
	}
	if _, err := auditor.Compile("ghost"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown rule compile error = %v, want ErrRuleNotFound", err)
	}
}

func TestCompileRefusesDegradedRule(t *testing.T) {
	tight := impl.NewRedosPatternAuditor(impl.Budget{MaxPatternLen: 64, MaxGroups: 4, MaxAudits: 1})
	if err := tight.AddRule("one", "^[a-z]+$"); err != nil {
		t.Fatalf("AddRule one failed: %v", err)
	}
	if err := tight.AddRule("two", "^[0-9]+$"); err != nil {
		t.Fatalf("AddRule two failed: %v", err)
	}
	if _, err := tight.Analyze("one"); err != nil {
		t.Fatalf("first Analyze failed: %v", err)
	}
	finding, err := tight.Analyze("two")
	if err != nil {
		t.Fatalf("second Analyze failed: %v", err)
	}
	if !finding.Degraded {
		t.Fatal("rule analyzed after audit budget was exhausted was not degraded")
	}
	if _, err := tight.Compile("two"); !errors.Is(err, impl.ErrRuleDegraded) {
		t.Fatalf("degraded compile error = %v, want ErrRuleDegraded", err)
	}
	if _, err := tight.Compile("one"); err != nil {
		t.Fatalf("unaffected rule compile failed: %v", err)
	}
}

func TestReportSortsByLevelThenID(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	rules := []struct {
		id      string
		pattern string
	}{
		{"r-low", "(ab)+$"},
		{"r-critical", "(a+)+$"},
		{"r-high", "(a|aa)+$"},
	}
	for _, rule := range rules {
		if err := auditor.AddRule(rule.id, rule.pattern); err != nil {
			t.Fatalf("AddRule(%q) failed: %v", rule.id, err)
		}
		if _, err := auditor.Analyze(rule.id); err != nil {
			t.Fatalf("Analyze(%q) failed: %v", rule.id, err)
		}
	}
	report := auditor.Report()
	if len(report) != 3 {
		t.Fatalf("report entries = %d, want 3", len(report))
	}
	wantOrder := []string{"r-critical", "r-high", "r-low"}
	for i, want := range wantOrder {
		if report[i].ID != want {
			t.Fatalf("report[%d] = %q, want %q", i, report[i].ID, want)
		}
	}
	if report[0].Level != impl.LevelCritical || report[1].Level != impl.LevelHigh || report[2].Level != impl.LevelLow {
		t.Fatalf("report levels = %v/%v/%v, want critical/high/low", report[0].Level, report[1].Level, report[2].Level)
	}
}

func TestSnapshotRestoreKeepsSuppression(t *testing.T) {
	auditor := impl.NewRedosPatternAuditor(auditBudget())
	if err := auditor.AddRule("risky", "(a+)+$"); err != nil {
		t.Fatalf("AddRule failed: %v", err)
	}
	if _, err := auditor.Analyze("risky"); err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if err := auditor.Suppress("risky", "accepted by owner"); err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	restored := impl.NewRedosPatternAuditor(auditBudget())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.Compile("risky"); !errors.Is(err, impl.ErrSuppressed) {
		t.Fatalf("restored compile error = %v, want ErrSuppressed", err)
	}
	if err := restored.Suppress("risky", "again"); !errors.Is(err, impl.ErrAlreadySuppressed) {
		t.Fatalf("restored duplicate suppress error = %v, want ErrAlreadySuppressed", err)
	}
}
