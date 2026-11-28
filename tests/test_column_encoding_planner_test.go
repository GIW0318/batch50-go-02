package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch50-go-data-analysis2-05"
)

func planLimits() impl.PlanLimits {
	return impl.PlanLimits{MaxColumns: 8}
}

func encodingColumn(name string, values ...string) impl.Column {
	return impl.Column{Name: name, Values: values}
}

func mustAnalyze(t *testing.T, p *impl.ColumnEncodingPlanner, col impl.Column) impl.ColumnStats {
	t.Helper()
	stats, err := p.Analyze(col)
	if err != nil {
		t.Fatalf("analyze %s: %v", col.Name, err)
	}
	return stats
}

func TestAnalyzeRequiresColumnName(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	_, err := p.Analyze(impl.Column{Values: []string{"a"}})
	if !errors.Is(err, impl.ErrEmptyColumn) {
		t.Fatalf("want ErrEmptyColumn, got %v", err)
	}
}

func TestAnalyzeRejectsEmptyColumn(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	_, err := p.Analyze(impl.Column{Name: "tag"})
	if !errors.Is(err, impl.ErrNoRows) {
		t.Fatalf("want ErrNoRows, got %v", err)
	}
}

func TestAnalyzeComputesStats(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("tag", "a", "a", "b"))
	if stats.Name != "tag" {
		t.Fatalf("want name tag, got %s", stats.Name)
	}
	if stats.Rows != 3 || stats.Distinct != 2 {
		t.Fatalf("want rows 3 distinct 2, got %d/%d", stats.Rows, stats.Distinct)
	}
	if stats.Runs != 2 || stats.MaxRun != 2 {
		t.Fatalf("want runs 2 maxrun 2, got %d/%d", stats.Runs, stats.MaxRun)
	}
	if stats.SumLen != 3 || stats.MinWidth != 1 || stats.Nulls != 0 {
		t.Fatalf("want sumlen 3 minwidth 1 nulls 0, got %d/%d/%d", stats.SumLen, stats.MinWidth, stats.Nulls)
	}
	if stats.Numeric {
		t.Fatal("tag column must not be numeric")
	}
}

func TestEstimateBytesPlain(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("tag", "a", "a", "b"))
	bytes, err := p.EstimateBytes(impl.EncodingPlain, stats)
	if err != nil {
		t.Fatalf("estimate plain: %v", err)
	}
	if bytes != 6 {
		t.Fatalf("want plain bytes 6, got %d", bytes)
	}
}

func TestEstimateBytesRLE(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("tag", "a", "a", "b"))
	bytes, err := p.EstimateBytes(impl.EncodingRLE, stats)
	if err != nil {
		t.Fatalf("estimate rle: %v", err)
	}
	if bytes != 10 {
		t.Fatalf("want rle bytes 10, got %d", bytes)
	}
}

func TestEstimateBytesUnknownEncoding(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("tag", "a", "a", "b"))
	if _, err := p.EstimateBytes("zstd", stats); !errors.Is(err, impl.ErrUnknownEncoding) {
		t.Fatalf("want ErrUnknownEncoding, got %v", err)
	}
}

func TestChooseEncodingConstantPrefersRLE(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("flag", "x", "x", "x"))
	encoding, err := p.ChooseEncoding(stats)
	if err != nil {
		t.Fatalf("choose encoding: %v", err)
	}
	if encoding != impl.EncodingRLE {
		t.Fatalf("want rle, got %s", encoding)
	}
}

func TestChooseEncodingAscendingNumericPrefersDelta(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("seq", "1", "2", "3", "4"))
	if !stats.Numeric || stats.MinWidth != 1 {
		t.Fatalf("want numeric minwidth 1, got numeric=%v minwidth=%d", stats.Numeric, stats.MinWidth)
	}
	encoding, err := p.ChooseEncoding(stats)
	if err != nil {
		t.Fatalf("choose encoding: %v", err)
	}
	if encoding != impl.EncodingDelta {
		t.Fatalf("want delta, got %s", encoding)
	}
}

func TestChooseEncodingNonNumericAvoidsDelta(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	stats := mustAnalyze(t, p, encodingColumn("tag", "a", "b", "c"))
	encoding, err := p.ChooseEncoding(stats)
	if err != nil {
		t.Fatalf("choose encoding: %v", err)
	}
	if encoding != impl.EncodingPlain {
		t.Fatalf("want plain for non numeric column, got %s", encoding)
	}
}

func TestPlanIsDeterministic(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	block := []impl.Column{
		encodingColumn("tag", "alpha", "alpha", "beta"),
		encodingColumn("flag", "x", "x", "x"),
	}
	first, err := p.Plan(block, 100)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(first.Columns) != 2 {
		t.Fatalf("want 2 column choices, got %d", len(first.Columns))
	}
	if first.Columns[0].Encoding != impl.EncodingBitPack {
		t.Fatalf("want bitpack for tag, got %s", first.Columns[0].Encoding)
	}
	if first.Columns[1].Encoding != impl.EncodingRLE {
		t.Fatalf("want rle for flag, got %s", first.Columns[1].Encoding)
	}
	if first.TotalBytes != 20 {
		t.Fatalf("want total 20 bytes, got %d", first.TotalBytes)
	}
	if first.Fallbacks != 0 {
		t.Fatalf("want no fallback, got %d", first.Fallbacks)
	}
	second, err := p.Plan(block, 100)
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("plan mismatch: want %+v, got %+v", first, second)
	}
}

func TestPlanBudgetFallbackKeepsTotalWithinBudget(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	block := []impl.Column{encodingColumn("flag", "x", "x", "x")}
	plan, err := p.Plan(block, 8)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Fallbacks != 1 {
		t.Fatalf("want 1 fallback, got %d", plan.Fallbacks)
	}
	if plan.TotalBytes > 8 {
		t.Fatalf("want total within budget 8, got %d", plan.TotalBytes)
	}
	if plan.TotalBytes != 6 {
		t.Fatalf("want total 6 after fallback, got %d", plan.TotalBytes)
	}
	if plan.Columns[0].Encoding != impl.EncodingPlain {
		t.Fatalf("want plain after fallback, got %s", plan.Columns[0].Encoding)
	}
}

func TestPlanRejectsInvalidBudget(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	block := []impl.Column{encodingColumn("flag", "x", "x", "x")}
	if _, err := p.Plan(block, 0); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("want ErrInvalidBudget, got %v", err)
	}
}

func TestPlanRejectsTooManyColumns(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(impl.PlanLimits{MaxColumns: 1})
	block := []impl.Column{
		encodingColumn("tag", "a", "a", "b"),
		encodingColumn("flag", "x", "x", "x"),
	}
	if _, err := p.Plan(block, 100); !errors.Is(err, impl.ErrBlockTooLarge) {
		t.Fatalf("want ErrBlockTooLarge, got %v", err)
	}
}

func TestSnapshotRestoreReproducesPlan(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	block := []impl.Column{
		encodingColumn("tag", "alpha", "alpha", "beta"),
		encodingColumn("flag", "x", "x", "x"),
	}
	plan, err := p.Plan(block, 100)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewColumnEncodingPlanner(planLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	again, err := restored.Plan(block, 100)
	if err != nil {
		t.Fatalf("plan after restore: %v", err)
	}
	if !reflect.DeepEqual(again, plan) {
		t.Fatalf("restored plan mismatch: want %+v, got %+v", plan, again)
	}
	if restored.PlanCount() != 1 {
		t.Fatalf("want restored plan count 1, got %d", restored.PlanCount())
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	p := impl.NewColumnEncodingPlanner(planLimits())
	if err := p.Restore([]byte("broken planner")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
}
