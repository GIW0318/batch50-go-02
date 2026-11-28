package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth-01"
)

var vaultNow = time.Date(2026, 11, 20, 8, 30, 0, 0, time.UTC)

func vaultFixture(t *testing.T) *impl.PkceCodeVault {
	t.Helper()
	v := impl.NewPkceCodeVault(impl.VaultConfig{
		MaxUnredeemedPerClient: 2,
		CodeTTL:                10 * time.Minute,
	})
	v.SetNow(vaultNow)
	if err := v.RegisterClient("client-a", "user-a"); err != nil {
		t.Fatalf("RegisterClient(client-a) failed: %v", err)
	}
	if err := v.RegisterClient("client-b", "user-b"); err != nil {
		t.Fatalf("RegisterClient(client-b) failed: %v", err)
	}
	return v
}

func issueCode(t *testing.T, v *impl.PkceCodeVault, clientID, verifier string) impl.Code {
	t.Helper()
	code, err := v.Issue(clientID, "https://app.example/cb", verifier, impl.MethodS256)
	if err != nil {
		t.Fatalf("Issue(%s) failed: %v", clientID, err)
	}
	return code
}

func TestRegisterClientRejectsBlankIdentifiers(t *testing.T) {
	v := impl.NewPkceCodeVault(impl.VaultConfig{MaxUnredeemedPerClient: 2, CodeTTL: time.Minute})

	if err := v.RegisterClient("", "user-a"); !errors.Is(err, impl.ErrInvalidClient) {
		t.Fatalf("blank client error = %v, want ErrInvalidClient", err)
	}
	if err := v.RegisterClient("client-a", "  "); !errors.Is(err, impl.ErrInvalidSubject) {
		t.Fatalf("blank subject error = %v, want ErrInvalidSubject", err)
	}
}

func TestIssueRequiresRegisteredClient(t *testing.T) {
	v := vaultFixture(t)

	_, err := v.Issue("client-missing", "https://app.example/cb", "cha", impl.MethodS256)
	if !errors.Is(err, impl.ErrInvalidClient) {
		t.Fatalf("Issue for unknown client error = %v, want ErrInvalidClient", err)
	}
}

func TestIssueRejectsUnsupportedVerifierMethod(t *testing.T) {
	v := vaultFixture(t)

	_, err := v.Issue("client-a", "https://app.example/cb", "cha", "S512")
	if !errors.Is(err, impl.ErrUnsupportedMethod) {
		t.Fatalf("unsupported method error = %v, want ErrUnsupportedMethod", err)
	}
}

func TestIssueRejectsBlankRedirectAndChallenge(t *testing.T) {
	v := vaultFixture(t)

	_, err := v.Issue("client-a", " ", "cha", impl.MethodS256)
	if !errors.Is(err, impl.ErrInvalidRedirect) {
		t.Fatalf("blank redirect error = %v, want ErrInvalidRedirect", err)
	}
	_, err = v.Issue("client-a", "https://app.example/cb", "", impl.MethodPlain)
	if !errors.Is(err, impl.ErrInvalidChallenge) {
		t.Fatalf("blank challenge error = %v, want ErrInvalidChallenge", err)
	}
}

func TestIssueBindsChallengeMethodAndExpiry(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	if code.ID == "" || code.ClientID != "client-a" || code.Subject != "user-a" {
		t.Fatalf("issued code identity = %+v", code)
	}
	if code.RedirectURI != "https://app.example/cb" || code.Challenge != "cha-1" || code.Method != impl.MethodS256 {
		t.Fatalf("issued code binding = %+v", code)
	}
	if code.Redeemed {
		t.Fatalf("fresh code marked redeemed")
	}
	if !code.ExpiresAt.Equal(code.IssuedAt.Add(10 * time.Minute)) {
		t.Fatalf("expiry = %v, want issuedAt+10m = %v", code.ExpiresAt, code.IssuedAt.Add(10*time.Minute))
	}
}

func TestIssueEnforcesPerClientQuota(t *testing.T) {
	v := vaultFixture(t)

	issueCode(t, v, "client-a", "cha-1")
	issueCode(t, v, "client-a", "cha-2")
	_, err := v.Issue("client-a", "https://app.example/cb", "cha-3", impl.MethodS256)
	if !errors.Is(err, impl.ErrClientQuota) {
		t.Fatalf("third issue error = %v, want ErrClientQuota", err)
	}
	if got := v.PendingCount("client-a"); got != 2 {
		t.Fatalf("PendingCount(client-a) = %d, want 2", got)
	}
}

func TestRedeemS256AcceptsMatchingVerifier(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	grant, err := v.Redeem(code.ID, "client-a", "cha-1", "https://app.example/cb")
	if err != nil {
		t.Fatalf("Redeem with matching verifier failed: %v", err)
	}
	if grant.Token == "" || grant.CodeID != code.ID || grant.Subject != "user-a" {
		t.Fatalf("grant = %+v, want token bound to the issued code", grant)
	}
}

func TestRedeemPlainComparesExactVerifier(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "plain-secret")
	if _, err := v.Redeem(code.ID, "client-a", "plain-secret", "https://app.example/cb"); err != nil {
		t.Fatalf("Redeem plain exact verifier failed: %v", err)
	}
	other, err := v.Issue("client-a", "https://app.example/cb", "plain-secret", impl.MethodPlain)
	if err != nil {
		t.Fatalf("Issue plain failed: %v", err)
	}
	_, err = v.Redeem(other.ID, "client-a", "plain-SECRET", "https://app.example/cb")
	if !errors.Is(err, impl.ErrVerifierMismatch) {
		t.Fatalf("plain case-mismatch error = %v, want ErrVerifierMismatch", err)
	}
}

func TestRedeemRejectsUnknownCode(t *testing.T) {
	v := vaultFixture(t)

	_, err := v.Redeem("code-missing", "client-a", "cha", "https://app.example/cb")
	if !errors.Is(err, impl.ErrCodeNotFound) {
		t.Fatalf("unknown code error = %v, want ErrCodeNotFound", err)
	}
}

func TestRedeemRejectsExpiredCode(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	v.SetNow(code.IssuedAt.Add(11 * time.Minute))
	_, err := v.Redeem(code.ID, "client-a", "cha-1", "https://app.example/cb")
	if !errors.Is(err, impl.ErrCodeExpired) {
		t.Fatalf("expired code error = %v, want ErrCodeExpired", err)
	}
}

func TestRedeemRejectsForeignClient(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	_, err := v.Redeem(code.ID, "client-b", "cha-1", "https://app.example/cb")
	if !errors.Is(err, impl.ErrClientMismatch) {
		t.Fatalf("foreign client error = %v, want ErrClientMismatch", err)
	}
}

func TestConcurrentRedeemHasSingleWinner(t *testing.T) {
	v := vaultFixture(t)
	code := issueCode(t, v, "client-a", "cha-1")

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := v.Redeem(code.ID, "client-a", "cha-1", "https://app.example/cb")
			if err == nil {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if winners != 1 {
		t.Fatalf("concurrent redeem winners = %d, want exactly 1", winners)
	}
}

func TestRevokeBySubjectReturnsRevokedCount(t *testing.T) {
	v := vaultFixture(t)

	first := issueCode(t, v, "client-a", "cha-1")
	second, err := v.Issue("client-a", "https://app.example/cb", "cha-2", impl.MethodPlain)
	if err != nil {
		t.Fatalf("second Issue failed: %v", err)
	}
	if revoked := v.RevokeBySubject("user-a"); revoked != 2 {
		t.Fatalf("RevokeBySubject returned %d, want 2", revoked)
	}
	if _, ok := v.Lookup(first.ID); ok {
		t.Fatalf("revoked code %s still visible", first.ID)
	}
	if _, ok := v.Lookup(second.ID); ok {
		t.Fatalf("revoked code %s still visible", second.ID)
	}
}

func TestExpireReportsAndDropsExpiredCodes(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	if removed := v.Expire(code.IssuedAt.Add(5 * time.Minute)); removed != 0 {
		t.Fatalf("Expire before TTL removed %d codes, want 0", removed)
	}
	if removed := v.Expire(code.IssuedAt.Add(11 * time.Minute)); removed != 1 {
		t.Fatalf("Expire after TTL removed %d codes, want 1", removed)
	}
	if _, ok := v.Lookup(code.ID); ok {
		t.Fatalf("expired code still visible")
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	v := vaultFixture(t)

	code := issueCode(t, v, "client-a", "cha-1")
	data, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewPkceCodeVault(impl.VaultConfig{MaxUnredeemedPerClient: 2, CodeTTL: 10 * time.Minute})
	restored.SetNow(vaultNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.Lookup(code.ID)
	if !ok || stored.Challenge != "cha-1" || stored.Subject != "user-a" {
		t.Fatalf("restored code = %+v ok=%v", stored, ok)
	}
	if _, err := restored.Redeem(code.ID, "client-a", "cha-1", "https://app.example/cb"); err != nil {
		t.Fatalf("Redeem after Restore failed: %v", err)
	}
}
