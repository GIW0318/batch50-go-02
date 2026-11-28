package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln2-01"
)

func auditorConfig() impl.AuditConfig {
	return impl.AuditConfig{
		MaxProtectedPerEcosystem:  8,
		MaxCandidatesPerEcosystem: 8,
		SimilarityThreshold:       0.8,
	}
}

func TestAddProtectedRejectsBlankEcosystem(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("   ", "requests"); !errors.Is(err, impl.ErrBlankEcosystem) {
		t.Fatalf("blank ecosystem error = %v, want ErrBlankEcosystem", err)
	}
}

func TestAddProtectedRejectsDuplicate(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("first AddProtected failed: %v", err)
	}
	if err := auditor.AddProtected("npm", "requests"); !errors.Is(err, impl.ErrDuplicateProtected) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateProtected", err)
	}
}

func TestProtectedCountTracksRegistrations(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("register requests: %v", err)
	}
	if err := auditor.AddProtected("npm", "left-pad"); err != nil {
		t.Fatalf("register left-pad: %v", err)
	}
	if got := auditor.ProtectedCount("npm"); got != 2 {
		t.Fatalf("protected count = %d, want 2", got)
	}
}

func TestNormalizeFoldsSeparatorsAndCase(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if got := auditor.Normalize("Re_Quests"); got != "re-quests" {
		t.Fatalf("Normalize(Re_Quests) = %q, want %q", got, "re-quests")
	}
	if got := auditor.Normalize(" Install.Requests "); got != "install-requests" {
		t.Fatalf("Normalize(Install.Requests) = %q, want %q", got, "install-requests")
	}
}

func TestDistanceCountsSubstitutionAndTransposition(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if got := auditor.Distance("kitten", "sitting"); got != 3 {
		t.Fatalf("Distance(kitten, sitting) = %d, want 3", got)
	}
	if got := auditor.Distance("ab", "ba"); got != 1 {
		t.Fatalf("Distance(ab, ba) = %d, want 1 for adjacent transposition", got)
	}
}

func TestScoreExactMatchIsCriticalTier(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	score, err := auditor.Score("requests", "requests")
	if err != nil {
		t.Fatalf("Score exact match failed: %v", err)
	}
	if score.Distance != 0 {
		t.Fatalf("distance = %d, want 0", score.Distance)
	}
	if score.Similarity != 1 {
		t.Fatalf("similarity = %v, want 1", score.Similarity)
	}
	if score.Tier != impl.TierCritical {
		t.Fatalf("tier = %q, want %q", score.Tier, impl.TierCritical)
	}
}

func TestScoreSingleEditIsHighTier(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	score, err := auditor.Score("requesst", "requests")
	if err != nil {
		t.Fatalf("Score single edit failed: %v", err)
	}
	if score.Distance != 1 {
		t.Fatalf("distance = %d, want 1", score.Distance)
	}
	if score.Tier != impl.TierHigh {
		t.Fatalf("tier = %q, want %q", score.Tier, impl.TierHigh)
	}
}

func TestScoreRejectsBlankCandidate(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if _, err := auditor.Score("  ", "requests"); !errors.Is(err, impl.ErrBlankName) {
		t.Fatalf("blank candidate error = %v, want ErrBlankName", err)
	}
}

func TestAuditReportsCandidateForThresholdMet(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("register protected package: %v", err)
	}
	findings := auditor.Audit([]impl.Dependency{
		{Ecosystem: "npm", Name: "reqeusts", Manifest: "package-lock.json"},
	})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Candidate != "reqeusts" || findings[0].Protected != "requests" {
		t.Fatalf("finding = %+v, want candidate reqeusts against requests", findings[0])
	}
	if findings[0].Tier != impl.TierHigh {
		t.Fatalf("tier = %q, want %q", findings[0].Tier, impl.TierHigh)
	}
}

func TestAuditMergesManifestsForSameDependency(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("register protected package: %v", err)
	}
	findings := auditor.Audit([]impl.Dependency{
		{Ecosystem: "npm", Name: "reqeusts", Manifest: "zeta.json"},
		{Ecosystem: "npm", Name: "reqeusts", Manifest: "alpha.json"},
	})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1 merged entry", len(findings))
	}
	manifests := findings[0].Manifests
	if len(manifests) != 2 || manifests[0] != "alpha.json" || manifests[1] != "zeta.json" {
		t.Fatalf("manifests = %v, want sorted [alpha.json zeta.json]", manifests)
	}
}

func TestAuditStopsAtCandidateCap(t *testing.T) {
	cfg := auditorConfig()
	cfg.MaxCandidatesPerEcosystem = 1
	auditor := impl.NewPackageTyposquatAuditor(cfg)
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("register protected package: %v", err)
	}
	findings := auditor.Audit([]impl.Dependency{
		{Ecosystem: "npm", Name: "reqeusts", Manifest: "a.json"},
		{Ecosystem: "npm", Name: "requessts", Manifest: "b.json"},
	})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1 after candidate cap", len(findings))
	}
	if !auditor.Truncated("npm") {
		t.Fatal("Truncated(npm) = false, want true")
	}
}

func TestSortFindingsOrdersByDistance(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	sorted := auditor.SortFindings([]impl.Finding{
		{Candidate: "zzz", Protected: "requests", Distance: 3},
		{Candidate: "aaa", Protected: "requests", Distance: 1},
	})
	if len(sorted) != 2 {
		t.Fatalf("sorted findings = %d, want 2", len(sorted))
	}
	if sorted[0].Candidate != "aaa" || sorted[1].Candidate != "zzz" {
		t.Fatalf("order = [%s %s], want [aaa zzz]", sorted[0].Candidate, sorted[1].Candidate)
	}
}

func TestAllowlistRejectsUnknownEcosystem(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.Allowlist("maven", "guava"); !errors.Is(err, impl.ErrUnknownEcosystem) {
		t.Fatalf("allowlist error = %v, want ErrUnknownEcosystem", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.AddProtected("npm", "requests"); err != nil {
		t.Fatalf("register protected package: %v", err)
	}
	if err := auditor.Allowlist("npm", "left-pad"); err != nil {
		t.Fatalf("allowlist left-pad: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.ProtectedCount("npm"); got != 1 {
		t.Fatalf("restored protected count = %d, want 1", got)
	}
	if !restored.IsAllowlisted("npm", "left-pad") {
		t.Fatal("restored allowlist lost left-pad")
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	auditor := impl.NewPackageTyposquatAuditor(auditorConfig())
	if err := auditor.Restore([]byte("not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
