package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln2-03"
)

func cryptoConfig() impl.AuditConfig {
	return impl.AuditConfig{
		MaxSitesPerRound:   64,
		MaxFindingsPerFile: 32,
		MaxSitesPerKey:     16,
	}
}

func gcmSite(file string, line int, tagBits int) impl.CallSite {
	return impl.CallSite{
		File:    file,
		Line:    line,
		Mode:    "AES-GCM",
		IV:      "9f2c7a1b4d6e8f03",
		Nonce:   "nonce-" + file,
		KeyID:   "key-1",
		TagBits: tagBits,
	}
}

func TestSetThresholdRejectsUnknownKind(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if err := auditor.SetThreshold("bogus_kind", 10); !errors.Is(err, impl.ErrUnknownKind) {
		t.Fatalf("unknown kind error = %v, want ErrUnknownKind", err)
	}
}

func TestSetThresholdRejectsNegativeValue(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if err := auditor.SetThreshold(impl.KindShortTag, -1); !errors.Is(err, impl.ErrNegativeThreshold) {
		t.Fatalf("negative threshold error = %v, want ErrNegativeThreshold", err)
	}
}

func TestThresholdDefaults(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if got := auditor.Threshold(impl.KindShortTag); got != 96 {
		t.Fatalf("tag threshold = %d, want 96", got)
	}
	if got := auditor.Threshold(impl.KindWeakSalt); got != 16 {
		t.Fatalf("salt threshold = %d, want 16", got)
	}
	if got := auditor.Threshold(impl.KindLowIterations); got != 100000 {
		t.Fatalf("iteration threshold = %d, want 100000", got)
	}
}

func TestScanSiteDetectsECB(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	site := gcmSite("cipher.go", 12, 128)
	site.Mode = "AES-ECB"
	findings := auditor.ScanSite(site)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Kind != impl.KindECB || findings[0].Severity != impl.SeverityCritical {
		t.Fatalf("finding = %+v, want ecb_mode at critical", findings[0])
	}
}

func TestScanSiteDetectsShortTag(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	findings := auditor.ScanSite(gcmSite("cipher.go", 18, 64))
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Kind != impl.KindShortTag || findings[0].Severity != impl.SeverityHigh {
		t.Fatalf("finding = %+v, want short_tag at high", findings[0])
	}
}

func TestScanSiteDetectsStaticIV(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	site := gcmSite("cipher.go", 24, 128)
	site.Mode = "AES-CBC"
	site.IV = "0000000000000000"
	findings := auditor.ScanSite(site)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Kind != impl.KindStaticIV {
		t.Fatalf("finding kind = %q, want %q", findings[0].Kind, impl.KindStaticIV)
	}
}

func TestScanSiteDetectsWeakSalt(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	site := gcmSite("kdf.go", 30, 128)
	site.Mode = "PBKDF2"
	site.SaltBytes = 4
	site.Iterations = 200000
	findings := auditor.ScanSite(site)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Kind != impl.KindWeakSalt || findings[0].Severity != impl.SeverityMedium {
		t.Fatalf("finding = %+v, want weak_salt at medium", findings[0])
	}
}

func TestScanSiteDetectsLowIterations(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	site := gcmSite("kdf.go", 36, 128)
	site.Mode = "PBKDF2"
	site.SaltBytes = 32
	site.Iterations = 1000
	findings := auditor.ScanSite(site)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Kind != impl.KindLowIterations {
		t.Fatalf("finding kind = %q, want %q", findings[0].Kind, impl.KindLowIterations)
	}
}

func TestScanSiteSkipsCleanSite(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if findings := auditor.ScanSite(gcmSite("clean.go", 8, 128)); len(findings) != 0 {
		t.Fatalf("clean site findings = %d, want 0", len(findings))
	}
	ecb := gcmSite("clean.go", 9, 128)
	ecb.Mode = "AES-ECB"
	if findings := auditor.ScanSite(ecb); len(findings) != 1 {
		t.Fatalf("ecb site findings = %d, want 1", len(findings))
	}
}

func TestLinkKeyRejectsBlankKeyID(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if err := auditor.LinkKey("   ", nil); !errors.Is(err, impl.ErrBlankKeyID) {
		t.Fatalf("blank key id error = %v, want ErrBlankKeyID", err)
	}
}

func TestLinkKeyDetectsReuseUnderSameKey(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	first := gcmSite("a.go", 10, 128)
	first.Nonce = "abcd"
	first.KeyID = "key-shared"
	second := gcmSite("b.go", 20, 128)
	second.Nonce = "abcd"
	second.KeyID = "key-shared"
	if err := auditor.LinkKey("key-shared", []impl.CallSite{first, second}); err != nil {
		t.Fatalf("LinkKey failed: %v", err)
	}
	report := auditor.Report("key-shared")
	if report.Findings != 1 {
		t.Fatalf("reuse findings = %d, want 1", report.Findings)
	}
	if report.BySeverity[impl.SeverityCritical] != 1 {
		t.Fatalf("critical count = %d, want 1", report.BySeverity[impl.SeverityCritical])
	}
}

func TestDedupeMergesSameKindAndFile(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	merged := auditor.Dedupe([]impl.Finding{
		{Kind: impl.KindShortTag, File: "cipher.go", Line: 20, Evidence: []string{"tag_bits=64"}},
		{Kind: impl.KindShortTag, File: "cipher.go", Line: 10, Evidence: []string{"tag_bits=80"}},
	})
	if len(merged) != 1 {
		t.Fatalf("merged findings = %d, want 1", len(merged))
	}
	if merged[0].Line != 10 {
		t.Fatalf("merged line = %d, want 10", merged[0].Line)
	}
	if len(merged[0].Evidence) != 2 {
		t.Fatalf("evidence = %v, want 2 entries", merged[0].Evidence)
	}
}

func TestCoverageCountsScannedSites(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	auditor.ScanSite(gcmSite("one.go", 5, 128))
	auditor.ScanSite(gcmSite("two.go", 7, 128))
	if got := auditor.Coverage().Scanned; got != 2 {
		t.Fatalf("coverage scanned = %d, want 2", got)
	}
}

func TestReportCountsSeverity(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	ecb := gcmSite("report.go", 11, 128)
	ecb.Mode = "AES-ECB"
	auditor.ScanSite(ecb)
	auditor.ScanSite(gcmSite("report.go", 12, 64))
	report := auditor.Report("report.go")
	if report.Findings != 2 {
		t.Fatalf("report findings = %d, want 2", report.Findings)
	}
	if report.BySeverity[impl.SeverityCritical] != 1 || report.BySeverity[impl.SeverityHigh] != 1 {
		t.Fatalf("severity counts = %v, want one critical and one high", report.BySeverity)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	auditor := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if err := auditor.SetThreshold(impl.KindShortTag, 128); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCryptoMisuseAuditor(cryptoConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Threshold(impl.KindShortTag); got != 128 {
		t.Fatalf("restored threshold = %d, want 128", got)
	}
	if err := restored.Restore([]byte("corrupt")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
