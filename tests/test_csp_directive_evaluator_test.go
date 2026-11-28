package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln-03"
)

func evaluator() *impl.CspDirectiveEvaluator {
	return impl.NewCspDirectiveEvaluator("https://app.example.com")
}

func TestLoadRejectsEmptyPolicy(t *testing.T) {
	e := evaluator()
	for _, input := range []string{"", "   ", " ; ; "} {
		if err := e.Load(input); !errors.Is(err, impl.ErrEmptyPolicy) {
			t.Fatalf("Load(%q) error = %v, want ErrEmptyPolicy", input, err)
		}
	}
}

func TestLoadRejectsUnknownDirective(t *testing.T) {
	e := evaluator()
	err := e.Load("script-src 'self'; fancy-src 'none'")
	if !errors.Is(err, impl.ErrUnknownDirective) {
		t.Fatalf("unknown directive error = %v, want ErrUnknownDirective", err)
	}
}

func TestLoadRejectsDuplicateDirective(t *testing.T) {
	e := evaluator()
	err := e.Load("script-src 'self'; script-src 'none'")
	if !errors.Is(err, impl.ErrDuplicateDirective) {
		t.Fatalf("duplicate directive error = %v, want ErrDuplicateDirective", err)
	}
}

func TestEffectiveFallsBackToDefaultSrc(t *testing.T) {
	e := evaluator()
	if err := e.Load("default-src 'self'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	for _, directive := range []string{"default-src", "img-src", "script-src"} {
		sources, err := e.Effective(directive)
		if err != nil {
			t.Fatalf("Effective(%q) failed: %v", directive, err)
		}
		if len(sources) != 1 {
			t.Fatalf("Effective(%q) returned %d sources, want 1", directive, len(sources))
		}
		if sources[0].Kind != impl.SourceKindSelf {
			t.Fatalf("Effective(%q) kind = %q, want %q", directive, sources[0].Kind, impl.SourceKindSelf)
		}
	}
}

func TestEffectiveRequiresLoadedPolicy(t *testing.T) {
	e := evaluator()
	if _, err := e.Effective("script-src"); !errors.Is(err, impl.ErrNotLoaded) {
		t.Fatalf("Effective before Load error = %v, want ErrNotLoaded", err)
	}
	if _, err := e.Allows("img-src", "https://app.example.com/x.png", impl.Context{}); !errors.Is(err, impl.ErrNotLoaded) {
		t.Fatalf("Allows before Load error = %v, want ErrNotLoaded", err)
	}
}

func TestAllowsSelfOnlyForSameOrigin(t *testing.T) {
	e := evaluator()
	if err := e.Load("default-src 'self'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	allowed, err := e.Allows("img-src", "https://app.example.com/logo.png", impl.Context{})
	if err != nil {
		t.Fatalf("same-origin Allows failed: %v", err)
	}
	if !allowed {
		t.Fatal("same-origin source was not allowed")
	}
	allowed, err = e.Allows("img-src", "https://evil.example.com/logo.png", impl.Context{})
	if err != nil {
		t.Fatalf("cross-origin Allows failed: %v", err)
	}
	if allowed {
		t.Fatal("cross-origin source was allowed by 'self'")
	}
}

func TestWildcardDoesNotMatchBareDomain(t *testing.T) {
	e := evaluator()
	if err := e.Load("script-src *.cdn.example.com"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	allowed, err := e.Allows("script-src", "https://a.cdn.example.com/app.js", impl.Context{})
	if err != nil {
		t.Fatalf("subdomain Allows failed: %v", err)
	}
	if !allowed {
		t.Fatal("subdomain source was not allowed by wildcard")
	}
	allowed, err = e.Allows("script-src", "https://cdn.example.com/app.js", impl.Context{})
	if err != nil {
		t.Fatalf("bare domain Allows failed: %v", err)
	}
	if allowed {
		t.Fatal("bare domain was allowed by a subdomain wildcard")
	}
}

func TestSourcePathPrefixMatching(t *testing.T) {
	e := evaluator()
	if err := e.Load("img-src https://cdn.example.com/assets/"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	allowed, err := e.Allows("img-src", "https://cdn.example.com/assets/logo.png", impl.Context{})
	if err != nil {
		t.Fatalf("prefix Allows failed: %v", err)
	}
	if !allowed {
		t.Fatal("source under the configured path prefix was not allowed")
	}
	allowed, err = e.Allows("img-src", "https://cdn.example.com/other/logo.png", impl.Context{})
	if err != nil {
		t.Fatalf("outside prefix Allows failed: %v", err)
	}
	if allowed {
		t.Fatal("source outside the path prefix was allowed")
	}
}

func TestNonceAppliesOnlyToScriptAndStyle(t *testing.T) {
	e := evaluator()
	if err := e.Load("default-src 'none'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if err := e.SetNonce("abc123"); err != nil {
		t.Fatalf("SetNonce failed: %v", err)
	}
	allowed, err := e.Allows("script-src", "", impl.Context{Nonce: "abc123"})
	if err != nil || !allowed {
		t.Fatalf("script nonce result = %v, %v; want true, nil", allowed, err)
	}
	allowed, err = e.Allows("script-src", "", impl.Context{Nonce: "wrong"})
	if err != nil || allowed {
		t.Fatalf("wrong nonce result = %v, %v; want false, nil", allowed, err)
	}
	allowed, err = e.Allows("img-src", "", impl.Context{Nonce: "abc123"})
	if err != nil || allowed {
		t.Fatalf("img nonce result = %v, %v; want false, nil", allowed, err)
	}
}

func TestHashAppliesOnlyToScriptAndStyle(t *testing.T) {
	e := evaluator()
	if err := e.Load("default-src 'none'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if err := e.SetHashes("sha256", []string{"abc"}); err != nil {
		t.Fatalf("SetHashes failed: %v", err)
	}
	allowed, err := e.Allows("script-src", "", impl.Context{Hash: "abc", HashKind: "sha256"})
	if err != nil || !allowed {
		t.Fatalf("script hash result = %v, %v; want true, nil", allowed, err)
	}
	allowed, err = e.Allows("style-src", "", impl.Context{Hash: "abc", HashKind: "sha256"})
	if err != nil || !allowed {
		t.Fatalf("style hash result = %v, %v; want true, nil", allowed, err)
	}
	allowed, err = e.Allows("img-src", "", impl.Context{Hash: "abc", HashKind: "sha256"})
	if err != nil || allowed {
		t.Fatalf("img hash result = %v, %v; want false, nil", allowed, err)
	}
	allowed, err = e.Allows("script-src", "", impl.Context{Hash: "abc", HashKind: "sha384"})
	if err != nil || allowed {
		t.Fatalf("wrong hash kind result = %v, %v; want false, nil", allowed, err)
	}
}

func TestNonceAndHashValidation(t *testing.T) {
	e := evaluator()
	if err := e.SetNonce(""); !errors.Is(err, impl.ErrNonceInvalid) {
		t.Fatalf("blank nonce error = %v, want ErrNonceInvalid", err)
	}
	if err := e.SetNonce("bad nonce"); !errors.Is(err, impl.ErrNonceInvalid) {
		t.Fatalf("spaced nonce error = %v, want ErrNonceInvalid", err)
	}
	if err := e.SetHashes("md5", []string{"abc"}); !errors.Is(err, impl.ErrHashInvalid) {
		t.Fatalf("bad hash kind error = %v, want ErrHashInvalid", err)
	}
	if err := e.SetHashes("sha256", nil); !errors.Is(err, impl.ErrHashInvalid) {
		t.Fatalf("empty hash list error = %v, want ErrHashInvalid", err)
	}
}

func TestMergeIntersectsSources(t *testing.T) {
	e := evaluator()
	if err := e.Load("script-src 'self' https://cdn.example.com https://api.example.com"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	others := []impl.Policy{{Name: "baseline", Raw: "script-src 'self' https://cdn.example.com"}}
	if err := e.Merge(others); err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	sources, err := e.Effective("script-src")
	if err != nil {
		t.Fatalf("Effective failed: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("merged sources = %d, want 2", len(sources))
	}
	raws := map[string]bool{}
	for _, source := range sources {
		raws[source.Raw] = true
	}
	if !raws["'self'"] || !raws["https://cdn.example.com"] {
		t.Fatalf("merged sources = %v, want self and cdn", raws)
	}
	if raws["https://api.example.com"] {
		t.Fatal("merge widened the allowed sources")
	}
}

func TestReportOnlyPolicyRecordsViolationWithoutBlocking(t *testing.T) {
	e := evaluator()
	if err := e.Load("img-src 'self'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if err := e.LoadReportOnly("img-src 'none'"); err != nil {
		t.Fatalf("LoadReportOnly failed: %v", err)
	}
	allowed, err := e.Allows("img-src", "https://app.example.com/x.png", impl.Context{})
	if err != nil {
		t.Fatalf("Allows failed: %v", err)
	}
	if !allowed {
		t.Fatal("report-only policy blocked an allowed source")
	}
	verdict, err := e.Violation("img-src", "https://app.example.com/x.png", impl.Context{})
	if err != nil {
		t.Fatalf("Violation failed: %v", err)
	}
	if !verdict.Allowed || !verdict.Violated || !verdict.ReportOnly {
		t.Fatalf("report-only verdict = %+v, want allowed, violated, report-only", verdict)
	}
}

func TestViolationReportsEnforcingDenial(t *testing.T) {
	e := evaluator()
	if err := e.Load("img-src 'self'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	verdict, err := e.Violation("img-src", "https://evil.example.com/x.png", impl.Context{})
	if err != nil {
		t.Fatalf("Violation failed: %v", err)
	}
	if verdict.Allowed || !verdict.Violated || verdict.ReportOnly {
		t.Fatalf("enforcing verdict = %+v, want blocked, violated, enforcing", verdict)
	}
}

func TestSnapshotRestoreKeepsPolicyAndNonce(t *testing.T) {
	e := evaluator()
	if err := e.Load("default-src 'self'"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if err := e.SetNonce("abc123"); err != nil {
		t.Fatalf("SetNonce failed: %v", err)
	}
	if err := e.SetHashes("sha256", []string{"abc"}); err != nil {
		t.Fatalf("SetHashes failed: %v", err)
	}
	data, err := e.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	restored := evaluator()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	allowed, err := restored.Allows("img-src", "https://app.example.com/x.png", impl.Context{})
	if err != nil || !allowed {
		t.Fatalf("restored policy result = %v, %v; want true, nil", allowed, err)
	}
	allowed, err = restored.Allows("script-src", "", impl.Context{Nonce: "abc123"})
	if err != nil || !allowed {
		t.Fatalf("restored nonce result = %v, %v; want true, nil", allowed, err)
	}
	allowed, err = restored.Allows("script-src", "", impl.Context{Hash: "abc", HashKind: "sha256"})
	if err != nil || !allowed {
		t.Fatalf("restored hash result = %v, %v; want true, nil", allowed, err)
	}
}
