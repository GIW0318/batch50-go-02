package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch50-go-safety-vuln-02"
)

const (
	criticalVector = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"
	lowVector      = "CVSS:3.1/AV:L/AC:H/PR:H/UI:R/S:U/C:L/I:N/A:N"
	tieVectorA     = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:N/A:N"
	tieVectorB     = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:H/A:N"
)

func calculator() *impl.CvssVectorCalculator {
	return impl.NewCvssVectorCalculator(impl.Config{MaxProfiles: 4, MaxCachedVectors: 8})
}

func fullEnv() impl.Env {
	return impl.Env{
		MAV: "N", MAC: "L", MPR: "N", MUI: "N", MS: "U",
		MC: "H", MI: "H", MA: "H",
		CR: "L", IR: "M", AR: "M",
	}
}

func mustParse(t *testing.T, c *impl.CvssVectorCalculator, vector string) impl.Metrics {
	t.Helper()
	metrics, err := c.Parse(vector)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", vector, err)
	}
	return metrics
}

func TestParseRejectsEmptyVector(t *testing.T) {
	c := calculator()
	for _, input := range []string{"", "   "} {
		if _, err := c.Parse(input); !errors.Is(err, impl.ErrEmptyVector) {
			t.Fatalf("Parse(%q) error = %v, want ErrEmptyVector", input, err)
		}
	}
}

func TestParseRejectsBadPrefix(t *testing.T) {
	c := calculator()
	_, err := c.Parse("CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H")
	if !errors.Is(err, impl.ErrBadPrefix) {
		t.Fatalf("wrong prefix error = %v, want ErrBadPrefix", err)
	}
}

func TestParseRejectsUnknownAndDuplicateMetric(t *testing.T) {
	c := calculator()
	if _, err := c.Parse(criticalVector + "/ZZ:X"); !errors.Is(err, impl.ErrUnknownMetric) {
		t.Fatalf("unknown metric error = %v, want ErrUnknownMetric", err)
	}
	duplicate := "CVSS:3.1/AV:N/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"
	if _, err := c.Parse(duplicate); !errors.Is(err, impl.ErrDuplicateMetric) {
		t.Fatalf("duplicate metric error = %v, want ErrDuplicateMetric", err)
	}
}

func TestParseRejectsMissingBaseMetric(t *testing.T) {
	c := calculator()
	_, err := c.Parse("CVSS:3.1/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H")
	if !errors.Is(err, impl.ErrMissingMetric) {
		t.Fatalf("missing base metric error = %v, want ErrMissingMetric", err)
	}
}

func TestParseRejectsBadMetricValue(t *testing.T) {
	c := calculator()
	if _, err := c.Parse("CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"); !errors.Is(err, impl.ErrBadMetricValue) {
		t.Fatalf("invalid AV error = %v, want ErrBadMetricValue", err)
	}
	if _, err := c.Parse("CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:Z/C:H/I:H/A:H"); !errors.Is(err, impl.ErrBadMetricValue) {
		t.Fatalf("invalid S error = %v, want ErrBadMetricValue", err)
	}
}

func TestBaseScoreMatchesReferenceVectors(t *testing.T) {
	c := calculator()
	cases := []struct {
		vector string
		want   float64
	}{
		{criticalVector, 9.8},
		{lowVector, 1.8},
		{"CVSS:3.1/AV:A/AC:L/PR:L/UI:R/S:U/C:H/I:L/A:N", 5.8},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N", 0.0},
	}
	for _, tc := range cases {
		metrics := mustParse(t, c, tc.vector)
		score, err := c.BaseScore(metrics)
		if err != nil {
			t.Fatalf("BaseScore(%q) failed: %v", tc.vector, err)
		}
		if math.Abs(score-tc.want) > 1e-9 {
			t.Fatalf("BaseScore(%q) = %v, want %v", tc.vector, score, tc.want)
		}
	}
}

func TestBaseScoreRejectsIncompleteMetrics(t *testing.T) {
	c := calculator()
	if _, err := c.BaseScore(impl.Metrics{}); !errors.Is(err, impl.ErrMissingMetric) {
		t.Fatalf("empty metrics error = %v, want ErrMissingMetric", err)
	}
	bad := impl.Metrics{AV: "Q", AC: "L", PR: "N", UI: "N", S: "U", C: "H", I: "H", A: "H"}
	if _, err := c.BaseScore(bad); !errors.Is(err, impl.ErrBadMetricValue) {
		t.Fatalf("bad metrics error = %v, want ErrBadMetricValue", err)
	}
}

func TestTemporalScoreAppliesAllFactors(t *testing.T) {
	c := calculator()
	metrics := mustParse(t, c, criticalVector+"/E:U/RL:O/RC:C")
	if metrics.E != "U" || metrics.RL != "O" || metrics.RC != "C" {
		t.Fatalf("temporal metrics not retained: %+v", metrics)
	}
	score, err := c.TemporalScore(metrics)
	if err != nil {
		t.Fatalf("TemporalScore failed: %v", err)
	}
	if math.Abs(score-8.5) > 1e-9 {
		t.Fatalf("TemporalScore = %v, want 8.5", score)
	}
}

func TestEnvironmentalScoreWithFullOverrides(t *testing.T) {
	c := calculator()
	metrics := mustParse(t, c, criticalVector)

	score, err := c.EnvironmentalScore(metrics, fullEnv())
	if err != nil {
		t.Fatalf("EnvironmentalScore failed: %v", err)
	}
	if math.Abs(score-9.5) > 1e-9 {
		t.Fatalf("EnvironmentalScore = %v, want 9.5", score)
	}

	stricter := impl.Env{
		MAV: "N", MAC: "H", MPR: "N", MUI: "R", MS: "U",
		MC: "L", MI: "L", MA: "L",
		CR: "M", IR: "M", AR: "M",
	}
	score, err = c.EnvironmentalScore(metrics, stricter)
	if err != nil {
		t.Fatalf("second EnvironmentalScore failed: %v", err)
	}
	if math.Abs(score-5.0) > 1e-9 {
		t.Fatalf("strict EnvironmentalScore = %v, want 5.0", score)
	}
}

func TestSeverityBands(t *testing.T) {
	c := calculator()
	cases := []struct {
		score float64
		want  string
	}{
		{0.0, "none"},
		{3.9, "low"},
		{4.0, "medium"},
		{6.9, "medium"},
		{7.0, "high"},
		{8.9, "high"},
		{9.0, "critical"},
		{10.0, "critical"},
		{10.1, "unknown"},
		{-0.1, "unknown"},
	}
	for _, tc := range cases {
		if got := c.Severity(tc.score); got != tc.want {
			t.Fatalf("Severity(%v) = %q, want %q", tc.score, got, tc.want)
		}
	}
}

func TestNormalizeCanonicalOrder(t *testing.T) {
	c := calculator()
	input := "CVSS:3.1/C:H/AV:N/E:U/AC:L/RC:C/PR:N/UI:N/S:U/I:H/A:H/RL:O"
	want := "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H/E:U/RL:O/RC:C"
	got, err := c.Normalize(input)
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if got != want {
		t.Fatalf("Normalize = %q, want %q", got, want)
	}
}

func TestExplainListsBaseFactors(t *testing.T) {
	c := calculator()
	metrics := mustParse(t, c, criticalVector)
	factors, err := c.Explain(metrics)
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if len(factors) != 8 {
		t.Fatalf("factors = %d, want 8", len(factors))
	}
	if factors[0].Metric != "AV" || factors[0].Value != "N" || math.Abs(factors[0].Weight-0.85) > 1e-9 {
		t.Fatalf("first factor = %+v, want AV:N weight 0.85", factors[0])
	}
	if factors[7].Metric != "A" || math.Abs(factors[7].Weight-0.56) > 1e-9 {
		t.Fatalf("last factor = %+v, want A weight 0.56", factors[7])
	}
}

func TestCompareTieBreakByNormalizedVector(t *testing.T) {
	c := calculator()
	if got, err := c.Compare(tieVectorA, tieVectorB); err != nil || got != -1 {
		t.Fatalf("Compare(A,B) = %d, %v; want -1, nil", got, err)
	}
	if got, err := c.Compare(tieVectorB, tieVectorA); err != nil || got != 1 {
		t.Fatalf("Compare(B,A) = %d, %v; want 1, nil", got, err)
	}
	if got, err := c.Compare(tieVectorA, tieVectorA); err != nil || got != 0 {
		t.Fatalf("Compare(A,A) = %d, %v; want 0, nil", got, err)
	}
}

func TestRegisterProfileLimits(t *testing.T) {
	c := impl.NewCvssVectorCalculator(impl.Config{MaxProfiles: 1, MaxCachedVectors: 8})
	env := fullEnv()
	if err := c.RegisterProfile("prod", env); err != nil {
		t.Fatalf("RegisterProfile failed: %v", err)
	}
	if err := c.RegisterProfile("prod", env); !errors.Is(err, impl.ErrProfileExists) {
		t.Fatalf("duplicate profile error = %v, want ErrProfileExists", err)
	}
	if err := c.RegisterProfile("staging", env); !errors.Is(err, impl.ErrProfileLimit) {
		t.Fatalf("profile limit error = %v, want ErrProfileLimit", err)
	}
	if err := c.RegisterProfile("  ", env); !errors.Is(err, impl.ErrBlankProfile) {
		t.Fatalf("blank profile error = %v, want ErrBlankProfile", err)
	}
}

func TestSnapshotRestoreKeepsProfilesAndCache(t *testing.T) {
	c := calculator()
	if err := c.RegisterProfile("prod", fullEnv()); err != nil {
		t.Fatalf("RegisterProfile failed: %v", err)
	}
	mustParse(t, c, criticalVector)
	mustParse(t, c, lowVector)
	if got := c.Cached(); got != 2 {
		t.Fatalf("Cached = %d, want 2", got)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	restored := calculator()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Cached(); got != 2 {
		t.Fatalf("restored Cached = %d, want 2", got)
	}
	metrics := mustParse(t, restored, criticalVector)
	env := fullEnv()
	env.Profile = "prod"
	score, err := restored.EnvironmentalScore(metrics, env)
	if err != nil {
		t.Fatalf("EnvironmentalScore after restore failed: %v", err)
	}
	if math.Abs(score-9.5) > 1e-9 {
		t.Fatalf("restored EnvironmentalScore = %v, want 9.5", score)
	}
}
