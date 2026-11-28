package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln2-05"
)

func csrfConfig() impl.AuditConfig {
	return impl.AuditConfig{
		MaxSamples:     4,
		MinTokenLength: 16,
		MinEntropyBits: 64,
	}
}

func addSample(t *testing.T, auditor *impl.CsrfTokenAuditor, sess impl.SessionID, token string) {
	t.Helper()
	if err := auditor.AddSample(impl.Sample{Session: sess, Token: token}); err != nil {
		t.Fatalf("AddSample(%s) failed: %v", sess, err)
	}
}

func TestAddSampleRejectsBlankSession(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	if err := auditor.AddSample(impl.Sample{Session: "   ", Token: "tok-abc"}); !errors.Is(err, impl.ErrBlankSession) {
		t.Fatalf("blank session error = %v, want ErrBlankSession", err)
	}
}

func TestAddSampleRejectsBlankToken(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	if err := auditor.AddSample(impl.Sample{Session: "s1", Token: "   "}); !errors.Is(err, impl.ErrBlankToken) {
		t.Fatalf("blank token error = %v, want ErrBlankToken", err)
	}
}

func TestAddSampleEnforcesSampleLimit(t *testing.T) {
	cfg := csrfConfig()
	cfg.MaxSamples = 1
	auditor := impl.NewCsrfTokenAuditor(cfg)
	addSample(t, auditor, "s1", "tok-abc")
	err := auditor.AddSample(impl.Sample{Session: "s2", Token: "tok-def"})
	if !errors.Is(err, impl.ErrSampleLimit) {
		t.Fatalf("sample limit error = %v, want ErrSampleLimit", err)
	}
	if got := auditor.SampleCount(); got != 1 {
		t.Fatalf("sample count = %d, want 1", got)
	}
}

func TestAddSampleDeduplicatesSession(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s1", "tok-first")
	if err := auditor.AddSample(impl.Sample{Session: "s1", Token: "tok-second"}); err != nil {
		t.Fatalf("duplicate session should be idempotent, got %v", err)
	}
	if got := auditor.SampleCount(); got != 1 {
		t.Fatalf("sample count = %d, want 1 after duplicate session", got)
	}
}

func TestEntropyCountsLengthAndClasses(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s-mid", "0123456789abcdef")
	if got := auditor.Entropy("s-mid"); got != 80 {
		t.Fatalf("entropy = %d bits, want 80", got)
	}
}

func TestEntropyTierBuckets(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s-weak", "aaaaaaaa")
	addSample(t, auditor, "s-mid", "0123456789abcdef")
	addSample(t, auditor, "s-strong", "Abcdef0123456789Abcdef0123456789")
	if got := auditor.EntropyTier("s-weak"); got != "weak" {
		t.Fatalf("weak tier = %q, want weak", got)
	}
	if got := auditor.EntropyTier("s-mid"); got != "medium" {
		t.Fatalf("mid tier = %q, want medium", got)
	}
	if got := auditor.EntropyTier("s-strong"); got != "strong" {
		t.Fatalf("strong tier = %q, want strong", got)
	}
}

func TestCheckBindingRejectsUnknownSession(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	if err := auditor.CheckBinding("tok-abc", "missing"); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("unknown session error = %v, want ErrUnknownSession", err)
	}
}

func TestCheckBindingRejectsMismatch(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s1", "tok-abc")
	if err := auditor.CheckBinding("tok-other", "s1"); !errors.Is(err, impl.ErrBindingMismatch) {
		t.Fatalf("mismatch error = %v, want ErrBindingMismatch", err)
	}
}

func TestCheckBindingAcceptsSampledToken(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s1", "tok-abc")
	if err := auditor.CheckBinding("tok-abc", "s1"); err != nil {
		t.Fatalf("bound token rejected: %v", err)
	}
}

func TestCheckReuseDedupesSameSessionReplay(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	findings := auditor.CheckReuse([]impl.TokenUse{
		{Token: "tok-abc", Session: "s1"},
		{Token: "tok-abc", Session: "s1"},
	})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1 replay entry", len(findings))
	}
	if findings[0].Code != impl.CodeTokenReplay || findings[0].Session != "s1" {
		t.Fatalf("finding = %+v, want token_replay on s1", findings[0])
	}
}

func TestCheckReuseKeepsDistinctTokensSeparate(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	findings := auditor.CheckReuse([]impl.TokenUse{
		{Token: "tok-abc", Session: "s1"},
		{Token: "tok-abc", Session: "s1"},
		{Token: "tok-xyz", Session: "s2"},
	})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want only one replay entry", len(findings))
	}
	if findings[0].Code != impl.CodeTokenReplay {
		t.Fatalf("finding code = %q, want %q", findings[0].Code, impl.CodeTokenReplay)
	}
}

func TestCheckCookieFlagsSameSiteNoneWithoutSecure(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	sample := impl.Sample{
		Session: "s1",
		Token:   "tok-abc",
		Cookie: impl.Cookie{
			Name:     "csrf",
			Domain:   "app.example",
			SameSite: "None",
			Secure:   false,
			HTTPOnly: true,
		},
	}
	findings := auditor.CheckCookie(sample)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Code != impl.CodeCookieSameSite {
		t.Fatalf("finding code = %q, want %q", findings[0].Code, impl.CodeCookieSameSite)
	}
}

func TestCheckCookieFlagsMissingHTTPOnly(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	sample := impl.Sample{
		Session: "s1",
		Token:   "tok-abc",
		Cookie: impl.Cookie{
			Name:     "csrf",
			Domain:   "app.example",
			SameSite: "Strict",
			Secure:   true,
			HTTPOnly: false,
		},
	}
	findings := auditor.CheckCookie(sample)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Code != impl.CodeCookieHTTPOnly {
		t.Fatalf("finding code = %q, want %q", findings[0].Code, impl.CodeCookieHTTPOnly)
	}
}

func TestPlanSessionsSplitsAtBudget(t *testing.T) {
	cfg := csrfConfig()
	cfg.MaxSamples = 2
	auditor := impl.NewCsrfTokenAuditor(cfg)
	covered, uncovered := auditor.PlanSessions([]impl.SessionID{"s1", "s2", "s3", "s4"})
	if len(covered) != 2 || covered[0] != "s1" || covered[1] != "s2" {
		t.Fatalf("covered = %v, want [s1 s2]", covered)
	}
	if len(uncovered) != 2 || uncovered[0] != "s3" || uncovered[1] != "s4" {
		t.Fatalf("uncovered = %v, want [s3 s4]", uncovered)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	auditor := impl.NewCsrfTokenAuditor(csrfConfig())
	addSample(t, auditor, "s1", "tok-abc")
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCsrfTokenAuditor(csrfConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.SampleCount(); got != 1 {
		t.Fatalf("restored sample count = %d, want 1", got)
	}
	if got := restored.Report().Samples; got != 1 {
		t.Fatalf("restored report samples = %d, want 1", got)
	}
	if err := restored.Restore([]byte("torn record")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
