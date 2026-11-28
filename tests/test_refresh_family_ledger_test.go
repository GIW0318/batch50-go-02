package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth2-01"
)

var ledgerClock = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)

func ledgerConfig() impl.FamilyConfig {
	return impl.FamilyConfig{
		MaxFamiliesPerSubject:  2,
		MaxLiveTokensPerFamily: 4,
		GraceWindow:            30 * time.Second,
		TokenTTL:               24 * time.Hour,
	}
}

func newLedger() *impl.RefreshFamilyLedger {
	ledger := impl.NewRefreshFamilyLedger(ledgerConfig())
	ledger.SetNow(ledgerClock)
	return ledger
}

func issuedToken(t *testing.T, ledger *impl.RefreshFamilyLedger, subject string) impl.Token {
	t.Helper()
	tok, err := ledger.Issue(subject)
	if err != nil {
		t.Fatalf("Issue(%q) failed: %v", subject, err)
	}
	if tok.Value == "" || tok.Family == "" {
		t.Fatalf("Issue(%q) returned an empty token: %+v", subject, tok)
	}
	return tok
}

func rotateToken(t *testing.T, ledger *impl.RefreshFamilyLedger, tok impl.Token) impl.Token {
	t.Helper()
	next, err := ledger.Rotate(tok.Family, tok.Value)
	if err != nil {
		t.Fatalf("Rotate(%q) failed: %v", tok.Family, err)
	}
	return next
}

func TestIssueAllocatesFirstGenerationToken(t *testing.T) {
	ledger := newLedger()
	tok, err := ledger.Issue("alice")
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if tok.Subject != "alice" || tok.Family == "" || tok.Value == "" {
		t.Fatalf("unexpected token: %+v", tok)
	}
	if tok.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", tok.Generation)
	}
	if !tok.ExpiresAt.Equal(ledgerClock.Add(24 * time.Hour)) {
		t.Fatalf("expires at %v, want %v", tok.ExpiresAt, ledgerClock.Add(24*time.Hour))
	}
	stat := ledger.Stats(tok.Family)
	if stat.Generation != 1 || stat.Live != 1 || stat.Issued != 1 || stat.Revoked {
		t.Fatalf("unexpected stat: %+v", stat)
	}
}

func TestIssueRejectsBlankSubject(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.Issue("   "); !errors.Is(err, impl.ErrBlankSubject) {
		t.Fatalf("blank subject error = %v, want ErrBlankSubject", err)
	}
	if n := ledger.ActiveFamilyCount("   "); n != 0 {
		t.Fatalf("blank subject family count = %d, want 0", n)
	}
}

func TestIssueEnforcesFamilyLimitPerSubject(t *testing.T) {
	ledger := newLedger()
	first := issuedToken(t, ledger, "bob")
	second := issuedToken(t, ledger, "bob")
	if first.Family == second.Family {
		t.Fatalf("two issues shared family %q", first.Family)
	}
	if _, err := ledger.Issue("bob"); !errors.Is(err, impl.ErrFamilyLimit) {
		t.Fatalf("third family error = %v, want ErrFamilyLimit", err)
	}
	if n := ledger.ActiveFamilyCount("bob"); n != 2 {
		t.Fatalf("family count = %d, want 2", n)
	}
}

func TestFamiliesOfDifferentSubjectsAreIndependent(t *testing.T) {
	ledger := newLedger()
	alice := issuedToken(t, ledger, "alice")
	carol := issuedToken(t, ledger, "carol")
	if alice.Family == carol.Family {
		t.Fatalf("different subjects shared family %q", alice.Family)
	}
	next := rotateToken(t, ledger, alice)
	if next.Generation != 2 || next.Subject != "alice" {
		t.Fatalf("rotated token = %+v, want generation 2 of alice", next)
	}
	if n := ledger.RevokeFamily(alice.Family); n != 2 {
		t.Fatalf("revoked token count = %d, want 2", n)
	}
	if _, err := ledger.Rotate(carol.Family, carol.Value); err != nil {
		t.Fatalf("carol rotation broke after alice revocation: %v", err)
	}
	if got := ledger.Stats(carol.Family).Generation; got != 2 {
		t.Fatalf("carol generation = %d, want 2", got)
	}
	if !ledger.Stats(alice.Family).Revoked {
		t.Fatalf("alice family was not marked revoked")
	}
}

func TestRotateAdvancesGenerationAndReplacesToken(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "dave")
	next := rotateToken(t, ledger, tok)
	if next.Value == tok.Value || next.Value == "" {
		t.Fatalf("rotated value %q reused previous value %q", next.Value, tok.Value)
	}
	if next.Generation != tok.Generation+1 {
		t.Fatalf("generation = %d, want %d", next.Generation, tok.Generation+1)
	}
	stat := ledger.Stats(tok.Family)
	if stat.Generation != 2 || stat.Live != 1 || stat.Issued != 2 {
		t.Fatalf("unexpected stat after rotation: %+v", stat)
	}
}

func TestRotateRejectsUnknownFamilyAndToken(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "erin")
	if _, err := ledger.Rotate("no-such-family", tok.Value); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("unknown family error = %v, want ErrTokenUnknown", err)
	}
	if _, err := ledger.Rotate(tok.Family, "no-such-token"); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("unknown token error = %v, want ErrTokenUnknown", err)
	}
}

func TestRotateRejectsRevokedFamily(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "frank")
	if n := ledger.RevokeFamily(tok.Family); n != 1 {
		t.Fatalf("revoked token count = %d, want 1", n)
	}
	if _, err := ledger.Rotate(tok.Family, tok.Value); !errors.Is(err, impl.ErrFamilyRevoked) {
		t.Fatalf("revoked family error = %v, want ErrFamilyRevoked", err)
	}
	if !ledger.DetectReuse(tok.Family, tok.Value) {
		t.Fatalf("token of a revoked family was not flagged")
	}
}

func TestRotateRejectsExpiredToken(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "ivan")
	ledger.SetNow(ledgerClock.Add(25 * time.Hour))
	if _, err := ledger.Rotate(tok.Family, tok.Value); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired token error = %v, want ErrTokenExpired", err)
	}
}

func TestReuseOutsideGraceWindowRevokesFamily(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "grace")
	next := rotateToken(t, ledger, tok)
	ledger.SetNow(ledgerClock.Add(31 * time.Second))
	if _, err := ledger.Rotate(tok.Family, tok.Value); !errors.Is(err, impl.ErrReuseDetected) {
		t.Fatalf("late reuse error = %v, want ErrReuseDetected", err)
	}
	stat := ledger.Stats(tok.Family)
	if !stat.Revoked || !stat.Reused {
		t.Fatalf("family not flagged as leaked: %+v", stat)
	}
	if !ledger.DetectReuse(tok.Family, tok.Value) {
		t.Fatalf("reused token was not flagged")
	}
	if n := ledger.ActiveFamilyCount("grace"); n != 0 {
		t.Fatalf("active family count = %d, want 0", n)
	}
	if _, err := ledger.Rotate(tok.Family, next.Value); !errors.Is(err, impl.ErrFamilyRevoked) {
		t.Fatalf("current generation survived family revocation: %v", err)
	}
}

func TestRevokeFamilyCountsRetainedTokens(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "kate")
	next := rotateToken(t, ledger, tok)
	if n := ledger.RevokeFamily(tok.Family); n != 2 {
		t.Fatalf("revoked token count = %d, want 2", n)
	}
	if n := ledger.RevokeFamily(tok.Family); n != 0 {
		t.Fatalf("second revocation count = %d, want 0", n)
	}
	if !ledger.DetectReuse(tok.Family, next.Value) {
		t.Fatalf("token of a revoked family was not flagged")
	}
	if ledger.DetectReuse(tok.Family, "absent") {
		t.Fatalf("unknown token was flagged as reused")
	}
}

func TestStatsReportsFamilyLedger(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "liam")
	next := rotateToken(t, ledger, tok)
	stat := ledger.Stats(tok.Family)
	if stat.Family != tok.Family || stat.Subject != "liam" {
		t.Fatalf("stat identity = %+v, want family %q of liam", stat, tok.Family)
	}
	if stat.Generation != 2 || stat.Live != 1 || stat.Issued != 2 || stat.Revoked || stat.Reused {
		t.Fatalf("unexpected stat: %+v", stat)
	}
	if next.Generation != 2 {
		t.Fatalf("rotated generation = %d, want 2", next.Generation)
	}
	if zero := ledger.Stats("absent"); zero.Generation != 0 || zero.Live != 0 {
		t.Fatalf("unknown family stat = %+v, want zero value", zero)
	}
}

func TestGCReclaimsOnlyExpiredFamilies(t *testing.T) {
	ledger := newLedger()
	first := issuedToken(t, ledger, "mia")
	second := issuedToken(t, ledger, "mia")
	if n := ledger.GC(ledgerClock.Add(time.Hour)); n != 0 {
		t.Fatalf("GC before expiry removed %d families, want 0", n)
	}
	if n := ledger.GC(ledgerClock.Add(25 * time.Hour)); n != 2 {
		t.Fatalf("GC after expiry removed %d families, want 2", n)
	}
	if n := ledger.ActiveFamilyCount("mia"); n != 0 {
		t.Fatalf("family count after GC = %d, want 0", n)
	}
	if _, err := ledger.Rotate(second.Family, second.Value); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("reclaimed family error = %v, want ErrTokenUnknown", err)
	}
	if first.Family == second.Family {
		t.Fatalf("two issues shared family %q", first.Family)
	}
}

func TestSnapshotRestoreContinuesGeneration(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "nina")
	next := rotateToken(t, ledger, tok)
	data, err := ledger.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot failed: err=%v len=%d", err, len(data))
	}
	restored := impl.NewRefreshFamilyLedger(ledgerConfig())
	restored.SetNow(ledgerClock.Add(time.Minute))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Stats(tok.Family).Generation; got != 2 {
		t.Fatalf("restored generation = %d, want 2", got)
	}
	third, err := restored.Rotate(tok.Family, next.Value)
	if err != nil {
		t.Fatalf("rotate after restore failed: %v", err)
	}
	if third.Generation != 3 {
		t.Fatalf("generation after restore = %d, want 3", third.Generation)
	}
	if third.Value == next.Value {
		t.Fatalf("restore reissued the previous token value")
	}
	if got := ledger.Stats(tok.Family).Generation; got != 2 {
		t.Fatalf("original ledger generation = %d, want 2", got)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	ledger := newLedger()
	tok := issuedToken(t, ledger, "pete")
	if err := ledger.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if _, err := ledger.Rotate(tok.Family, tok.Value); err != nil {
		t.Fatalf("ledger state was damaged by a rejected snapshot: %v", err)
	}
}

func TestConcurrentIssueRespectsFamilyCap(t *testing.T) {
	ledger := impl.NewRefreshFamilyLedger(impl.FamilyConfig{
		MaxFamiliesPerSubject:  3,
		MaxLiveTokensPerFamily: 4,
		GraceWindow:            30 * time.Second,
		TokenTTL:               24 * time.Hour,
	})
	ledger.SetNow(ledgerClock)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	limited := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ledger.Issue("olga")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrFamilyLimit):
				limited++
			}
		}()
	}
	wg.Wait()
	if ok != 3 || limited != 9 {
		t.Fatalf("concurrent issue ok=%d limited=%d, want 3/9", ok, limited)
	}
	if n := ledger.ActiveFamilyCount("olga"); n != 3 {
		t.Fatalf("family count = %d, want 3", n)
	}
}
