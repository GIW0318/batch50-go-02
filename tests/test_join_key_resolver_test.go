package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-analysis-02"
)

func newResolver() *impl.JoinKeyResolver {
	return impl.NewJoinKeyResolver(impl.Limits{MaxFanout: 4, MaxRows: 100, MaxTables: 8})
}

func defineTextKey(t *testing.T, resolver *impl.JoinKeyResolver, table, column string) {
	t.Helper()
	rule := impl.Rule{Kind: impl.RuleText, Fold: true}
	if err := resolver.DefineKey(table, column, rule); err != nil {
		t.Fatalf("DefineKey(%s.%s) failed: %v", table, column, err)
	}
}

func TestDefineKeyRejectsBlankTable(t *testing.T) {
	resolver := newResolver()
	err := resolver.DefineKey("  ", "customer", impl.Rule{Kind: impl.RuleText, Fold: true})
	if !errors.Is(err, impl.ErrBlankTable) {
		t.Fatalf("blank table error = %v, want ErrBlankTable", err)
	}
}

func TestDefineKeyRejectsBlankColumn(t *testing.T) {
	resolver := newResolver()
	err := resolver.DefineKey("orders", "", impl.Rule{Kind: impl.RuleText, Fold: true})
	if !errors.Is(err, impl.ErrBlankColumn) {
		t.Fatalf("blank column error = %v, want ErrBlankColumn", err)
	}
}

func TestDefineKeyRejectsUnknownKind(t *testing.T) {
	resolver := newResolver()
	err := resolver.DefineKey("orders", "customer", impl.Rule{Kind: "blob"})
	if !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidRule", err)
	}
}

func TestDefineKeyRejectsDecimalOverflow(t *testing.T) {
	resolver := newResolver()
	if err := resolver.DefineKey("orders", "amount", impl.Rule{Kind: impl.RuleNumber, Decimals: 12}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("too many decimals error = %v, want ErrInvalidRule", err)
	}
	if err := resolver.DefineKey("orders", "amount", impl.Rule{Kind: impl.RuleNumber, Decimals: -1}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("negative decimals error = %v, want ErrInvalidRule", err)
	}
}

func TestNormalizeTrimsAndFoldsText(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	key, err := resolver.Normalize("orders", impl.Row{"customer": "  Alice  "})
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if len(key.Fields) != 1 || key.Fields[0] != "alice" {
		t.Fatalf("normalized fields = %v, want [alice]", key.Fields)
	}
}

func TestNormalizeMapsFullWidthCharacters(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	key, err := resolver.Normalize("orders", impl.Row{"customer": "ＡＬＩＣＥ"})
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if len(key.Fields) != 1 || key.Fields[0] != "alice" {
		t.Fatalf("full width fields = %v, want [alice]", key.Fields)
	}
}

func TestNormalizeCanonicalizesDecimal(t *testing.T) {
	resolver := newResolver()
	if err := resolver.DefineKey("orders", "amount", impl.Rule{Kind: impl.RuleNumber, Decimals: 2}); err != nil {
		t.Fatalf("DefineKey failed: %v", err)
	}
	key, err := resolver.Normalize("orders", impl.Row{"amount": "01.50"})
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if len(key.Fields) != 1 || key.Fields[0] != "1.5" {
		t.Fatalf("decimal fields = %v, want [1.5]", key.Fields)
	}
}

func TestNormalizeRejectsNonNumeric(t *testing.T) {
	resolver := newResolver()
	if err := resolver.DefineKey("orders", "amount", impl.Rule{Kind: impl.RuleNumber, Decimals: 2}); err != nil {
		t.Fatalf("DefineKey failed: %v", err)
	}
	_, err := resolver.Normalize("orders", impl.Row{"amount": "one hundred"})
	if !errors.Is(err, impl.ErrNotNumeric) {
		t.Fatalf("non numeric error = %v, want ErrNotNumeric", err)
	}
}

func TestNormalizeRejectsUnknownTable(t *testing.T) {
	resolver := newResolver()
	if _, err := resolver.Normalize("ghost", impl.Row{"customer": "alice"}); !errors.Is(err, impl.ErrUnknownTable) {
		t.Fatalf("unknown table error = %v, want ErrUnknownTable", err)
	}
}

func TestJoinExpandsOneToMany(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	defineTextKey(t, resolver, "people", "customer")
	left := impl.Table{Name: "orders", Rows: []impl.Row{
		{"customer": "alice", "order": "o1"},
	}}
	right := impl.Table{Name: "people", Rows: []impl.Row{
		{"customer": "alice", "city": "shanghai"},
		{"customer": "alice", "city": "beijing"},
	}}
	result, err := resolver.Join(left, right, 10)
	if err != nil {
		t.Fatalf("Join failed: %v", err)
	}
	if result.Expanded != 2 || len(result.Rows) != 2 {
		t.Fatalf("expanded = %d rows = %d, want 2 and 2", result.Expanded, len(result.Rows))
	}
}

func TestJoinPrefixesDuplicateColumns(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "id")
	defineTextKey(t, resolver, "people", "id")
	left := impl.Table{Name: "orders", Rows: []impl.Row{{"id": "1", "name": "left-name"}}}
	right := impl.Table{Name: "people", Rows: []impl.Row{{"id": "1", "name": "right-name"}}}
	result, err := resolver.Join(left, right, 10)
	if err != nil {
		t.Fatalf("Join failed: %v", err)
	}
	if len(result.Rows) != 1 {
		t.Fatalf("joined rows = %d, want 1", len(result.Rows))
	}
	columns := result.Rows[0].Columns
	if columns["orders.id"] != "1" || columns["people.id"] != "1" {
		t.Fatalf("prefixed id columns = %v", columns)
	}
	if columns["orders.name"] != "left-name" || columns["people.name"] != "right-name" {
		t.Fatalf("prefixed name columns = %v", columns)
	}
}

func TestJoinMatchesKeysByColumnName(t *testing.T) {
	resolver := newResolver()
	if err := resolver.DefineKey("orders", "region", impl.Rule{Kind: impl.RuleText, Fold: true}); err != nil {
		t.Fatalf("DefineKey orders.region failed: %v", err)
	}
	if err := resolver.DefineKey("orders", "sku", impl.Rule{Kind: impl.RuleText, Fold: true}); err != nil {
		t.Fatalf("DefineKey orders.sku failed: %v", err)
	}
	if err := resolver.DefineKey("stock", "sku", impl.Rule{Kind: impl.RuleText, Fold: true}); err != nil {
		t.Fatalf("DefineKey stock.sku failed: %v", err)
	}
	if err := resolver.DefineKey("stock", "region", impl.Rule{Kind: impl.RuleText, Fold: true}); err != nil {
		t.Fatalf("DefineKey stock.region failed: %v", err)
	}
	left := impl.Table{Name: "orders", Rows: []impl.Row{{"region": "east", "sku": "abc", "qty": "3"}}}
	right := impl.Table{Name: "stock", Rows: []impl.Row{{"sku": "abc", "region": "east", "onhand": "9"}}}
	result, err := resolver.Join(left, right, 10)
	if err != nil {
		t.Fatalf("Join failed: %v", err)
	}
	if len(result.Rows) != 1 {
		t.Fatalf("joined rows = %d, want 1", len(result.Rows))
	}
	if result.Rows[0].Columns["stock.onhand"] != "9" {
		t.Fatalf("joined columns = %v, want stock.onhand=9", result.Rows[0].Columns)
	}
}

func TestPlanReportsJoinColumns(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	defineTextKey(t, resolver, "people", "customer")
	left := impl.Table{Name: "orders", Rows: []impl.Row{{"customer": "alice", "order": "o1"}}}
	right := impl.Table{Name: "people", Rows: []impl.Row{
		{"customer": "alice", "city": "shanghai"},
		{"customer": "alice", "city": "beijing"},
	}}
	if _, err := resolver.Join(left, right, 10); err != nil {
		t.Fatalf("Join failed: %v", err)
	}
	plan, err := resolver.Plan("orders", "people")
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if len(plan.Columns) != 1 || plan.Columns[0] != "customer" {
		t.Fatalf("plan columns = %v, want [customer]", plan.Columns)
	}
	if plan.Estimated != 2 {
		t.Fatalf("plan estimate = %d, want 2", plan.Estimated)
	}
}

func TestCardinalityCountsExpandedRows(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	defineTextKey(t, resolver, "people", "customer")
	left := impl.Table{Name: "orders", Rows: []impl.Row{
		{"customer": "alice", "order": "o1"},
		{"customer": "bob", "order": "o2"},
	}}
	right := impl.Table{Name: "people", Rows: []impl.Row{
		{"customer": "alice", "city": "shanghai"},
		{"customer": "bob", "city": "beijing"},
	}}
	if _, err := resolver.Join(left, right, 10); err != nil {
		t.Fatalf("Join failed: %v", err)
	}
	cardinality, err := resolver.Cardinality("orders", "people")
	if err != nil {
		t.Fatalf("Cardinality failed: %v", err)
	}
	if cardinality != 2 {
		t.Fatalf("cardinality = %d, want 2", cardinality)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	resolver := newResolver()
	defineTextKey(t, resolver, "orders", "customer")
	data, err := resolver.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newResolver()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	keys, err := restored.Keys("orders")
	if err != nil {
		t.Fatalf("Keys failed: %v", err)
	}
	if len(keys) != 1 || keys[0] != "customer" {
		t.Fatalf("restored keys = %v, want [customer]", keys)
	}
	key, err := restored.Normalize("orders", impl.Row{"customer": " Bob "})
	if err != nil {
		t.Fatalf("Normalize after restore failed: %v", err)
	}
	if len(key.Fields) != 1 || key.Fields[0] != "bob" {
		t.Fatalf("restored normalize = %v, want [bob]", key.Fields)
	}
}
