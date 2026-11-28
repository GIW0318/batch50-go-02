package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-analysis-03"
)

func newPlanner() *impl.SchemaInferencePlanner {
	return impl.NewSchemaInferencePlanner(impl.Limits{
		MaxColumns:  8,
		MaxCellLen:  64,
		SampleLimit: 100,
	})
}

func feedSingleColumn(t *testing.T, planner *impl.SchemaInferencePlanner, values ...string) {
	t.Helper()
	rows := [][]string{{"n"}}
	for _, v := range values {
		rows = append(rows, []string{v})
	}
	if err := planner.Feed(rows); err != nil {
		t.Fatalf("Feed(%v) failed: %v", values, err)
	}
}

func TestFeedRejectsEmptyBatch(t *testing.T) {
	planner := newPlanner()
	if err := planner.Feed(nil); !errors.Is(err, impl.ErrNoHeader) {
		t.Fatalf("empty batch error = %v, want ErrNoHeader", err)
	}
}

func TestFeedRejectsRaggedRows(t *testing.T) {
	planner := newPlanner()
	err := planner.Feed([][]string{{"a", "b"}, {"1"}})
	if !errors.Is(err, impl.ErrRaggedRows) {
		t.Fatalf("ragged row error = %v, want ErrRaggedRows", err)
	}
}

func TestFeedRejectsTooManyColumns(t *testing.T) {
	planner := impl.NewSchemaInferencePlanner(impl.Limits{MaxColumns: 2, MaxCellLen: 64, SampleLimit: 100})
	err := planner.Feed([][]string{{"a", "b", "c"}})
	if !errors.Is(err, impl.ErrColumnLimit) {
		t.Fatalf("column limit error = %v, want ErrColumnLimit", err)
	}
}

func TestFeedRejectsOverlongCell(t *testing.T) {
	planner := impl.NewSchemaInferencePlanner(impl.Limits{MaxColumns: 8, MaxCellLen: 4, SampleLimit: 100})
	err := planner.Feed([][]string{{"a"}, {"abcdef"}})
	if !errors.Is(err, impl.ErrCellTooLong) {
		t.Fatalf("overlong cell error = %v, want ErrCellTooLong", err)
	}
}

func TestSchemaInfersIntegerColumn(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "1", "-2", "30")
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnInt {
		t.Fatalf("column type = %v, want ColumnInt", columnType)
	}
}

func TestSchemaPromotesIntegerToDecimal(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "1", "2.5")
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnDecimal {
		t.Fatalf("column type = %v, want ColumnDecimal", columnType)
	}
}

func TestSchemaInfersBooleanColumn(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "true", "FALSE")
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnBool {
		t.Fatalf("column type = %v, want ColumnBool", columnType)
	}
}

func TestSchemaInfersDateTimeColumn(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "2026-11-02", "2026-11-03 08:30:00")
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnDateTime {
		t.Fatalf("column type = %v, want ColumnDateTime", columnType)
	}
}

func TestSchemaMixedTypesFallBackToString(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "1", "abc")
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnString {
		t.Fatalf("column type = %v, want ColumnString", columnType)
	}
}

func TestColumnLookupReportsPresence(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "1")
	if _, ok := planner.Column("ghost"); ok {
		t.Fatal("Column(ghost) reported presence")
	}
	if _, ok := planner.Column("n"); !ok {
		t.Fatal("Column(n) was not found")
	}
}

func TestSetSampleLimitRejectsNonPositive(t *testing.T) {
	planner := newPlanner()
	if err := planner.SetSampleLimit(0); !errors.Is(err, impl.ErrInvalidSampleLimit) {
		t.Fatalf("zero sample limit error = %v, want ErrInvalidSampleLimit", err)
	}
	if err := planner.SetSampleLimit(-5); !errors.Is(err, impl.ErrInvalidSampleLimit) {
		t.Fatalf("negative sample limit error = %v, want ErrInvalidSampleLimit", err)
	}
}

func TestSampleLimitFreezesTypeVotes(t *testing.T) {
	planner := newPlanner()
	if err := planner.SetSampleLimit(1); err != nil {
		t.Fatalf("SetSampleLimit failed: %v", err)
	}
	feedSingleColumn(t, planner, "1")
	if err := planner.Feed([][]string{{"text-value"}}); err != nil {
		t.Fatalf("Feed beyond sample limit failed: %v", err)
	}
	columnType, ok := planner.Column("n")
	if !ok {
		t.Fatal("Column(n) was not found")
	}
	if columnType != impl.ColumnInt {
		t.Fatalf("column type after sample limit = %v, want ColumnInt", columnType)
	}
}

func TestCoerceConvertsTypedRow(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "7")
	values, err := planner.Coerce([]string{"7"})
	if err != nil {
		t.Fatalf("Coerce failed: %v", err)
	}
	if len(values) != 1 {
		t.Fatalf("coerced values = %d, want 1", len(values))
	}
	number, ok := values[0].(int64)
	if !ok || number != 7 {
		t.Fatalf("coerced value = %v, want int64(7)", values[0])
	}
}

func TestCoerceRejectsMismatchedCell(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "7")
	if _, err := planner.Coerce([]string{"abc"}); !errors.Is(err, impl.ErrBadValue) {
		t.Fatalf("mismatched cell error = %v, want ErrBadValue", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	planner := newPlanner()
	feedSingleColumn(t, planner, "1", "2")
	data, err := planner.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPlanner()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	columnType, ok := restored.Column("n")
	if !ok {
		t.Fatal("restored Column(n) was not found")
	}
	if columnType != impl.ColumnInt {
		t.Fatalf("restored column type = %v, want ColumnInt", columnType)
	}
	values, err := restored.Coerce([]string{"5"})
	if err != nil {
		t.Fatalf("Coerce after restore failed: %v", err)
	}
	if number, ok := values[0].(int64); !ok || number != 5 {
		t.Fatalf("restored coerced value = %v, want int64(5)", values[0])
	}
}
