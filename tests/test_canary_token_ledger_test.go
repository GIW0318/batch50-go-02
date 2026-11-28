package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-other2-02"
)

var ledgerClock = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

func ledgerLimits() impl.LedgerLimits {
	return impl.LedgerLimits{
		TokensPerBatch:      3,
		BatchesPerRecipient: 2,
		TokenTTLHours:       24,
		MaxSampleBytes:      4096,
	}
}

func newLedger() *impl.CanaryTokenLedger {
	ledger := impl.NewCanaryTokenLedger(ledgerLimits())
	ledger.SetNow(ledgerClock)
	return ledger
}

func sameTokenList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestIssueRejectsBlankBatchOrRecipient(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.IssueBatch("  ", "acme", 2); !errors.Is(err, impl.ErrBlankBatch) {
		t.Fatalf("blank batch error = %v, want ErrBlankBatch", err)
	}
	if _, err := ledger.IssueBatch("batch-1", "   ", 2); !errors.Is(err, impl.ErrBlankRecipient) {
		t.Fatalf("blank recipient error = %v, want ErrBlankRecipient", err)
	}
	if n := len(ledger.Tokens("batch-1")); n != 0 {
		t.Fatalf("tokens after rejected issue = %d, want 0", n)
	}
}

func TestIssueRejectsNonPositiveCount(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.IssueBatch("batch-1", "acme", 0); !errors.Is(err, impl.ErrBadCount) {
		t.Fatalf("zero count error = %v, want ErrBadCount", err)
	}
	if _, err := ledger.IssueBatch("batch-1", "acme", -2); !errors.Is(err, impl.ErrBadCount) {
		t.Fatalf("negative count error = %v, want ErrBadCount", err)
	}
}

func TestIssueReturnsUniqueTokens(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 3)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	if len(tokens) != 3 {
		t.Fatalf("issued token count = %d, want 3", len(tokens))
	}
	seen := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		if len(token) < 24 {
			t.Fatalf("token %q is shorter than 24 characters", token)
		}
		if seen[token] {
			t.Fatalf("token %q was issued twice", token)
		}
		seen[token] = true
	}
	if stored := ledger.Tokens("batch-1"); len(stored) != 3 {
		t.Fatalf("stored token count = %d, want 3", len(stored))
	}
}

func TestIssueIsIdempotent(t *testing.T) {
	ledger := newLedger()
	first, err := ledger.IssueBatch("batch-1", "acme", 3)
	if err != nil {
		t.Fatalf("first issue: %v", err)
	}
	second, err := ledger.IssueBatch("batch-1", "acme", 3)
	if err != nil {
		t.Fatalf("repeated issue: %v", err)
	}
	if !sameTokenList(first, second) {
		t.Fatalf("repeated issue returned %v, want %v", second, first)
	}
	if _, err := ledger.IssueBatch("batch-1", "acme", 2); !errors.Is(err, impl.ErrBatchReused) {
		t.Fatalf("resized reissue error = %v, want ErrBatchReused", err)
	}
	if stored := ledger.Tokens("batch-1"); len(stored) != 3 {
		t.Fatalf("stored token count after reissue = %d, want 3", len(stored))
	}
}

func TestIssueEnforcesBatchCapacity(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.IssueBatch("batch-1", "acme", 4); !errors.Is(err, impl.ErrBatchCapacity) {
		t.Fatalf("oversized batch error = %v, want ErrBatchCapacity", err)
	}
	if n := len(ledger.Tokens("batch-1")); n != 0 {
		t.Fatalf("tokens after oversized request = %d, want 0", n)
	}
}

func TestIssueEnforcesRecipientBatchLimit(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.IssueBatch("batch-1", "acme", 1); err != nil {
		t.Fatalf("first batch: %v", err)
	}
	if _, err := ledger.IssueBatch("batch-2", "acme", 1); err != nil {
		t.Fatalf("second batch: %v", err)
	}
	if _, err := ledger.IssueBatch("batch-3", "acme", 1); !errors.Is(err, impl.ErrRecipientLimit) {
		t.Fatalf("third batch error = %v, want ErrRecipientLimit", err)
	}
	batches := ledger.RecipientBatches("acme")
	if !sameTokenList(batches, []string{"batch-1", "batch-2"}) {
		t.Fatalf("recipient batches = %v, want [batch-1 batch-2]", batches)
	}
}

func TestTokensReturnsStableList(t *testing.T) {
	ledger := newLedger()
	issued, err := ledger.IssueBatch("batch-1", "acme", 2)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	first := ledger.Tokens("batch-1")
	if !sameTokenList(first, issued) {
		t.Fatalf("Tokens returned %v, want issued order %v", first, issued)
	}
	first[0] = "tampered"
	second := ledger.Tokens("batch-1")
	if sameTokenList(second, first) {
		t.Fatal("mutating the returned slice changed the stored token list")
	}
	if len(second) != 2 {
		t.Fatalf("stored token count after tamper = %d, want 2", len(second))
	}
}

func TestAttributeUnknownToken(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 1)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	attribution, ok := ledger.Attribute(tokens[0])
	if !ok {
		t.Fatal("issued token must be attributable")
	}
	if attribution.BatchID != "batch-1" || attribution.Recipient != "acme" || attribution.Status != impl.TokenActive {
		t.Fatalf("attribution = %+v, want batch-1/acme/active", attribution)
	}
	if !attribution.ExpiresAt.Equal(ledgerClock.Add(24 * time.Hour)) {
		t.Fatalf("expiry = %s, want %s", attribution.ExpiresAt, ledgerClock.Add(24*time.Hour))
	}
	if _, ok := ledger.Attribute("not-a-real-token"); ok {
		t.Fatal("unknown token must not resolve")
	}
}

func TestDetectFindsSingleBatchToken(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 1)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	detection, err := ledger.Detect("leaked page body: " + tokens[0] + " end of sample")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(detection.Hits) != 1 {
		t.Fatalf("hit count = %d, want 1", len(detection.Hits))
	}
	if detection.Hits[0].BatchID != "batch-1" || detection.Hits[0].Status != impl.TokenActive || detection.Hits[0].Token != tokens[0] {
		t.Fatalf("hit = %+v, want the issued active token", detection.Hits[0])
	}
	if !sameTokenList(detection.Batches, []string{"batch-1"}) {
		t.Fatalf("detected batches = %v, want [batch-1]", detection.Batches)
	}
	if detection.Unknown != 0 {
		t.Fatalf("unknown count = %d, want 0", detection.Unknown)
	}
}

func TestDetectReportsTwoBatches(t *testing.T) {
	ledger := newLedger()
	first, err := ledger.IssueBatch("batch-1", "acme", 1)
	if err != nil {
		t.Fatalf("first batch: %v", err)
	}
	second, err := ledger.IssueBatch("batch-2", "globex", 1)
	if err != nil {
		t.Fatalf("second batch: %v", err)
	}
	detection, err := ledger.Detect(first[0] + " then " + second[0])
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(detection.Hits) != 2 {
		t.Fatalf("hit count = %d, want 2", len(detection.Hits))
	}
	if len(detection.Batches) != 2 {
		t.Fatalf("batch count = %d, want 2", len(detection.Batches))
	}
	seen := map[string]bool{}
	for _, batch := range detection.Batches {
		seen[batch] = true
	}
	if !seen["batch-1"] || !seen["batch-2"] {
		t.Fatalf("detected batches = %v, want batch-1 and batch-2", detection.Batches)
	}
}

func TestRevokeTokenReportsRevokedHit(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 2)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	if err := ledger.RevokeToken(tokens[0]); err != nil {
		t.Fatalf("revoke token: %v", err)
	}
	detection, err := ledger.Detect("sample " + tokens[0])
	if err != nil {
		t.Fatalf("detect revoked token: %v", err)
	}
	if len(detection.Hits) != 1 || detection.Hits[0].Status != impl.TokenRevoked {
		t.Fatalf("revoked hit = %+v, want one revoked hit", detection.Hits)
	}
	attribution, ok := ledger.Attribute(tokens[0])
	if !ok {
		t.Fatal("revoked token must keep its historical attribution")
	}
	if attribution.Status != impl.TokenRevoked || attribution.BatchID != "batch-1" {
		t.Fatalf("revoked attribution = %+v, want batch-1 revoked", attribution)
	}
	if !attribution.ExpiresAt.Equal(ledgerClock.Add(24 * time.Hour)) {
		t.Fatalf("revocation moved expiry to %s", attribution.ExpiresAt)
	}
	if err := ledger.RevokeToken("missing-token"); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("unknown token revoke error = %v, want ErrTokenNotFound", err)
	}
}

func TestRevokeBatchIsIdempotent(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 2)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	if err := ledger.RevokeBatch("batch-1"); err != nil {
		t.Fatalf("first revoke: %v", err)
	}
	if err := ledger.RevokeBatch("batch-1"); err != nil {
		t.Fatalf("repeated revoke: %v", err)
	}
	state := ledger.BatchState("batch-1")
	if state != impl.BatchRevoked {
		t.Fatalf("batch state = %q, want revoked", state)
	}
	if stored := ledger.Tokens("batch-1"); len(stored) != len(tokens) {
		t.Fatalf("token history after revoke = %d, want %d", len(stored), len(tokens))
	}
	if _, err := ledger.IssueBatch("batch-1", "acme", 2); !errors.Is(err, impl.ErrBatchRevoked) {
		t.Fatalf("issue into revoked batch error = %v, want ErrBatchRevoked", err)
	}
	if err := ledger.RevokeBatch("batch-missing"); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("unknown batch revoke error = %v, want ErrBatchNotFound", err)
	}
}

func TestExtendRejectsRevokedToken(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 1)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	if err := ledger.Extend(tokens[0], ledgerClock.Add(48*time.Hour)); err != nil {
		t.Fatalf("extend active token: %v", err)
	}
	record, ok := ledger.TokenRecordOf(tokens[0])
	if !ok || !record.ExpiresAt.Equal(ledgerClock.Add(48*time.Hour)) {
		t.Fatalf("record after extend = %+v ok=%v, want expiry at +48h", record, ok)
	}
	if err := ledger.Extend(tokens[0], ledgerClock.Add(12*time.Hour)); !errors.Is(err, impl.ErrBadExtension) {
		t.Fatalf("shortening extension error = %v, want ErrBadExtension", err)
	}
	if err := ledger.RevokeToken(tokens[0]); err != nil {
		t.Fatalf("revoke token: %v", err)
	}
	if err := ledger.Extend(tokens[0], ledgerClock.Add(72*time.Hour)); !errors.Is(err, impl.ErrTokenRevoked) {
		t.Fatalf("extend revoked token error = %v, want ErrTokenRevoked", err)
	}
}

func TestSnapshotRestoreKeepsRevocation(t *testing.T) {
	ledger := newLedger()
	tokens, err := ledger.IssueBatch("batch-1", "acme", 2)
	if err != nil {
		t.Fatalf("issue batch: %v", err)
	}
	if err := ledger.RevokeToken(tokens[0]); err != nil {
		t.Fatalf("revoke token: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot returned no bytes")
	}
	restored := impl.NewCanaryTokenLedger(ledgerLimits())
	restored.SetNow(ledgerClock)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	attribution, ok := restored.Attribute(tokens[0])
	if !ok || attribution.Status != impl.TokenRevoked {
		t.Fatalf("restored attribution = %+v ok=%v, want revoked", attribution, ok)
	}
	replayed, err := restored.IssueBatch("batch-1", "acme", 2)
	if err != nil {
		t.Fatalf("reissue after restore: %v", err)
	}
	if !sameTokenList(replayed, tokens) {
		t.Fatalf("reissue after restore returned %v, want %v", replayed, tokens)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Attribute(tokens[1]); !ok {
		t.Fatal("failed restore must not drop the current token table")
	}
}

func TestConcurrentIssueSameBatchReturnsSameTokens(t *testing.T) {
	ledger := newLedger()
	const workers = 8
	results := make([][]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = ledger.IssueBatch("batch-1", "acme", 3)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d issue error: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if !sameTokenList(results[i], results[0]) {
			t.Fatalf("worker %d got %v, want %v", i, results[i], results[0])
		}
	}
	if stored := ledger.Tokens("batch-1"); len(stored) != 3 {
		t.Fatalf("stored token count after concurrent issue = %d, want 3", len(stored))
	}
}
