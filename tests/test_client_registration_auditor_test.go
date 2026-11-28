package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth2-02"
)

var auditClock = time.Date(2026, 4, 8, 9, 30, 0, 0, time.UTC)

func auditorPolicy() impl.RegistrationPolicy {
	return impl.RegistrationPolicy{
		MaxClientsPerTenant:         5,
		MaxRedirectURIsPerClient:    2,
		MaxRegistrationsPerSoftware: 2,
	}
}

func newAuditor() *impl.ClientRegistrationAuditor {
	auditor := impl.NewClientRegistrationAuditor(auditorPolicy())
	auditor.SetNow(auditClock)
	return auditor
}

func registerRequest(tenant, name string) impl.RegisterRequest {
	return impl.RegisterRequest{
		Tenant:         tenant,
		Name:           name,
		GrantType:      "authorization_code",
		ResponseType:   "code",
		RedirectURIs:   []string{"https://" + name + ".example/cb", "http://127.0.0.1:8080/cb"},
		IdempotencyKey: tenant + "/" + name,
	}
}

func mustRegister(t *testing.T, auditor *impl.ClientRegistrationAuditor, req impl.RegisterRequest) impl.Client {
	t.Helper()
	client, err := auditor.Register(req)
	if err != nil {
		t.Fatalf("Register(%q) failed: %v", req.Name, err)
	}
	if client.ID == "" {
		t.Fatalf("Register(%q) returned an empty client id", req.Name)
	}
	return client
}

func TestRegisterCreatesActiveClient(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-one"))
	if client.Secret == "" {
		t.Fatalf("client %q has an empty secret", client.ID)
	}
	if client.State != impl.ClientActive {
		t.Fatalf("state = %q, want %q", client.State, impl.ClientActive)
	}
	if client.Tenant != "tenant-a" || client.Name != "app-one" {
		t.Fatalf("unexpected identity: tenant=%q name=%q", client.Tenant, client.Name)
	}
	if len(client.RedirectURIs) != 2 {
		t.Fatalf("redirect count = %d, want 2", len(client.RedirectURIs))
	}
	if client.Version != 1 {
		t.Fatalf("version = %d, want 1", client.Version)
	}
	stored, ok := auditor.Lookup(client.ID)
	if !ok || stored.Name != "app-one" || stored.Secret != client.Secret {
		t.Fatalf("lookup mismatch: ok=%v client=%+v", ok, stored)
	}
	if n := auditor.ClientCount("tenant-a"); n != 1 {
		t.Fatalf("client count = %d, want 1", n)
	}
}

func TestRegisterRejectsBlankTenantAndName(t *testing.T) {
	auditor := newAuditor()
	blankTenant := registerRequest("   ", "app-blank")
	if _, err := auditor.Register(blankTenant); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	blankName := registerRequest("tenant-a", "   ")
	if _, err := auditor.Register(blankName); !errors.Is(err, impl.ErrBlankClientName) {
		t.Fatalf("blank name error = %v, want ErrBlankClientName", err)
	}
	if n := auditor.ClientCount("tenant-a"); n != 0 {
		t.Fatalf("client count after rejected registrations = %d, want 0", n)
	}
}

func TestCheckGrantMatrixAcceptsAndRejectsPairs(t *testing.T) {
	auditor := newAuditor()
	allowed := [][2]string{
		{"authorization_code", "code"},
		{"implicit", "token"},
		{"implicit", "id_token"},
		{"client_credentials", ""},
		{"refresh_token", ""},
	}
	for _, pair := range allowed {
		if err := auditor.CheckGrantMatrix(pair[0], pair[1]); err != nil {
			t.Fatalf("pair %v rejected: %v", pair, err)
		}
	}
	denied := [][2]string{
		{"implicit", "code"},
		{"client_credentials", "code"},
		{"authorization_code", "token"},
		{"password", ""},
	}
	for _, pair := range denied {
		if err := auditor.CheckGrantMatrix(pair[0], pair[1]); !errors.Is(err, impl.ErrGrantMatrix) {
			t.Fatalf("pair %v error = %v, want ErrGrantMatrix", pair, err)
		}
	}
}

func TestRegisterRejectsInvalidGrantCombination(t *testing.T) {
	auditor := newAuditor()
	req := registerRequest("tenant-a", "cc-app")
	req.GrantType = "client_credentials"
	req.ResponseType = "code"
	if _, err := auditor.Register(req); !errors.Is(err, impl.ErrGrantMatrix) {
		t.Fatalf("invalid combination error = %v, want ErrGrantMatrix", err)
	}
	quota := auditor.Quota("tenant-a")
	if quota.Clients != 0 || quota.Limit != 5 || quota.Remaining != 5 {
		t.Fatalf("quota after rejected registration = %+v", quota)
	}
}

func TestValidateRedirectAcceptsHTTPSAndLoopback(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-two"))
	if err := auditor.ValidateRedirect(client.ID, "https://app-two.example/cb"); err != nil {
		t.Fatalf("https redirect rejected: %v", err)
	}
	if err := auditor.ValidateRedirect(client.ID, "http://127.0.0.1:8080/cb"); err != nil {
		t.Fatalf("loopback redirect rejected: %v", err)
	}
}

func TestValidateRedirectRejectsPlainHTTPHost(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-three"))
	if err := auditor.ValidateRedirect(client.ID, "http://app-three.example/cb"); !errors.Is(err, impl.ErrRedirectHTTPS) {
		t.Fatalf("plain http error = %v, want ErrRedirectHTTPS", err)
	}
	if err := auditor.ValidateRedirect(client.ID, "ftp://app-three.example/cb"); !errors.Is(err, impl.ErrRedirectHTTPS) {
		t.Fatalf("ftp scheme error = %v, want ErrRedirectHTTPS", err)
	}
}

func TestValidateRedirectRejectsFragmentUserInfoAndWildcard(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-four"))
	invalid := []string{
		"https://app-four.example/cb#frag",
		"https://user:pw@app-four.example/cb",
		"https://*.app-four.example/cb",
	}
	for _, uri := range invalid {
		if err := auditor.ValidateRedirect(client.ID, uri); !errors.Is(err, impl.ErrRedirectURI) {
			t.Fatalf("uri %q error = %v, want ErrRedirectURI", uri, err)
		}
	}
}

func TestValidateRedirectRejectsUnregisteredURI(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-five"))
	if err := auditor.ValidateRedirect(client.ID, "https://other.example/cb"); !errors.Is(err, impl.ErrRedirectUnknown) {
		t.Fatalf("unregistered uri error = %v, want ErrRedirectUnknown", err)
	}
	if err := auditor.ValidateRedirect("cli-absent", "https://other.example/cb"); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("unknown client error = %v, want ErrClientNotFound", err)
	}
}

func TestRegisterEnforcesRedirectLimit(t *testing.T) {
	auditor := newAuditor()
	req := registerRequest("tenant-a", "app-six")
	req.RedirectURIs = []string{
		"https://app-six.example/a",
		"https://app-six.example/b",
		"https://app-six.example/c",
	}
	if _, err := auditor.Register(req); !errors.Is(err, impl.ErrRedirectLimit) {
		t.Fatalf("redirect limit error = %v, want ErrRedirectLimit", err)
	}
	if n := auditor.ClientCount("tenant-a"); n != 0 {
		t.Fatalf("client count = %d, want 0", n)
	}
}

func TestRegisterEnforcesTenantQuota(t *testing.T) {
	auditor := impl.NewClientRegistrationAuditor(impl.RegistrationPolicy{
		MaxClientsPerTenant:         2,
		MaxRedirectURIsPerClient:    2,
		MaxRegistrationsPerSoftware: 2,
	})
	auditor.SetNow(auditClock)
	mustRegister(t, auditor, registerRequest("tenant-q", "app-alpha"))
	mustRegister(t, auditor, registerRequest("tenant-q", "app-beta"))
	if _, err := auditor.Register(registerRequest("tenant-q", "app-gamma")); !errors.Is(err, impl.ErrTenantQuota) {
		t.Fatalf("quota error = %v, want ErrTenantQuota", err)
	}
	quota := auditor.Quota("tenant-q")
	if quota.Clients != 2 || quota.Limit != 2 || quota.Remaining != 0 {
		t.Fatalf("quota = %+v, want 2/2/0", quota)
	}
}

func TestUpdateReplacesMetadata(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-upd"))
	updated, err := auditor.Update(client.ID, impl.UpdateRequest{
		Name:         "app-upd-v2",
		GrantType:    "authorization_code",
		ResponseType: "code",
		RedirectURIs: []string{"https://app-upd.example/v2"},
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.Name != "app-upd-v2" || updated.Version != 2 {
		t.Fatalf("updated client = %+v, want new name and version 2", updated)
	}
	if len(updated.RedirectURIs) != 1 || updated.RedirectURIs[0] != "https://app-upd.example/v2" {
		t.Fatalf("redirect list = %v", updated.RedirectURIs)
	}
	if err := auditor.ValidateRedirect(client.ID, "https://app-upd.example/v2"); err != nil {
		t.Fatalf("updated redirect rejected: %v", err)
	}
	if n := auditor.ClientCount("tenant-a"); n != 1 {
		t.Fatalf("client count = %d, want 1", n)
	}
}

func TestUpdateFailureKeepsOldMetadata(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-keep"))
	_, err := auditor.Update(client.ID, impl.UpdateRequest{
		Name:         "app-keep-v2",
		GrantType:    "authorization_code",
		ResponseType: "code",
		RedirectURIs: []string{"http://evil.example/cb"},
	})
	if !errors.Is(err, impl.ErrRedirectHTTPS) {
		t.Fatalf("failing update error = %v, want ErrRedirectHTTPS", err)
	}
	stored, ok := auditor.Lookup(client.ID)
	if !ok {
		t.Fatalf("client disappeared after a failed update")
	}
	if stored.Name != "app-keep" || stored.Version != 1 {
		t.Fatalf("metadata was partially updated: %+v", stored)
	}
	if len(stored.RedirectURIs) != 2 {
		t.Fatalf("redirect count = %d, want 2", len(stored.RedirectURIs))
	}
	if err := auditor.ValidateRedirect(client.ID, "https://app-keep.example/cb"); err != nil {
		t.Fatalf("old redirect no longer accepted: %v", err)
	}
}

func TestBindSoftwareEnforcesDeviceCap(t *testing.T) {
	auditor := newAuditor()
	const statement = "iss=sw-1;exp=4102444800"
	first := mustRegister(t, auditor, registerRequest("tenant-s", "dev-one"))
	if err := auditor.BindSoftware(first.ID, "sw-1", statement); err != nil {
		t.Fatalf("bind first device failed: %v", err)
	}
	bound, ok := auditor.Lookup(first.ID)
	if !ok || bound.SoftwareID != "sw-1" {
		t.Fatalf("software id not stored: ok=%v id=%q", ok, bound.SoftwareID)
	}
	second := mustRegister(t, auditor, registerRequest("tenant-s", "dev-two"))
	if err := auditor.BindSoftware(second.ID, "sw-1", statement); err != nil {
		t.Fatalf("bind second device failed: %v", err)
	}
	third := mustRegister(t, auditor, registerRequest("tenant-s", "dev-three"))
	if err := auditor.BindSoftware(third.ID, "sw-1", "garbage"); !errors.Is(err, impl.ErrBadStatement) {
		t.Fatalf("malformed statement error = %v, want ErrBadStatement", err)
	}
	if err := auditor.BindSoftware(third.ID, "sw-1", statement); !errors.Is(err, impl.ErrSoftwareLimit) {
		t.Fatalf("device cap error = %v, want ErrSoftwareLimit", err)
	}
	if n := auditor.ClientCount("tenant-s"); n != 3 {
		t.Fatalf("client count = %d, want 3", n)
	}
}

func TestRevokeClientBlocksFurtherUse(t *testing.T) {
	auditor := newAuditor()
	client := mustRegister(t, auditor, registerRequest("tenant-a", "app-rev"))
	if err := auditor.Revoke(client.ID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	stored, ok := auditor.Lookup(client.ID)
	if !ok || stored.State != impl.ClientRevoked {
		t.Fatalf("state after revoke: ok=%v state=%q", ok, stored.State)
	}
	if err := auditor.ValidateRedirect(client.ID, "https://app-rev.example/cb"); !errors.Is(err, impl.ErrClientRevoked) {
		t.Fatalf("revoked client redirect error = %v, want ErrClientRevoked", err)
	}
	_, err := auditor.Update(client.ID, impl.UpdateRequest{
		Name:         "app-rev-v2",
		GrantType:    "authorization_code",
		ResponseType: "code",
		RedirectURIs: []string{"https://app-rev.example/cb"},
	})
	if !errors.Is(err, impl.ErrClientRevoked) {
		t.Fatalf("revoked client update error = %v, want ErrClientRevoked", err)
	}
	if err := auditor.Revoke(client.ID); err != nil {
		t.Fatalf("second revoke failed: %v", err)
	}
	if n := auditor.ClientCount("tenant-a"); n != 0 {
		t.Fatalf("client count after revoke = %d, want 0", n)
	}
	if quota := auditor.Quota("tenant-a"); quota.Remaining != 5 {
		t.Fatalf("quota remaining after revoke = %d, want 5", quota.Remaining)
	}
	if err := auditor.Revoke("cli-absent"); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("unknown client revoke error = %v, want ErrClientNotFound", err)
	}
}

func TestSnapshotRestoreKeepsClientsAndQuota(t *testing.T) {
	policy := impl.RegistrationPolicy{
		MaxClientsPerTenant:         2,
		MaxRedirectURIsPerClient:    2,
		MaxRegistrationsPerSoftware: 2,
	}
	auditor := impl.NewClientRegistrationAuditor(policy)
	auditor.SetNow(auditClock)
	first := mustRegister(t, auditor, registerRequest("tenant-r", "app-x"))
	mustRegister(t, auditor, registerRequest("tenant-r", "app-y"))
	data, err := auditor.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot failed: err=%v len=%d", err, len(data))
	}
	restored := impl.NewClientRegistrationAuditor(policy)
	restored.SetNow(auditClock.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.Lookup(first.ID)
	if !ok || stored.Tenant != "tenant-r" {
		t.Fatalf("restored client missing: ok=%v tenant=%q", ok, stored.Tenant)
	}
	if n := restored.ClientCount("tenant-r"); n != 2 {
		t.Fatalf("restored client count = %d, want 2", n)
	}
	if quota := restored.Quota("tenant-r"); quota.Clients != 2 || quota.Remaining != 0 {
		t.Fatalf("restored quota = %+v, want 2/0", quota)
	}
	if err := restored.ValidateRedirect(first.ID, "https://app-x.example/cb"); err != nil {
		t.Fatalf("restored redirect rejected: %v", err)
	}
	if _, err := restored.Register(registerRequest("tenant-r", "app-z")); !errors.Is(err, impl.ErrTenantQuota) {
		t.Fatalf("quota was not restored: %v", err)
	}
}
