package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth2-03"
)

var gateNow = time.Date(2026, 5, 12, 8, 0, 0, 0, time.UTC)

func gateConfig() impl.GateConfig {
	return impl.GateConfig{
		MaxKeysPerIssuer:   3,
		RotationGrace:      time.Minute,
		RotationGraceQuota: 5,
		VerifyBudget:       20,
		CacheTTL:           time.Minute,
	}
}

func newGate() *impl.JwtVerifyGate {
	gate := impl.NewJwtVerifyGate(gateConfig())
	gate.SetNow(gateNow)
	return gate
}

func hsKey(kid string) impl.Key {
	return impl.Key{ID: kid, Algorithm: "HS256", Use: impl.UseSignature, Material: "material-" + kid}
}

func addKey(t *testing.T, gate *impl.JwtVerifyGate, issuer string, key impl.Key) {
	t.Helper()
	if err := gate.AddKey(issuer, key); err != nil {
		t.Fatalf("AddKey(%q, %q) failed: %v", issuer, key.ID, err)
	}
}

func signToken(t *testing.T, header, claims map[string]any, material string) string {
	t.Helper()
	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signing := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	mac := hmac.New(sha256.New, []byte(material))
	mac.Write([]byte(signing))
	return signing + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hsToken(t *testing.T, alg, kid, issuer, subject string, audience []string, expires time.Time, material string) string {
	t.Helper()
	header := map[string]any{"alg": alg, "kid": kid, "typ": "JWT"}
	claims := map[string]any{
		"iss": issuer,
		"sub": subject,
		"aud": audience,
		"exp": expires.Unix(),
	}
	return signToken(t, header, claims, material)
}

func TestAddKeyRejectsInvalidMaterial(t *testing.T) {
	gate := newGate()
	if err := gate.AddKey("iss-a", impl.Key{ID: "", Algorithm: "HS256", Use: impl.UseSignature, Material: "m"}); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("blank kid error = %v, want ErrInvalidKey", err)
	}
	if err := gate.AddKey("   ", hsKey("k1")); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidKey", err)
	}
	if err := gate.AddKey("iss-a", impl.Key{ID: "k2", Algorithm: "none", Use: impl.UseSignature, Material: "m"}); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("unsupported algorithm error = %v, want ErrInvalidKey", err)
	}
	if n := gate.KeyCount("iss-a"); n != 0 {
		t.Fatalf("key count after rejected additions = %d, want 0", n)
	}
}

func TestAddKeyRejectsConflictAndLimit(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	conflicting := hsKey("k1")
	conflicting.Algorithm = "RS256"
	if err := gate.AddKey("iss-a", conflicting); !errors.Is(err, impl.ErrKeyConflict) {
		t.Fatalf("conflict error = %v, want ErrKeyConflict", err)
	}
	if err := gate.AddKey("iss-a", hsKey("k1")); err != nil {
		t.Fatalf("idempotent re-add failed: %v", err)
	}
	addKey(t, gate, "iss-a", hsKey("k2"))
	addKey(t, gate, "iss-a", hsKey("k3"))
	if err := gate.AddKey("iss-a", hsKey("k4")); !errors.Is(err, impl.ErrKeyLimit) {
		t.Fatalf("key limit error = %v, want ErrKeyLimit", err)
	}
	if n := gate.KeyCount("iss-a"); n != 3 {
		t.Fatalf("key count = %d, want 3", n)
	}
}

func TestRemoveKeyUpdatesIssuer(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	addKey(t, gate, "iss-a", hsKey("k2"))
	if n := gate.KeyCount("iss-a"); n != 2 {
		t.Fatalf("key count = %d, want 2", n)
	}
	if err := gate.RemoveKey("iss-a", "k1"); err != nil {
		t.Fatalf("RemoveKey failed: %v", err)
	}
	if n := gate.KeyCount("iss-a"); n != 1 {
		t.Fatalf("key count after remove = %d, want 1", n)
	}
	if err := gate.RemoveKey("iss-a", "k1"); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("second remove error = %v, want ErrUnknownKey", err)
	}
	if err := gate.RemoveKey("iss-b", "k2"); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("foreign issuer remove error = %v, want ErrUnknownKey", err)
	}
}

func TestVerifyAcceptsValidToken(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	tok := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api", "admin"}, gateNow.Add(time.Hour), "material-k1")
	claims, err := gate.Verify(tok)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if claims.Issuer != "iss-a" || claims.Subject != "alice" {
		t.Fatalf("unexpected claims identity: %+v", claims)
	}
	if len(claims.Audience) != 2 || claims.Audience[1] != "admin" {
		t.Fatalf("audience = %v, want [api admin]", claims.Audience)
	}
	if claims.KeyID != "k1" || claims.Algorithm != "HS256" {
		t.Fatalf("key binding = %q/%q, want k1/HS256", claims.KeyID, claims.Algorithm)
	}
	if !claims.ExpiresAt.Equal(gateNow.Add(time.Hour)) {
		t.Fatalf("expires at %v, want %v", claims.ExpiresAt, gateNow.Add(time.Hour))
	}
}

func TestVerifyRejectsMalformedToken(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	malformed := []string{"", "one.two", "!!!.???.###", "a.b.c.d"}
	for _, tok := range malformed {
		if _, err := gate.Verify(tok); !errors.Is(err, impl.ErrMalformedToken) {
			t.Fatalf("token %q error = %v, want ErrMalformedToken", tok, err)
		}
	}
}

func TestVerifyRejectsUnknownKeyID(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	unknownKid := hsToken(t, "HS256", "k9", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(unknownKid); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("unknown kid error = %v, want ErrUnknownKey", err)
	}
	unknownIssuer := hsToken(t, "HS256", "k1", "iss-b", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(unknownIssuer); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("unknown issuer error = %v, want ErrUnknownKey", err)
	}
}

func TestVerifyRejectsAlgorithmFamilyMix(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	asymmetric := hsToken(t, "RS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(asymmetric); !errors.Is(err, impl.ErrAlgorithmFamily) {
		t.Fatalf("family mix error = %v, want ErrAlgorithmFamily", err)
	}
	otherAlg := hsToken(t, "HS384", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(otherAlg); !errors.Is(err, impl.ErrAlgorithmMismatch) {
		t.Fatalf("algorithm mismatch error = %v, want ErrAlgorithmMismatch", err)
	}
}

func TestVerifyRejectsEncryptionKey(t *testing.T) {
	gate := newGate()
	encKey := impl.Key{ID: "k-enc", Algorithm: "HS256", Use: impl.UseEncryption, Material: "material-k-enc"}
	addKey(t, gate, "iss-a", encKey)
	tok := hsToken(t, "HS256", "k-enc", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k-enc")
	if _, err := gate.Verify(tok); !errors.Is(err, impl.ErrUseMismatch) {
		t.Fatalf("encryption key error = %v, want ErrUseMismatch", err)
	}
}

func TestVerifyRejectsBadSignature(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	tok := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "wrong-material")
	if _, err := gate.Verify(tok); !errors.Is(err, impl.ErrSignatureInvalid) {
		t.Fatalf("bad signature error = %v, want ErrSignatureInvalid", err)
	}
}

func TestVerifyRejectsExpiredAndEarlyTokens(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	expired := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(-time.Minute), "material-k1")
	if _, err := gate.Verify(expired); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired token error = %v, want ErrTokenExpired", err)
	}
	header := map[string]any{"alg": "HS256", "kid": "k1", "typ": "JWT"}
	earlyClaims := map[string]any{
		"iss": "iss-a",
		"sub": "alice",
		"aud": []string{"api"},
		"exp": gateNow.Add(time.Hour).Unix(),
		"nbf": gateNow.Add(10 * time.Minute).Unix(),
	}
	early := signToken(t, header, earlyClaims, "material-k1")
	if _, err := gate.Verify(early); !errors.Is(err, impl.ErrTokenNotYetValid) {
		t.Fatalf("early token error = %v, want ErrTokenNotYetValid", err)
	}
}

func TestVerifyRejectsTypeMismatch(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	claims := map[string]any{
		"iss": "iss-a",
		"sub": "alice",
		"aud": []string{"api"},
		"exp": gateNow.Add(time.Hour).Unix(),
	}
	wrongType := map[string]any{"alg": "HS256", "kid": "k1", "typ": "JOSE+JSON"}
	if _, err := gate.Verify(signToken(t, wrongType, claims, "material-k1")); !errors.Is(err, impl.ErrTypeMismatch) {
		t.Fatalf("typ mismatch error = %v, want ErrTypeMismatch", err)
	}
	withContentType := map[string]any{"alg": "HS256", "kid": "k1", "typ": "JWT", "cty": "application/json"}
	if _, err := gate.Verify(signToken(t, withContentType, claims, "material-k1")); !errors.Is(err, impl.ErrTypeMismatch) {
		t.Fatalf("cty mismatch error = %v, want ErrTypeMismatch", err)
	}
}

func TestVerifyAudienceMatchesOneEntry(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	tok := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api", "admin"}, gateNow.Add(time.Hour), "material-k1")
	if err := gate.VerifyAudience(tok, "admin"); err != nil {
		t.Fatalf("VerifyAudience(admin) failed: %v", err)
	}
	if err := gate.VerifyAudience(tok, "billing"); !errors.Is(err, impl.ErrAudienceMismatch) {
		t.Fatalf("VerifyAudience(billing) error = %v, want ErrAudienceMismatch", err)
	}
}

func TestRotateKeepsRetiredKeyDuringGrace(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	tok := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(tok); err != nil {
		t.Fatalf("initial verify failed: %v", err)
	}
	if added := gate.Rotate("iss-a", []impl.Key{hsKey("k2")}); added != 2 {
		t.Fatalf("Rotate returned %d, want 2 (new key plus retired key in grace)", added)
	}
	if n := gate.KeyCount("iss-a"); n != 1 {
		t.Fatalf("active key count = %d, want 1", n)
	}
	if _, err := gate.Verify(tok); err != nil {
		t.Fatalf("retired key rejected inside grace window: %v", err)
	}
	if stat := gate.Stats("iss-a"); stat.Retired != 1 {
		t.Fatalf("retired count = %d, want 1", stat.Retired)
	}
	gate.SetNow(gateNow.Add(2 * time.Minute))
	if _, err := gate.Verify(tok); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("retired key accepted after grace: %v", err)
	}
	if stat := gate.Stats("iss-a"); stat.Retired != 0 || stat.Keys != 1 {
		t.Fatalf("stat after grace = %+v, want 0 retired and 1 key", stat)
	}
}

func TestVerifyBudgetIsSharedPerIssuer(t *testing.T) {
	gate := impl.NewJwtVerifyGate(impl.GateConfig{
		MaxKeysPerIssuer:   2,
		RotationGrace:      time.Minute,
		RotationGraceQuota: 4,
		VerifyBudget:       1,
		CacheTTL:           time.Minute,
	})
	gate.SetNow(gateNow)
	addKey(t, gate, "iss-a", hsKey("k1"))
	first := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	second := hsToken(t, "HS256", "k1", "iss-a", "bob", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(first); err != nil {
		t.Fatalf("first verify failed: %v", err)
	}
	if _, err := gate.Verify(first); err != nil {
		t.Fatalf("cached token rejected: %v", err)
	}
	if _, err := gate.Verify(second); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("second distinct token error = %v, want ErrBudgetExhausted", err)
	}
	stat := gate.Stats("iss-a")
	if stat.Verified != 2 || stat.Rejected != 1 {
		t.Fatalf("stat = %+v, want verified 2 rejected 1", stat)
	}
}

func TestSnapshotRestoreKeepsKeysAndStats(t *testing.T) {
	gate := newGate()
	addKey(t, gate, "iss-a", hsKey("k1"))
	tok := hsToken(t, "HS256", "k1", "iss-a", "alice", []string{"api"}, gateNow.Add(time.Hour), "material-k1")
	if _, err := gate.Verify(tok); err != nil {
		t.Fatalf("verify before snapshot failed: %v", err)
	}
	data, err := gate.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot failed: err=%v len=%d", err, len(data))
	}
	restored := impl.NewJwtVerifyGate(gateConfig())
	restored.SetNow(gateNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if n := restored.KeyCount("iss-a"); n != 1 {
		t.Fatalf("restored key count = %d, want 1", n)
	}
	if _, err := restored.Verify(tok); err != nil {
		t.Fatalf("verify after restore failed: %v", err)
	}
	stat := restored.Stats("iss-a")
	if stat.Keys != 1 || stat.Verified != 1 {
		t.Fatalf("restored stat = %+v, want 1 key and 1 verification", stat)
	}
}
