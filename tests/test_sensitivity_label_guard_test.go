package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other2-01"
)

func labelLimits() impl.LabelLimits {
	return impl.LabelLimits{
		MaxBatchFields:    3,
		MaxFieldsPerAsset: 6,
		MinAggregateGroup: 5,
	}
}

func emailFixture(t *testing.T) *impl.SensitivityLabelGuard {
	t.Helper()
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	if err := guard.LabelField("asset-a", "email", impl.LevelRestricted, []string{impl.CategoryPII, impl.CategoryCredential}); err != nil {
		t.Fatalf("label email field: %v", err)
	}
	return guard
}

func sameStrings(got, want []string) bool {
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

func TestLabelFieldRejectsBlankAsset(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	if err := guard.LabelField("   ", "email", impl.LevelPublic, nil); !errors.Is(err, impl.ErrBlankAsset) {
		t.Fatalf("blank asset error = %v, want ErrBlankAsset", err)
	}
	if n := len(guard.FieldLabels("asset-a")); n != 0 {
		t.Fatalf("field labels after rejected request = %d, want 0", n)
	}
}

func TestLabelFieldRejectsUnknownLevelAndCategory(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	if err := guard.LabelField("asset-a", "email", "secret", nil); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("unknown level error = %v, want ErrUnknownLevel", err)
	}
	if err := guard.LabelField("asset-a", "email", impl.LevelInternal, []string{"gossip"}); !errors.Is(err, impl.ErrUnknownCategory) {
		t.Fatalf("unknown category error = %v, want ErrUnknownCategory", err)
	}
	if got := guard.Version("asset-a"); got != 0 {
		t.Fatalf("asset version after rejected labels = %d, want 0", got)
	}
}

func TestLabelFieldIsIdempotentOnRepeat(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	if err := guard.LabelField("asset-a", "email", impl.LevelConfidential, []string{impl.CategoryFinancial}); err != nil {
		t.Fatalf("first label: %v", err)
	}
	if got := guard.Version("asset-a"); got != 1 {
		t.Fatalf("asset version after first label = %d, want 1", got)
	}
	if err := guard.LabelField("asset-a", "email", impl.LevelConfidential, []string{impl.CategoryFinancial}); err != nil {
		t.Fatalf("repeated label must be idempotent: %v", err)
	}
	if got := guard.Version("asset-a"); got != 1 {
		t.Fatalf("asset version after idempotent repeat = %d, want 1", got)
	}
	label, ok := guard.Label("asset-a", "email")
	if !ok {
		t.Fatal("email label disappeared after idempotent repeat")
	}
	if !sameStrings(label.Categories, []string{impl.CategoryFinancial}) {
		t.Fatalf("categories = %v, want [financial]", label.Categories)
	}
}

func TestLabelFieldBumpsVersionOnChange(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	if err := guard.LabelField("asset-a", "phone", impl.LevelInternal, nil); err != nil {
		t.Fatalf("first label: %v", err)
	}
	if err := guard.LabelField("asset-a", "phone", impl.LevelConfidential, []string{impl.CategoryPII}); err != nil {
		t.Fatalf("second label: %v", err)
	}
	if got := guard.Version("asset-a"); got != 2 {
		t.Fatalf("asset version after change = %d, want 2", got)
	}
	label, ok := guard.Label("asset-a", "phone")
	if !ok {
		t.Fatal("phone label missing after change")
	}
	if label.Level != impl.LevelConfidential || label.Version != 2 {
		t.Fatalf("label = %+v, want level confidential at version 2", label)
	}
}

func TestBatchLabelEnforcesFieldLimit(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	assigns := []impl.FieldAssign{
		{Field: "f1", Level: impl.LevelPublic},
		{Field: "f2", Level: impl.LevelInternal},
		{Field: "f3", Level: impl.LevelInternal},
		{Field: "f4", Level: impl.LevelConfidential},
	}
	if _, err := guard.BatchLabel("asset-a", assigns); !errors.Is(err, impl.ErrBatchLimit) {
		t.Fatalf("oversized batch error = %v, want ErrBatchLimit", err)
	}
	if n := len(guard.FieldLabels("asset-a")); n != 0 {
		t.Fatalf("fields written by rejected batch = %d, want 0", n)
	}
}

func TestBatchLabelRejectsDuplicateField(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	assigns := []impl.FieldAssign{
		{Field: "f1", Level: impl.LevelPublic},
		{Field: "f2", Level: impl.LevelInternal},
		{Field: "f1", Level: impl.LevelConfidential},
	}
	if _, err := guard.BatchLabel("asset-a", assigns); !errors.Is(err, impl.ErrDuplicateField) {
		t.Fatalf("duplicate field error = %v, want ErrDuplicateField", err)
	}
	if got := guard.Version("asset-a"); got != 0 {
		t.Fatalf("asset version after rejected batch = %d, want 0", got)
	}
}

func TestLabelReportsMissingField(t *testing.T) {
	guard := emailFixture(t)
	if _, ok := guard.Label("asset-a", "missing"); ok {
		t.Fatal("missing field must not resolve")
	}
	labels := guard.FieldLabels("asset-a")
	if len(labels) != 1 || labels[0].Field != "email" {
		t.Fatalf("field labels = %+v, want only email", labels)
	}
}

func TestJoinTakesHigherLevel(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	left := impl.FieldLabel{AssetID: "asset-a", Field: "email", Level: impl.LevelInternal, Categories: []string{impl.CategoryFinancial}, Version: 1}
	right := impl.FieldLabel{AssetID: "asset-a", Field: "id_card", Level: impl.LevelRestricted, Categories: []string{impl.CategoryHealth}, Version: 2}
	joined, err := guard.Join(left, right)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if joined.Level != impl.LevelRestricted {
		t.Fatalf("joined level = %s, want restricted", joined.Level)
	}
	if !sameStrings(joined.Categories, []string{impl.CategoryFinancial, impl.CategoryHealth}) {
		t.Fatalf("joined categories = %v, want [financial health]", joined.Categories)
	}
}

func TestPropagateMaskDropsCategory(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	base := impl.FieldLabel{AssetID: "asset-a", Field: "pan", Level: impl.LevelConfidential, Categories: []string{impl.CategoryCredential, impl.CategoryPII}, Version: 3}
	out, err := guard.Propagate(base, impl.Transform{Kind: impl.TransformMask, Removed: []string{impl.CategoryCredential}})
	if err != nil {
		t.Fatalf("propagate mask: %v", err)
	}
	if out.Level != impl.LevelConfidential {
		t.Fatalf("masked level = %s, want confidential", out.Level)
	}
	if !sameStrings(out.Categories, []string{impl.CategoryPII}) {
		t.Fatalf("masked categories = %v, want [pii]", out.Categories)
	}
}

func TestPropagateRejectsUnknownTransform(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	base := impl.FieldLabel{AssetID: "asset-a", Field: "pan", Level: impl.LevelInternal, Version: 1}
	if _, err := guard.Propagate(base, impl.Transform{Kind: "shuffle"}); !errors.Is(err, impl.ErrUnknownTransform) {
		t.Fatalf("unknown transform error = %v, want ErrUnknownTransform", err)
	}
}

func TestAggregateRejectsSmallGroup(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	spec := impl.AggregateSpec{AssetID: "asset-a", GroupCount: 3, GroupKeys: []string{"region"}, Measures: []string{"sum(amount)"}}
	if _, err := guard.Aggregate(spec); !errors.Is(err, impl.ErrAggregateTooSmall) {
		t.Fatalf("small group error = %v, want ErrAggregateTooSmall", err)
	}
}

func TestAggregateHappyPathDowngrades(t *testing.T) {
	guard := impl.NewSensitivityLabelGuard(labelLimits())
	spec := impl.AggregateSpec{AssetID: "asset-a", GroupCount: 9, GroupKeys: []string{"region"}, Measures: []string{"sum(amount)", "count(*)"}}
	label, err := guard.Aggregate(spec)
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if label.Level != impl.LevelInternal {
		t.Fatalf("aggregate level = %s, want internal", label.Level)
	}
	if len(label.Categories) != 0 {
		t.Fatalf("aggregate categories = %v, want none", label.Categories)
	}
}

func TestExportRejectsInsufficientDestination(t *testing.T) {
	guard := emailFixture(t)
	if err := guard.SetDestinationMax("vendor-portal", impl.LevelInternal); err != nil {
		t.Fatalf("register destination: %v", err)
	}
	record, err := guard.Export("asset-a", "vendor-portal", []string{"email"})
	if !errors.Is(err, impl.ErrDestinationLevel) {
		t.Fatalf("export to weak destination error = %v, want ErrDestinationLevel", err)
	}
	if record.Allowed {
		t.Fatal("denied export must report Allowed false")
	}
	if err := guard.SetDestinationMax("warehouse", impl.LevelRestricted); err != nil {
		t.Fatalf("register strong destination: %v", err)
	}
	record, err = guard.Export("asset-a", "warehouse", []string{"email"})
	if err != nil {
		t.Fatalf("export to strong destination: %v", err)
	}
	if !record.Allowed || record.MaxLevel != impl.LevelRestricted {
		t.Fatalf("allowed export record = %+v, want Allowed true at restricted", record)
	}
}

func TestConcurrentLabelKeepsVersionMonotonic(t *testing.T) {
	limits := impl.LabelLimits{MaxBatchFields: 32, MaxFieldsPerAsset: 32, MinAggregateGroup: 2}
	guard := impl.NewSensitivityLabelGuard(limits)
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = guard.LabelField("asset-a", fmt.Sprintf("f%d", idx), impl.LevelInternal, []string{impl.CategoryPII})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d label error: %v", i, err)
		}
	}
	if got := guard.Version("asset-a"); got != workers {
		t.Fatalf("asset version after concurrent labels = %d, want %d", got, workers)
	}
	if n := len(guard.FieldLabels("asset-a")); n != workers {
		t.Fatalf("field count after concurrent labels = %d, want %d", n, workers)
	}
}

func TestSnapshotRestoreKeepsLabels(t *testing.T) {
	guard := emailFixture(t)
	if err := guard.LabelField("asset-a", "phone", impl.LevelConfidential, []string{impl.CategoryPII}); err != nil {
		t.Fatalf("label phone: %v", err)
	}
	data, err := guard.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot returned no bytes")
	}
	restored := impl.NewSensitivityLabelGuard(labelLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	label, ok := restored.Label("asset-a", "email")
	if !ok || label.Level != impl.LevelRestricted {
		t.Fatalf("restored email label = %+v ok=%v, want restricted", label, ok)
	}
	if got := restored.Version("asset-a"); got != 2 {
		t.Fatalf("restored asset version = %d, want 2", got)
	}
	if err := restored.Restore([]byte("not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Label("asset-a", "email"); !ok {
		t.Fatal("failed restore must not drop the current labels")
	}
}
