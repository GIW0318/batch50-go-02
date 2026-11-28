package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch50-go-data-analysis2-02"
)

func ledgerLimits() impl.LedgerLimits {
	return impl.LedgerLimits{MaxVersionsPerKey: 4, MaxTotalVersions: 20}
}

func ledgerChange(id, key, value string, day int64) impl.Change {
	return impl.Change{ChangeID: id, Key: key, Value: value, ValidFrom: day}
}

func seedLedger(t *testing.T) *impl.Scd2VersionLedger {
	t.Helper()
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	if _, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", 100)); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if _, err := ledger.Apply(ledgerChange("c2", "cust-1", "silver", 200)); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	return ledger
}

func TestApplyRequiresKey(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	_, err := ledger.Apply(impl.Change{ChangeID: "c1", Value: "gold", ValidFrom: 100})
	if !errors.Is(err, impl.ErrEmptyKey) {
		t.Fatalf("want ErrEmptyKey, got %v", err)
	}
}

func TestApplyRequiresChangeID(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	_, err := ledger.Apply(impl.Change{Key: "cust-1", Value: "gold", ValidFrom: 100})
	if !errors.Is(err, impl.ErrEmptyChange) {
		t.Fatalf("want ErrEmptyChange, got %v", err)
	}
}

func TestApplyRequiresValue(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	_, err := ledger.Apply(impl.Change{ChangeID: "c1", Key: "cust-1", ValidFrom: 100})
	if !errors.Is(err, impl.ErrEmptyValue) {
		t.Fatalf("want ErrEmptyValue, got %v", err)
	}
}

func TestApplyRejectsNegativeDay(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	_, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", -1))
	if !errors.Is(err, impl.ErrInvalidDay) {
		t.Fatalf("want ErrInvalidDay, got %v", err)
	}
}

func TestApplyRejectsInvalidLimits(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(impl.LedgerLimits{MaxVersionsPerKey: 0, MaxTotalVersions: 0})
	_, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", 100))
	if !errors.Is(err, impl.ErrInvalidLimits) {
		t.Fatalf("want ErrInvalidLimits, got %v", err)
	}
}

func TestApplyCreatesCurrentVersion(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	version, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", 100))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if version.Key != "cust-1" || version.Value != "gold" {
		t.Fatalf("want cust-1/gold, got %s/%s", version.Key, version.Value)
	}
	if version.ValidFrom != 100 || version.ValidTo != impl.OpenEnd {
		t.Fatalf("want interval 100..open, got %d..%d", version.ValidFrom, version.ValidTo)
	}
	if !version.Current || version.Revision != 1 {
		t.Fatalf("want current revision 1, got current=%v revision=%d", version.Current, version.Revision)
	}
	if ledger.VersionCount("cust-1") != 1 || ledger.TotalVersions() != 1 {
		t.Fatalf("want one version, got perKey=%d total=%d", ledger.VersionCount("cust-1"), ledger.TotalVersions())
	}
}

func TestApplyClosesPreviousVersion(t *testing.T) {
	ledger := seedLedger(t)
	history := ledger.History("cust-1")
	if len(history) != 2 {
		t.Fatalf("want 2 versions, got %d", len(history))
	}
	if history[0].ValidTo != 200 || history[0].Current {
		t.Fatalf("old version must close at 200, got to=%d current=%v", history[0].ValidTo, history[0].Current)
	}
	if history[0].Revision != 1 || history[1].Revision != 2 {
		t.Fatalf("want revisions 1,2 got %d,%d", history[0].Revision, history[1].Revision)
	}
	if !history[1].Current || history[1].Value != "silver" {
		t.Fatalf("new version mismatch: %+v", history[1])
	}
	if ledger.TotalVersions() != 2 {
		t.Fatalf("want 2 total versions, got %d", ledger.TotalVersions())
	}
}

func TestAsOfSelectsVersionByDay(t *testing.T) {
	ledger := seedLedger(t)
	old, ok := ledger.AsOf("cust-1", 150)
	if !ok || old.Value != "gold" {
		t.Fatalf("as of 150: want gold, got %q ok=%v", old.Value, ok)
	}
	current, ok := ledger.AsOf("cust-1", 250)
	if !ok || current.Value != "silver" {
		t.Fatalf("as of 250: want silver, got %q ok=%v", current.Value, ok)
	}
}

func TestAsOfBeforeFirstVersionIsEmpty(t *testing.T) {
	ledger := seedLedger(t)
	version, ok := ledger.AsOf("cust-1", 99)
	if ok {
		t.Fatalf("day 99 must have no version, got %+v", version)
	}
	if version.Value != "" || version.ValidFrom != 0 {
		t.Fatalf("want zero version, got %+v", version)
	}
}

func TestApplyIsIdempotentByChangeID(t *testing.T) {
	ledger := seedLedger(t)
	again, err := ledger.Apply(ledgerChange("c2", "cust-1", "silver", 200))
	if err != nil {
		t.Fatalf("repeat apply: %v", err)
	}
	if again.ValidFrom != 200 || again.Value != "silver" {
		t.Fatalf("repeat apply must return existing version, got %+v", again)
	}
	if ledger.VersionCount("cust-1") != 2 {
		t.Fatalf("want 2 versions after repeat, got %d", ledger.VersionCount("cust-1"))
	}
	if ledger.AppliedCount() != 2 {
		t.Fatalf("want 2 applied changes, got %d", ledger.AppliedCount())
	}
}

func TestVersionLimitPerKeyEnforced(t *testing.T) {
	limits := impl.LedgerLimits{MaxVersionsPerKey: 2, MaxTotalVersions: 10}
	ledger := impl.NewScd2VersionLedger(limits)
	if _, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", 100)); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if _, err := ledger.Apply(ledgerChange("c2", "cust-1", "silver", 200)); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	_, err := ledger.Apply(ledgerChange("c3", "cust-1", "bronze", 300))
	if !errors.Is(err, impl.ErrVersionLimit) {
		t.Fatalf("want ErrVersionLimit, got %v", err)
	}
	if ledger.VersionCount("cust-1") != 2 {
		t.Fatalf("want 2 versions after rejection, got %d", ledger.VersionCount("cust-1"))
	}
}

func TestTotalVersionLimitEnforced(t *testing.T) {
	limits := impl.LedgerLimits{MaxVersionsPerKey: 5, MaxTotalVersions: 2}
	ledger := impl.NewScd2VersionLedger(limits)
	if _, err := ledger.Apply(ledgerChange("c1", "cust-1", "gold", 100)); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if _, err := ledger.Apply(ledgerChange("c2", "cust-2", "silver", 100)); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	_, err := ledger.Apply(ledgerChange("c3", "cust-3", "bronze", 100))
	if !errors.Is(err, impl.ErrTotalLimit) {
		t.Fatalf("want ErrTotalLimit, got %v", err)
	}
	if ledger.TotalVersions() != 2 {
		t.Fatalf("want 2 total versions, got %d", ledger.TotalVersions())
	}
}

func TestDeleteClosesCurrentVersion(t *testing.T) {
	ledger := seedLedger(t)
	if err := ledger.Delete("cust-1", 300); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := ledger.Current("cust-1"); ok {
		t.Fatal("deleted key must not report a current version")
	}
	if err := ledger.Delete("missing", 300); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestSnapshotRestoreKeepsHistory(t *testing.T) {
	ledger := seedLedger(t)
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewScd2VersionLedger(ledgerLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.History("cust-1"), ledger.History("cust-1")) {
		t.Fatalf("history mismatch: want %+v, got %+v", ledger.History("cust-1"), restored.History("cust-1"))
	}
	if restored.AppliedCount() != ledger.AppliedCount() {
		t.Fatalf("applied count mismatch: want %d, got %d", ledger.AppliedCount(), restored.AppliedCount())
	}
	current, ok := restored.Current("cust-1")
	if !ok || current.Value != "silver" || current.ValidTo != impl.OpenEnd {
		t.Fatalf("restored current mismatch: %+v", current)
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	ledger := impl.NewScd2VersionLedger(ledgerLimits())
	if err := ledger.Restore([]byte("broken ledger")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
}
