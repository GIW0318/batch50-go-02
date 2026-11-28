package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth-02"
)

func governorFixture(t *testing.T) *impl.DeviceCodeFlowGovernor {
	t.Helper()
	return impl.NewDeviceCodeFlowGovernor(impl.GovernorConfig{
		DefaultInterval:     5 * time.Second,
		MaxPendingPerClient: 2,
		DeviceCodeTTL:       10 * time.Minute,
		UserCodeLength:      8,
	})
}

func beginGrant(t *testing.T, g *impl.DeviceCodeFlowGovernor, clientID string) impl.DeviceGrant {
	t.Helper()
	grant, err := g.Begin(clientID, "openid profile")
	if err != nil {
		t.Fatalf("Begin(%s) failed: %v", clientID, err)
	}
	return grant
}

func TestBeginRejectsBlankClientOrScope(t *testing.T) {
	g := governorFixture(t)

	if _, err := g.Begin("", "openid"); !errors.Is(err, impl.ErrInvalidClient) {
		t.Fatalf("blank client error = %v, want ErrInvalidClient", err)
	}
	if _, err := g.Begin("device-app", " "); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("blank scope error = %v, want ErrInvalidScope", err)
	}
}

func TestBeginCreatesPendingGrant(t *testing.T) {
	g := governorFixture(t)

	grant := beginGrant(t, g, "device-app")
	if grant.DeviceCode == "" || grant.ClientID != "device-app" || grant.Scope != "openid profile" {
		t.Fatalf("grant identity = %+v", grant)
	}
	if grant.Status != impl.GrantPending {
		t.Fatalf("grant status = %q, want %q", grant.Status, impl.GrantPending)
	}
	if len(grant.UserCode) != 8 {
		t.Fatalf("user code %q length = %d, want 8", grant.UserCode, len(grant.UserCode))
	}
	normalized, err := g.NormalizeUserCode(grant.UserCode)
	if err != nil || normalized != grant.UserCode {
		t.Fatalf("issued user code not normalizable: %q err=%v", normalized, err)
	}
	if grant.Interval != 5*time.Second {
		t.Fatalf("grant interval = %v, want 5s", grant.Interval)
	}
	if !grant.ExpiresAt.Equal(grant.IssuedAt.Add(10 * time.Minute)) {
		t.Fatalf("grant expiry = %v, want issuedAt+10m", grant.ExpiresAt)
	}
}

func TestBeginEnforcesClientPendingQuota(t *testing.T) {
	g := governorFixture(t)

	beginGrant(t, g, "device-app")
	beginGrant(t, g, "device-app")
	_, err := g.Begin("device-app", "openid")
	if !errors.Is(err, impl.ErrClientQuota) {
		t.Fatalf("third Begin error = %v, want ErrClientQuota", err)
	}
	if got := g.PendingCount("device-app"); got != 2 {
		t.Fatalf("PendingCount = %d, want 2", got)
	}
}

func TestNormalizeUserCodeStripsSeparatorsAndCase(t *testing.T) {
	g := governorFixture(t)

	digits, err := g.NormalizeUserCode("abcd-efgh")
	if err != nil || digits != "ABCDEFGH" {
		t.Fatalf("normalize lower hyphen = %q err=%v, want ABCDEFGH", digits, err)
	}
	spaced, err := g.NormalizeUserCode(" ab_cd ")
	if err != nil || spaced != "ABCD" {
		t.Fatalf("normalize spaces = %q err=%v, want ABCD", spaced, err)
	}
}

func TestNormalizeUserCodeRejectsConfusableCharacters(t *testing.T) {
	g := governorFixture(t)

	for _, raw := range []string{"AB0D", "AILO", "AB1D", ""} {
		if _, err := g.NormalizeUserCode(raw); !errors.Is(err, impl.ErrUserCodeInvalid) {
			t.Fatalf("NormalizeUserCode(%q) error = %v, want ErrUserCodeInvalid", raw, err)
		}
	}
}

func TestPollFirstReturnsPending(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")

	result, err := g.Poll(grant.DeviceCode)
	if err != nil {
		t.Fatalf("first Poll failed: %v", err)
	}
	if result.Status != impl.PollPending {
		t.Fatalf("first poll status = %q, want %q", result.Status, impl.PollPending)
	}
	if result.Interval != 5*time.Second {
		t.Fatalf("first poll interval = %v, want 5s", result.Interval)
	}
	if result.Token != "" {
		t.Fatalf("first poll returned token %q before approval", result.Token)
	}
}

func TestPollTooEarlyReturnsSlowDown(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")
	if _, err := g.Poll(grant.DeviceCode); err != nil {
		t.Fatalf("first Poll failed: %v", err)
	}

	result, err := g.Poll(grant.DeviceCode)
	if err != nil {
		t.Fatalf("early Poll returned error: %v", err)
	}
	if result.Status != impl.PollSlowDown {
		t.Fatalf("early poll status = %q, want %q", result.Status, impl.PollSlowDown)
	}
	if result.Interval != 10*time.Second {
		t.Fatalf("early poll interval = %v, want 10s", result.Interval)
	}
}

func TestPollUnknownDeviceCodeRejected(t *testing.T) {
	g := governorFixture(t)

	if _, err := g.Poll("device-missing"); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("unknown device code error = %v, want ErrDeviceNotFound", err)
	}
}

func TestApproveRejectsUnknownUserCode(t *testing.T) {
	g := governorFixture(t)
	beginGrant(t, g, "device-app")

	if err := g.Approve("ZZZZZZZZ", "subject-1"); !errors.Is(err, impl.ErrUserCodeNotFound) {
		t.Fatalf("unknown user code error = %v, want ErrUserCodeNotFound", err)
	}
}

func TestApproveThenPollIssuesToken(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")

	if err := g.Approve(grant.UserCode, "subject-1"); err != nil {
		t.Fatalf("Approve failed: %v", err)
	}
	result, err := g.Poll(grant.DeviceCode)
	if err != nil {
		t.Fatalf("Poll after approve failed: %v", err)
	}
	if result.Status != impl.GrantApproved {
		t.Fatalf("poll status = %q, want %q", result.Status, impl.GrantApproved)
	}
	if result.Token == "" {
		t.Fatal("approved poll returned an empty token")
	}
}

func TestPollAfterTokenIsConsumed(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")
	if err := g.Approve(grant.UserCode, "subject-1"); err != nil {
		t.Fatalf("Approve failed: %v", err)
	}
	first, err := g.Poll(grant.DeviceCode)
	if err != nil || first.Status != impl.GrantApproved {
		t.Fatalf("first token poll = %+v err=%v", first, err)
	}

	second, err := g.Poll(grant.DeviceCode)
	if err != nil {
		t.Fatalf("second Poll returned error: %v", err)
	}
	if second.Status != impl.GrantConsumed {
		t.Fatalf("second poll status = %q, want %q", second.Status, impl.GrantConsumed)
	}
	if second.Token != "" {
		t.Fatalf("second poll returned token %q, want empty", second.Token)
	}
}

func TestDenyThenPollReportsDenial(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")

	if err := g.Deny(grant.UserCode, "abuse"); err != nil {
		t.Fatalf("Deny failed: %v", err)
	}
	result, err := g.Poll(grant.DeviceCode)
	if err != nil {
		t.Fatalf("Poll after deny failed: %v", err)
	}
	if result.Status != impl.GrantDenied || result.Reason != "abuse" {
		t.Fatalf("denied poll = %+v, want denied with reason abuse", result)
	}
}

func TestExpireReportsDroppedPendingGrants(t *testing.T) {
	g := governorFixture(t)
	first := beginGrant(t, g, "device-app")
	beginGrant(t, g, "device-app")

	if removed := g.Expire(first.IssuedAt.Add(11 * time.Minute)); removed != 2 {
		t.Fatalf("Expire removed %d grants, want 2", removed)
	}
	if _, ok := g.Lookup(first.DeviceCode); ok {
		t.Fatalf("expired device code still visible")
	}
}

func TestLookupReportsPendingGrant(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")

	stored, ok := g.Lookup(grant.DeviceCode)
	if !ok {
		t.Fatalf("Lookup(%q) not found", grant.DeviceCode)
	}
	if stored.UserCode != grant.UserCode || stored.Status != impl.GrantPending {
		t.Fatalf("stored grant = %+v, want pending grant for %s", stored, grant.UserCode)
	}
}

func TestSnapshotRestorePreservesPendingGrant(t *testing.T) {
	g := governorFixture(t)
	grant := beginGrant(t, g, "device-app")

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDeviceCodeFlowGovernor(impl.GovernorConfig{
		DefaultInterval:     5 * time.Second,
		MaxPendingPerClient: 2,
		DeviceCodeTTL:       10 * time.Minute,
		UserCodeLength:      8,
	})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.PendingCount("device-app"); got != 1 {
		t.Fatalf("restored PendingCount = %d, want 1", got)
	}
	stored, ok := restored.Lookup(grant.DeviceCode)
	if !ok || stored.UserCode != grant.UserCode {
		t.Fatalf("restored grant = %+v ok=%v", stored, ok)
	}
}
