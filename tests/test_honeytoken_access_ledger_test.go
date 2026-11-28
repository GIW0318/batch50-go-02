package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-vuln2-04"
)

var ledgerBase = time.Date(2026, 11, 20, 1, 0, 0, 0, time.UTC)

func ledgerConfig() impl.LedgerConfig {
	return impl.LedgerConfig{
		MaxTokens:         8,
		MaxTokensPerScope: 4,
		EventBuffer:       16,
	}
}

func plantToken(t *testing.T, ledger *impl.HoneytokenAccessLedger) impl.Token {
	t.Helper()
	token, err := ledger.Plant("cookie", "prod-web")
	if err != nil {
		t.Fatalf("Plant failed: %v", err)
	}
	return token
}

func TestPlantRejectsBlankKind(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	if _, err := ledger.Plant("  ", "prod-web"); !errors.Is(err, impl.ErrBlankKind) {
		t.Fatalf("blank kind error = %v, want ErrBlankKind", err)
	}
}

func TestPlantRejectsBlankScope(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	if _, err := ledger.Plant("cookie", "   "); !errors.Is(err, impl.ErrBlankScope) {
		t.Fatalf("blank scope error = %v, want ErrBlankScope", err)
	}
}

func TestPlantAssignsUniqueFingerprint(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	first := plantToken(t, ledger)
	second, err := ledger.Plant("api_key", "prod-web")
	if err != nil {
		t.Fatalf("second Plant failed: %v", err)
	}
	if first.Fingerprint == "" || second.Fingerprint == "" {
		t.Fatalf("fingerprints = %q and %q, want both non-empty", first.Fingerprint, second.Fingerprint)
	}
	if first.Fingerprint == second.Fingerprint {
		t.Fatalf("fingerprints collide at %q", first.Fingerprint)
	}
}

func TestPlantEnforcesTotalLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxTokens = 1
	ledger := impl.NewHoneytokenAccessLedger(cfg)
	plantToken(t, ledger)
	if _, err := ledger.Plant("cookie", "prod-web"); !errors.Is(err, impl.ErrTokenLimit) {
		t.Fatalf("total limit error = %v, want ErrTokenLimit", err)
	}
}

func TestPlantEnforcesScopeLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxTokensPerScope = 1
	ledger := impl.NewHoneytokenAccessLedger(cfg)
	plantToken(t, ledger)
	if _, err := ledger.Plant("api_key", "prod-web"); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("scope limit error = %v, want ErrScopeLimit", err)
	}
}

func TestRetireUnknownToken(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	if err := ledger.Retire("missing-token"); !errors.Is(err, impl.ErrUnknownToken) {
		t.Fatalf("unknown token error = %v, want ErrUnknownToken", err)
	}
}

func TestRetireIsIdempotent(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	if err := ledger.Retire(token.ID); err != nil {
		t.Fatalf("first Retire failed: %v", err)
	}
	if ledger.Active(token.ID) {
		t.Fatalf("token %q still active after Retire", token.ID)
	}
	if err := ledger.Retire(token.ID); err != nil {
		t.Fatalf("second Retire should be idempotent, got %v", err)
	}
}

func TestObserveUnknownFingerprintIsNotHit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.EventBuffer = 1
	ledger := impl.NewHoneytokenAccessLedger(cfg)
	if hit, ok := ledger.Observe(impl.Access{Source: "10.0.0.9", Fingerprint: "never-planted", At: ledgerBase}); ok {
		t.Fatalf("unknown fingerprint produced hit %+v", hit)
	}
	token := plantToken(t, ledger)
	if _, ok := ledger.Observe(impl.Access{Source: "10.0.0.10", Fingerprint: token.Fingerprint, At: ledgerBase}); !ok {
		t.Fatal("planted fingerprint did not produce a hit after an unknown access")
	}
	if got := ledger.Stats().Hits; got != 1 {
		t.Fatalf("recorded hits = %d, want 1", got)
	}
}

func TestObservePlantedTokenReportsHighSeverity(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	hit, ok := ledger.Observe(impl.Access{Source: "10.0.0.9", Fingerprint: token.Fingerprint, At: ledgerBase})
	if !ok {
		t.Fatal("planted fingerprint did not produce a hit")
	}
	if hit.TokenID != token.ID {
		t.Fatalf("hit token = %q, want %q", hit.TokenID, token.ID)
	}
	if hit.Severity != impl.SeverityHigh {
		t.Fatalf("severity = %q, want %q", hit.Severity, impl.SeverityHigh)
	}
	if hit.Count != 1 {
		t.Fatalf("count = %d, want 1", hit.Count)
	}
}

func TestObserveDistinctSourcesProduceSeparateHits(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	if _, ok := ledger.Observe(impl.Access{Source: "10.0.0.9", Fingerprint: token.Fingerprint, At: ledgerBase}); !ok {
		t.Fatal("first source did not produce a hit")
	}
	if _, ok := ledger.Observe(impl.Access{Source: "10.0.0.10", Fingerprint: token.Fingerprint, At: ledgerBase}); !ok {
		t.Fatal("second source did not produce a hit")
	}
	if got := ledger.Alerts(); got != 2 {
		t.Fatalf("alerts = %d, want 2 for two distinct sources", got)
	}
}

func TestSuppressedSourceIsRecordedButNotAlerted(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	if err := ledger.Suppress("scanner-1"); err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	hit, ok := ledger.Observe(impl.Access{Source: "scanner-1", Fingerprint: token.Fingerprint, At: ledgerBase})
	if !ok {
		t.Fatal("suppressed source did not produce a recorded hit")
	}
	if !hit.Suppressed {
		t.Fatalf("hit = %+v, want Suppressed true", hit)
	}
	if got := ledger.Alerts(); got != 0 {
		t.Fatalf("alerts = %d, want 0 for suppressed source", got)
	}
	if got := ledger.Stats().Suppressed; got != 1 {
		t.Fatalf("suppressed stats = %d, want 1", got)
	}
}

func TestSuppressRejectsBlankSource(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	if err := ledger.Suppress("   "); !errors.Is(err, impl.ErrBlankSource) {
		t.Fatalf("blank source error = %v, want ErrBlankSource", err)
	}
}

func TestCorrelateFiltersByWindow(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	ledger.Observe(impl.Access{Source: "src-a", Fingerprint: token.Fingerprint, At: ledgerBase})
	ledger.Observe(impl.Access{Source: "src-b", Fingerprint: token.Fingerprint, At: ledgerBase.Add(time.Minute)})
	ledger.Observe(impl.Access{Source: "src-c", Fingerprint: token.Fingerprint, At: ledgerBase.Add(30 * time.Minute)})
	narrow := ledger.Correlate(token.ID, 5*time.Minute)
	if len(narrow) != 1 || narrow[0].Source != "src-c" {
		t.Fatalf("narrow correlate = %+v, want only src-c", narrow)
	}
	if wide := ledger.Correlate(token.ID, time.Hour); len(wide) != 3 {
		t.Fatalf("wide correlate = %d hits, want 3", len(wide))
	}
}

func TestEventBufferDropsBeyondLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.EventBuffer = 2
	ledger := impl.NewHoneytokenAccessLedger(cfg)
	first := plantToken(t, ledger)
	second, err := ledger.Plant("api_key", "prod-web")
	if err != nil {
		t.Fatalf("second Plant failed: %v", err)
	}
	third, err := ledger.Plant("file", "prod-web")
	if err != nil {
		t.Fatalf("third Plant failed: %v", err)
	}
	ledger.Observe(impl.Access{Source: "src-a", Fingerprint: first.Fingerprint, At: ledgerBase})
	ledger.Observe(impl.Access{Source: "src-b", Fingerprint: second.Fingerprint, At: ledgerBase})
	ledger.Observe(impl.Access{Source: "src-c", Fingerprint: third.Fingerprint, At: ledgerBase})
	if got := ledger.Stats().Hits; got != 2 {
		t.Fatalf("recorded hits = %d, want 2", got)
	}
	if got := ledger.Stats().Dropped; got != 1 {
		t.Fatalf("dropped = %d, want 1", got)
	}
	if got := ledger.Coverage().Buffered; got != 2 {
		t.Fatalf("buffered = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ledger := impl.NewHoneytokenAccessLedger(ledgerConfig())
	token := plantToken(t, ledger)
	if err := ledger.Suppress("backup-agent"); err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewHoneytokenAccessLedger(ledgerConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !restored.Active(token.ID) {
		t.Fatalf("restored ledger lost active token %q", token.ID)
	}
	if !restored.IsSuppressed("backup-agent") {
		t.Fatal("restored ledger lost suppression entry")
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
