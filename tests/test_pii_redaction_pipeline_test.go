package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch50-go-safety-other2-03"
)

func pipelineLimits() impl.PipelineLimits {
	return impl.PipelineLimits{
		MaxTextLen:          256,
		MaxSpansPerText:     3,
		MaxMarkersPerTenant: 8,
	}
}

func newPipeline(t *testing.T) *impl.PiiRedactionPipeline {
	t.Helper()
	pipeline := impl.NewPiiRedactionPipeline(pipelineLimits())
	for _, spec := range []impl.DetectorSpec{
		{Name: "email", Kind: impl.KindEmail, Priority: 10},
		{Name: "phone", Kind: impl.KindPhone, Priority: 20},
		{Name: "idcard", Kind: impl.KindIDCard, Priority: 30},
	} {
		if err := pipeline.RegisterDetector(spec); err != nil {
			t.Fatalf("register %s detector: %v", spec.Name, err)
		}
	}
	return pipeline
}

func TestRegisterDetectorRejectsBlankName(t *testing.T) {
	pipeline := impl.NewPiiRedactionPipeline(pipelineLimits())
	if err := pipeline.RegisterDetector(impl.DetectorSpec{Name: "  ", Kind: impl.KindEmail, Priority: 1}); !errors.Is(err, impl.ErrBlankDetector) {
		t.Fatalf("blank detector error = %v, want ErrBlankDetector", err)
	}
	if n := len(pipeline.Detectors()); n != 0 {
		t.Fatalf("detector count after rejected registration = %d, want 0", n)
	}
}

func TestRegisterDetectorRejectsDuplicateName(t *testing.T) {
	pipeline := impl.NewPiiRedactionPipeline(pipelineLimits())
	spec := impl.DetectorSpec{Name: "email", Kind: impl.KindEmail, Priority: 10}
	if err := pipeline.RegisterDetector(spec); err != nil {
		t.Fatalf("first registration: %v", err)
	}
	if err := pipeline.RegisterDetector(spec); !errors.Is(err, impl.ErrDuplicateDetector) {
		t.Fatalf("duplicate detector error = %v, want ErrDuplicateDetector", err)
	}
	if n := len(pipeline.Detectors()); n != 1 {
		t.Fatalf("detector count after duplicate = %d, want 1", n)
	}
}

func TestRegisterDetectorRejectsUnknownKind(t *testing.T) {
	pipeline := impl.NewPiiRedactionPipeline(pipelineLimits())
	if err := pipeline.RegisterDetector(impl.DetectorSpec{Name: "iban", Kind: "iban", Priority: 5}); !errors.Is(err, impl.ErrUnknownKind) {
		t.Fatalf("unknown kind error = %v, want ErrUnknownKind", err)
	}
	if err := pipeline.RegisterDetector(impl.DetectorSpec{Name: "email", Kind: impl.KindEmail, Priority: 0}); !errors.Is(err, impl.ErrBadPriority) {
		t.Fatalf("zero priority error = %v, want ErrBadPriority", err)
	}
}

func TestDetectorsSortedByPriority(t *testing.T) {
	pipeline := newPipeline(t)
	specs := pipeline.Detectors()
	if len(specs) != 3 {
		t.Fatalf("detector count = %d, want 3", len(specs))
	}
	want := []string{"idcard", "phone", "email"}
	for i, name := range want {
		if specs[i].Name != name {
			t.Fatalf("detector order = %v, want %v", specs, want)
		}
	}
}

func TestDetectFindsEmail(t *testing.T) {
	pipeline := newPipeline(t)
	text := "contact alice@example.com and bob@example.org now"
	spans, err := pipeline.Detect(text)
	if err != nil {
		t.Fatalf("detect emails: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("email span count = %d, want 2", len(spans))
	}
	for i, want := range []string{"alice@example.com", "bob@example.org"} {
		if text[spans[i].Start:spans[i].End] != want {
			t.Fatalf("span %d covers %q, want %q", i, text[spans[i].Start:spans[i].End], want)
		}
		if spans[i].Kind != impl.KindEmail {
			t.Fatalf("span %d kind = %s, want email", i, spans[i].Kind)
		}
	}
}

func TestDetectFindsPhone(t *testing.T) {
	pipeline := newPipeline(t)
	text := "call 13800138000 or 13900139000 today"
	spans, err := pipeline.Detect(text)
	if err != nil {
		t.Fatalf("detect phones: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("phone span count = %d, want 2", len(spans))
	}
	for i, want := range []string{"13800138000", "13900139000"} {
		if text[spans[i].Start:spans[i].End] != want {
			t.Fatalf("span %d covers %q, want %q", i, text[spans[i].Start:spans[i].End], want)
		}
		if spans[i].Kind != impl.KindPhone {
			t.Fatalf("span %d kind = %s, want phone", i, spans[i].Kind)
		}
	}
}

func TestDetectRejectsTextTooLong(t *testing.T) {
	limits := impl.PipelineLimits{MaxTextLen: 16, MaxSpansPerText: 4, MaxMarkersPerTenant: 4}
	pipeline := impl.NewPiiRedactionPipeline(limits)
	if err := pipeline.RegisterDetector(impl.DetectorSpec{Name: "email", Kind: impl.KindEmail, Priority: 10}); err != nil {
		t.Fatalf("register detector: %v", err)
	}
	if _, err := pipeline.Detect("alice@example.com is longer than the limit"); !errors.Is(err, impl.ErrTextTooLong) {
		t.Fatalf("long text error = %v, want ErrTextTooLong", err)
	}
}

func TestDetectRejectsTooManySpans(t *testing.T) {
	pipeline := newPipeline(t)
	text := "a@x.com b@x.com c@x.com d@x.com"
	if _, err := pipeline.Detect(text); !errors.Is(err, impl.ErrTooManySpans) {
		t.Fatalf("span overflow error = %v, want ErrTooManySpans", err)
	}
}

func TestMergeSortsDisjointSpans(t *testing.T) {
	pipeline := newPipeline(t)
	merged := pipeline.Merge([]impl.Span{
		{Start: 10, End: 20, Kind: impl.KindEmail, Detector: "email"},
		{Start: 0, End: 5, Kind: impl.KindPhone, Detector: "phone"},
	})
	if len(merged) != 2 {
		t.Fatalf("merged span count = %d, want 2", len(merged))
	}
	if merged[0].Start != 0 || merged[0].End != 5 {
		t.Fatalf("first merged span = %+v, want [0,5)", merged[0])
	}
	if merged[1].Start != 10 || merged[1].End != 20 {
		t.Fatalf("second merged span = %+v, want [10,20)", merged[1])
	}
}

func TestMergeDropsExactDuplicates(t *testing.T) {
	pipeline := newPipeline(t)
	merged := pipeline.Merge([]impl.Span{
		{Start: 3, End: 9, Kind: impl.KindEmail, Detector: "email"},
		{Start: 3, End: 9, Kind: impl.KindEmail, Detector: "idcard"},
	})
	if len(merged) != 1 {
		t.Fatalf("merged span count = %d, want 1", len(merged))
	}
	if merged[0].Start != 3 || merged[0].End != 9 {
		t.Fatalf("merged span = %+v, want [3,9)", merged[0])
	}
}

func TestTokenStablePerTenant(t *testing.T) {
	pipeline := newPipeline(t)
	first, err := pipeline.Token("tenant-a", "alice@example.com")
	if err != nil {
		t.Fatalf("first token: %v", err)
	}
	if first == "" {
		t.Fatal("token must not be empty")
	}
	second, err := pipeline.Token("tenant-a", "alice@example.com")
	if err != nil {
		t.Fatalf("repeated token: %v", err)
	}
	if second != first {
		t.Fatalf("repeated token = %q, want %q", second, first)
	}
	other, err := pipeline.Token("tenant-b", "alice@example.com")
	if err != nil {
		t.Fatalf("other tenant token: %v", err)
	}
	if other == first {
		t.Fatalf("token %q is shared across tenants", other)
	}
	markers := pipeline.Markers("tenant-a")
	if len(markers) != 1 || markers[0].Value != "alice@example.com" || markers[0].Token != first {
		t.Fatalf("tenant-a markers = %+v, want one marker for the email", markers)
	}
}

func TestRedactReplacesValueWithMarker(t *testing.T) {
	pipeline := newPipeline(t)
	result, err := pipeline.Redact("tenant-a", "mail alice@example.com now")
	if err != nil {
		t.Fatalf("redact: %v", err)
	}
	if result.Redacted != 1 || len(result.Spans) != 1 || len(result.Tokens) != 1 {
		t.Fatalf("redaction result = %+v, want one replaced span", result)
	}
	if strings.Contains(result.Text, "alice@example.com") {
		t.Fatalf("redacted text %q still holds the raw address", result.Text)
	}
	if !strings.Contains(result.Text, result.Tokens[0]) {
		t.Fatalf("redacted text %q does not hold token %q", result.Text, result.Tokens[0])
	}
}

func TestRedactSkipsAllowListedValue(t *testing.T) {
	pipeline := newPipeline(t)
	if err := pipeline.Allow("tenant-a", "support@example.com"); err != nil {
		t.Fatalf("allow value: %v", err)
	}
	text := "escalate to support@example.com now"
	result, err := pipeline.Redact("tenant-a", text)
	if err != nil {
		t.Fatalf("redact: %v", err)
	}
	if result.Text != text {
		t.Fatalf("allowed text was rewritten to %q", result.Text)
	}
	if result.Redacted != 0 || len(result.Spans) != 0 {
		t.Fatalf("redaction result = %+v, want no replaced span", result)
	}
	if !pipeline.Allowed("tenant-a", "support@example.com") {
		t.Fatal("allow list must contain the value")
	}
	if pipeline.Allowed("tenant-b", "support@example.com") {
		t.Fatal("allow list leaked into another tenant")
	}
}

func TestRedactIsIdempotent(t *testing.T) {
	pipeline := newPipeline(t)
	first, err := pipeline.Redact("tenant-a", "mail alice@example.com now")
	if err != nil {
		t.Fatalf("first redaction: %v", err)
	}
	second, err := pipeline.Redact("tenant-a", first.Text)
	if err != nil {
		t.Fatalf("second redaction: %v", err)
	}
	if second.Text != first.Text {
		t.Fatalf("second pass changed text to %q, want %q", second.Text, first.Text)
	}
	if second.Redacted != 0 || len(second.Spans) != 0 {
		t.Fatalf("second pass result = %+v, want no replaced span", second)
	}
}

func TestSnapshotRestoreKeepsMarkers(t *testing.T) {
	pipeline := newPipeline(t)
	token, err := pipeline.Token("tenant-a", "alice@example.com")
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	data, err := pipeline.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot returned no bytes")
	}
	restored := impl.NewPiiRedactionPipeline(pipelineLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	again, err := restored.Token("tenant-a", "alice@example.com")
	if err != nil {
		t.Fatalf("token after restore: %v", err)
	}
	if again != token {
		t.Fatalf("token after restore = %q, want %q", again, token)
	}
	if markers := restored.Markers("tenant-a"); len(markers) != 1 {
		t.Fatalf("marker count after restore = %d, want 1", len(markers))
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if markers := restored.Markers("tenant-a"); len(markers) != 1 {
		t.Fatalf("marker count after failed restore = %d, want 1", len(markers))
	}
}
