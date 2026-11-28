package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl2-05"
)

func plainField(name string, deps ...string) impl.FieldSpec {
	return impl.FieldSpec{Name: name, DependsOn: deps}
}

func mustDeclare(t *testing.T, p *impl.FormFillPlanner, spec impl.FieldSpec) {
	t.Helper()
	if err := p.Declare(spec); err != nil {
		t.Fatalf("declare %s failed: %v", spec.Name, err)
	}
}

func mustSet(t *testing.T, p *impl.FormFillPlanner, name, value string) {
	t.Helper()
	if err := p.SetValue(name, value); err != nil {
		t.Fatalf("set %s=%q failed: %v", name, value, err)
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestDeclareRejectsBlankName(t *testing.T) {
	p := impl.NewFormFillPlanner()

	if err := p.Declare(impl.FieldSpec{Name: "   "}); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("blank name error = %v, want ErrInvalidField", err)
	}
	if err := p.Declare(impl.FieldSpec{Name: "city", DependsOn: []string{" "}}); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("blank dependency error = %v, want ErrInvalidField", err)
	}
	if got := p.FieldCount(); got != 0 {
		t.Fatalf("field count = %d, want 0", got)
	}
}

func TestDeclareRejectsDuplicateField(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))

	if err := p.Declare(plainField("region")); !errors.Is(err, impl.ErrDuplicateField) {
		t.Fatalf("duplicate field error = %v, want ErrDuplicateField", err)
	}
	if got := p.FieldCount(); got != 1 {
		t.Fatalf("field count = %d, want 1", got)
	}
}

func TestOrderRejectsUnknownDependency(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("city", "region"))

	if _, err := p.Order(); !errors.Is(err, impl.ErrUnknownDependency) {
		t.Fatalf("unknown dependency error = %v, want ErrUnknownDependency", err)
	}
}

func TestOrderRejectsCycle(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("a", "b"))
	mustDeclare(t, p, plainField("b", "a"))

	if _, err := p.Order(); !errors.Is(err, impl.ErrDependencyCycle) {
		t.Fatalf("cycle error = %v, want ErrDependencyCycle", err)
	}
}

func TestOrderPutsDependenciesFirst(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("c", "b"))
	mustDeclare(t, p, plainField("b", "a"))
	mustDeclare(t, p, plainField("a"))

	order, err := p.Order()
	if err != nil {
		t.Fatalf("order failed: %v", err)
	}
	want := []string{"a", "b", "c"}
	if !equalStrings(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestOrderSortsIndependentFieldsByName(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("zip"))
	mustDeclare(t, p, plainField("area"))
	mustDeclare(t, p, plainField("mail"))

	order, err := p.Order()
	if err != nil {
		t.Fatalf("order failed: %v", err)
	}
	want := []string{"area", "mail", "zip"}
	if !equalStrings(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestSetValueUnknownField(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("area"))

	if err := p.SetValue("ghost", "x"); !errors.Is(err, impl.ErrUnknownField) {
		t.Fatalf("unknown field error = %v, want ErrUnknownField", err)
	}
}

func TestSetValueRejectsReadOnly(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, impl.FieldSpec{Name: "serial", ReadOnly: true})

	if err := p.SetValue("serial", "A-1"); !errors.Is(err, impl.ErrReadOnlyField) {
		t.Fatalf("read only error = %v, want ErrReadOnlyField", err)
	}
	state, ok := p.Value("serial")
	if !ok {
		t.Fatal("read only field missing from value lookup")
	}
	if state.Filled {
		t.Fatal("read only field should not be marked filled after rejection")
	}
}

func TestSetValueRecordsOnceAndLatestValue(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("area"))

	mustSet(t, p, "area", "north")
	mustSet(t, p, "area", "north")
	changed := p.Changed()
	if !equalStrings(changed, []string{"area"}) {
		t.Fatalf("changed = %v, want [area]", changed)
	}
	state, ok := p.Value("area")
	if !ok {
		t.Fatal("field area missing")
	}
	if state.Value != "north" || !state.Filled {
		t.Fatalf("state = value %q filled %v, want north and filled", state.Value, state.Filled)
	}

	mustSet(t, p, "area", "south")
	if got := p.Changed(); !equalStrings(got, []string{"area"}) {
		t.Fatalf("changed after second write = %v, want [area]", got)
	}
	state, _ = p.Value("area")
	if state.Value != "south" {
		t.Fatalf("value = %q, want south", state.Value)
	}
}

func TestHiddenFieldRejectedOnSet(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))
	mustDeclare(t, p, plainField("city", "region"))

	if err := p.SetValue("city", "harbor"); !errors.Is(err, impl.ErrFieldHidden) {
		t.Fatalf("hidden field error = %v, want ErrFieldHidden", err)
	}
	state, ok := p.Value("city")
	if !ok {
		t.Fatal("field city missing")
	}
	if state.Visible {
		t.Fatal("city should be hidden while region is empty")
	}
}

func TestVisibleTracksDependencyValues(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))
	mustDeclare(t, p, plainField("city", "region"))
	mustDeclare(t, p, plainField("district", "city"))

	if got := p.Visible(); !equalStrings(got, []string{"region"}) {
		t.Fatalf("visible before fill = %v, want [region]", got)
	}
	mustSet(t, p, "region", "east")
	if got := p.Visible(); !equalStrings(got, []string{"region", "city"}) {
		t.Fatalf("visible after region = %v, want [region city]", got)
	}
}

func TestValidateReportsMissingRequired(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, impl.FieldSpec{Name: "area", Required: true})

	if err := p.Validate(); !errors.Is(err, impl.ErrRequiredMissing) {
		t.Fatalf("missing required error = %v, want ErrRequiredMissing", err)
	}
	mustSet(t, p, "area", "north")
	if err := p.Validate(); err != nil {
		t.Fatalf("validate after fill failed: %v", err)
	}
}

func TestFillAppliesInPlanOrder(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))
	mustDeclare(t, p, plainField("city", "region"))

	result, err := p.Fill(map[string]string{
		"city":   "harbor",
		"region": "east",
	})
	if err != nil {
		t.Fatalf("fill failed: %v", err)
	}
	if !equalStrings(result.Applied, []string{"region", "city"}) {
		t.Fatalf("applied = %v, want [region city]", result.Applied)
	}
	region, _ := p.Value("region")
	city, _ := p.Value("city")
	if region.Value != "east" || city.Value != "harbor" {
		t.Fatalf("filled values = region %q city %q, want east and harbor", region.Value, city.Value)
	}
}

func TestResetClearsValuesAndChanges(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))
	mustDeclare(t, p, plainField("city", "region"))
	mustSet(t, p, "region", "east")

	if err := p.Reset(); err != nil {
		t.Fatalf("reset failed: %v", err)
	}
	if got := p.Changed(); len(got) != 0 {
		t.Fatalf("changed after reset = %v, want empty", got)
	}
	if got := p.Visible(); !equalStrings(got, []string{"region"}) {
		t.Fatalf("visible after reset = %v, want [region]", got)
	}
	state, ok := p.Value("region")
	if !ok || state.Value != "" || state.Filled {
		t.Fatalf("region after reset = %+v, want empty unfilled value", state)
	}
	if got := p.FieldCount(); got != 2 {
		t.Fatalf("field count after reset = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := impl.NewFormFillPlanner()
	mustDeclare(t, p, plainField("region"))
	mustDeclare(t, p, plainField("city", "region"))
	mustSet(t, p, "region", "east")

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewFormFillPlanner()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if got := restored.Visible(); !equalStrings(got, []string{"region", "city"}) {
		t.Fatalf("restored visible = %v, want [region city]", got)
	}
	if got := restored.Changed(); !equalStrings(got, []string{"region"}) {
		t.Fatalf("restored changed = %v, want [region]", got)
	}
	state, ok := restored.Value("region")
	if !ok || state.Value != "east" {
		t.Fatalf("restored region = %+v, want east", state)
	}

	if err := restored.Restore([]byte("not-a-form-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	state, _ = restored.Value("region")
	if state.Value != "east" {
		t.Fatalf("region after corrupt restore = %q, want east", state.Value)
	}
}
