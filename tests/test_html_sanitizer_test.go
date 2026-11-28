package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch50-go-safety-other2-04"
)

func sanitizerPolicy() impl.SanitizerPolicy {
	return impl.SanitizerPolicy{
		MaxDepth:       4,
		MaxAttrsPerTag: 3,
		MaxOutputLen:   512,
	}
}

func newSanitizer(t *testing.T) *impl.HtmlSanitizer {
	t.Helper()
	sanitizer := impl.NewHtmlSanitizer(sanitizerPolicy())
	for _, tag := range []struct {
		name  string
		attrs []string
	}{
		{name: "p"},
		{name: "div"},
		{name: "strong"},
		{name: "a", attrs: []string{"href", "title"}},
	} {
		if err := sanitizer.AllowTag(tag.name, tag.attrs); err != nil {
			t.Fatalf("allow tag %s: %v", tag.name, err)
		}
	}
	return sanitizer
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func TestAllowTagRejectsBlankName(t *testing.T) {
	sanitizer := impl.NewHtmlSanitizer(sanitizerPolicy())
	if err := sanitizer.AllowTag("   ", nil); !errors.Is(err, impl.ErrBlankTag) {
		t.Fatalf("blank tag error = %v, want ErrBlankTag", err)
	}
	if n := len(sanitizer.AllowedTags()); n != 0 {
		t.Fatalf("allowed tag count after rejected request = %d, want 0", n)
	}
}

func TestAllowTagNormalizesName(t *testing.T) {
	sanitizer := impl.NewHtmlSanitizer(sanitizerPolicy())
	if err := sanitizer.AllowTag("DIV", []string{"CLASS", "Id"}); err != nil {
		t.Fatalf("allow uppercase tag: %v", err)
	}
	tags := sanitizer.AllowedTags()
	if len(tags) != 1 || tags[0] != "div" {
		t.Fatalf("allowed tags = %v, want [div]", tags)
	}
	attrs, ok := sanitizer.TagAttrs("div")
	if !ok {
		t.Fatal("TagAttrs must resolve the registered tag")
	}
	if len(attrs) != 2 || attrs[0] != "class" || attrs[1] != "id" {
		t.Fatalf("tag attrs = %v, want [class id]", attrs)
	}
}

func TestAllowedTagsSorted(t *testing.T) {
	sanitizer := newSanitizer(t)
	tags := sanitizer.AllowedTags()
	want := []string{"a", "div", "p", "strong"}
	if len(tags) != len(want) {
		t.Fatalf("allowed tags = %v, want %v", tags, want)
	}
	for i := range want {
		if tags[i] != want[i] {
			t.Fatalf("allowed tags = %v, want %v", tags, want)
		}
	}
}

func TestSanitizeKeepsAllowedTag(t *testing.T) {
	sanitizer := newSanitizer(t)
	result, err := sanitizer.Sanitize("<p>hello</p>")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if result.Output != "<p>hello</p>" {
		t.Fatalf("output = %q, want <p>hello</p>", result.Output)
	}
	if len(result.DroppedTags) != 0 || result.Truncated {
		t.Fatalf("result = %+v, want nothing dropped or truncated", result)
	}
}

func TestSanitizeDropsUnknownTag(t *testing.T) {
	sanitizer := newSanitizer(t)
	result, err := sanitizer.Sanitize("<blink>hi</blink>")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if strings.Contains(result.Output, "blink") {
		t.Fatalf("output %q still carries the unknown tag", result.Output)
	}
	if result.Output != "hi" {
		t.Fatalf("output = %q, want the text content kept", result.Output)
	}
	if !containsString(result.DroppedTags, "blink") {
		t.Fatalf("dropped tags = %v, want [blink]", result.DroppedTags)
	}
}

func TestSanitizeDropsEventAttribute(t *testing.T) {
	sanitizer := newSanitizer(t)
	result, err := sanitizer.Sanitize(`<a href="/x" onclick="evil()">go</a>`)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if result.Output != `<a href="/x">go</a>` {
		t.Fatalf("output = %q, want <a href=\"/x\">go</a>", result.Output)
	}
	if !containsString(result.DroppedAttrs, "onclick") {
		t.Fatalf("dropped attrs = %v, want [onclick]", result.DroppedAttrs)
	}
}

func TestSanitizeDropsBadProtocolAttribute(t *testing.T) {
	sanitizer := newSanitizer(t)
	result, err := sanitizer.Sanitize(`<a href="javascript:alert(1)" title="t">go</a>`)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if result.Output != `<a title="t">go</a>` {
		t.Fatalf("output = %q, want the javascript attribute stripped", result.Output)
	}
	if !containsString(result.DroppedAttrs, "href") {
		t.Fatalf("dropped attrs = %v, want [href]", result.DroppedAttrs)
	}
}

func TestValidateAttrRejectsUnknownAttr(t *testing.T) {
	sanitizer := newSanitizer(t)
	if err := sanitizer.ValidateAttr("p", "style", "color:red"); !errors.Is(err, impl.ErrAttrNotAllowed) {
		t.Fatalf("unlisted attr error = %v, want ErrAttrNotAllowed", err)
	}
	if err := sanitizer.ValidateAttr("a", "onmouseover", "x"); !errors.Is(err, impl.ErrEventAttribute) {
		t.Fatalf("event attr error = %v, want ErrEventAttribute", err)
	}
	if err := sanitizer.ValidateAttr("a", "href", "javascript:alert(1)"); !errors.Is(err, impl.ErrBadProtocol) {
		t.Fatalf("bad protocol error = %v, want ErrBadProtocol", err)
	}
	if err := sanitizer.ValidateAttr("a", "href", "https://example.com/docs"); err != nil {
		t.Fatalf("https attr rejected: %v", err)
	}
}

func TestSanitizeDoesNotDoubleDecodeText(t *testing.T) {
	sanitizer := newSanitizer(t)
	input := "<p>&amp;amp; &lt;b&gt;</p>"
	result, err := sanitizer.Sanitize(input)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if result.Output != input {
		t.Fatalf("output = %q, want the text node copied verbatim", result.Output)
	}
}

func TestSanitizeTruncatesOverDepthBudget(t *testing.T) {
	sanitizer := newSanitizer(t)
	input := strings.Repeat("<div>", 8) + "x" + strings.Repeat("</div>", 8)
	result, err := sanitizer.Sanitize(input)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if !result.Truncated {
		t.Fatal("deeply nested input must be reported as truncated")
	}
	if n := strings.Count(result.Output, "<div>"); n != 4 {
		t.Fatalf("kept %d nested div elements, want 4", n)
	}
}

func TestSanitizeClosesUnclosedTags(t *testing.T) {
	sanitizer := newSanitizer(t)
	result, err := sanitizer.Sanitize("<p><strong>bold")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if result.Output != "<p><strong>bold</strong></p>" {
		t.Fatalf("output = %q, want both tags closed", result.Output)
	}
}

func TestSanitizeRejectsOutputOverLimit(t *testing.T) {
	policy := impl.SanitizerPolicy{MaxDepth: 4, MaxAttrsPerTag: 2, MaxOutputLen: 16}
	sanitizer := impl.NewHtmlSanitizer(policy)
	if err := sanitizer.AllowTag("p", nil); err != nil {
		t.Fatalf("allow tag: %v", err)
	}
	if _, err := sanitizer.Sanitize("<p>a much longer body than the limit</p>"); !errors.Is(err, impl.ErrOutputTooLong) {
		t.Fatalf("long output error = %v, want ErrOutputTooLong", err)
	}
}

func TestSanitizeIsIdempotent(t *testing.T) {
	sanitizer := newSanitizer(t)
	input := `<p>hi <a href="/x" title="t">link</a></p>`
	first, err := sanitizer.Sanitize(input)
	if err != nil {
		t.Fatalf("first sanitize: %v", err)
	}
	second, err := sanitizer.Sanitize(first.Output)
	if err != nil {
		t.Fatalf("second sanitize: %v", err)
	}
	if second.Output != first.Output {
		t.Fatalf("second pass output = %q, want %q", second.Output, first.Output)
	}
	if len(second.DroppedAttrs) != 0 || len(second.DroppedTags) != 0 {
		t.Fatalf("second pass dropped %v / %v, want nothing dropped", second.DroppedTags, second.DroppedAttrs)
	}
}

func TestSanitizeRejectsTooManyAttributes(t *testing.T) {
	sanitizer := impl.NewHtmlSanitizer(sanitizerPolicy())
	if err := sanitizer.AllowTag("span", []string{"class", "id", "title", "lang"}); err != nil {
		t.Fatalf("allow span: %v", err)
	}
	input := `<span class="c" id="i" title="t" lang="en">body</span>`
	if _, err := sanitizer.Sanitize(input); !errors.Is(err, impl.ErrTooManyAttrs) {
		t.Fatalf("attribute overflow error = %v, want ErrTooManyAttrs", err)
	}
}

func TestSnapshotRestoreKeepsPolicy(t *testing.T) {
	sanitizer := newSanitizer(t)
	if err := sanitizer.SetDepthBudget(6); err != nil {
		t.Fatalf("set depth budget: %v", err)
	}
	data, err := sanitizer.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot returned no bytes")
	}
	restored := impl.NewHtmlSanitizer(impl.SanitizerPolicy{MaxDepth: 2, MaxAttrsPerTag: 1, MaxOutputLen: 32})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	tags := restored.AllowedTags()
	if len(tags) != 4 || tags[3] != "strong" {
		t.Fatalf("restored allowed tags = %v, want the four registered tags", tags)
	}
	if got := restored.Policy().MaxDepth; got != 6 {
		t.Fatalf("restored depth budget = %d, want 6", got)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if n := len(restored.AllowedTags()); n != 4 {
		t.Fatalf("allowed tags after failed restore = %d, want 4", n)
	}
}
