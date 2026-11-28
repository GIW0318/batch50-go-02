package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-netfix-01"
)

const smtpTestHost = "mail.example.com"

func smtpTestConfig() impl.Config {
	return impl.Config{
		RequireStartTls:         true,
		RefusePlaintextFallback: true,
		MaxSessions:             2,
		MaxCommandsPerSession:   8,
		MaxRecipientsPerMessage: 2,
		TrustedIssuers:          []string{"corp-ca"},
		Users:                   map[string]string{"alice": "s3cret"},
	}
}

func smtpCertBlob() []byte {
	return []byte("mail.example.com|corp-ca|mail.example.com,smtp.example.com\ncorp-ca|root-ca|\n")
}

func upgradedTestSession(t *testing.T) *impl.SmtpStartTlsGuard {
	t.Helper()
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS", "auth plain"}); err != nil {
		t.Fatalf("EHLO with STARTTLS failed: %v", err)
	}
	if err := g.StartTls("s-1", smtpCertBlob()); err != nil {
		t.Fatalf("STARTTLS upgrade failed: %v", err)
	}
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS", "auth plain"}); err != nil {
		t.Fatalf("EHLO after upgrade failed: %v", err)
	}
	return g
}

func TestConfigValidateRejectsNonPositiveLimits(t *testing.T) {
	zeroSessions := smtpTestConfig()
	zeroSessions.MaxSessions = 0
	if err := zeroSessions.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero session limit error = %v, want ErrInvalidConfig", err)
	}
	noIssuers := smtpTestConfig()
	noIssuers.TrustedIssuers = nil
	if err := noIssuers.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty issuer list error = %v, want ErrInvalidConfig", err)
	}
	if err := smtpTestConfig().Validate(); err != nil {
		t.Fatalf("valid config error = %v, want nil", err)
	}
}

func TestEhloRejectsBlankSessionOrHost(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())

	if err := g.Ehlo("   ", smtpTestHost, []string{"STARTTLS"}); !errors.Is(err, impl.ErrBlankSessionID) {
		t.Fatalf("blank session error = %v, want ErrBlankSessionID", err)
	}
	if err := g.Ehlo("s-1", " ", []string{"STARTTLS"}); !errors.Is(err, impl.ErrBlankHost) {
		t.Fatalf("blank host error = %v, want ErrBlankHost", err)
	}
	if stats := g.Stats(); stats.ActiveSessions != 0 || stats.TotalSessions != 0 {
		t.Fatalf("rejected EHLO changed counters: %+v", stats)
	}
}

func TestEhloNormalizesCapabilitiesAndRecordsHost(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{" starttls ", "auth plain", "STARTTLS"}); err != nil {
		t.Fatalf("EHLO failed: %v", err)
	}

	state, ok := g.Session("s-1")
	if !ok {
		t.Fatal("Session(s-1) not found after EHLO")
	}
	if state.HeloHost != smtpTestHost {
		t.Fatalf("helo host = %q, want %q", state.HeloHost, smtpTestHost)
	}
	if len(state.Capabilities) != 2 || state.Capabilities[0] != "AUTH PLAIN" || state.Capabilities[1] != "STARTTLS" {
		t.Fatalf("capabilities = %v, want [AUTH PLAIN STARTTLS]", state.Capabilities)
	}
	if state.TlsState != impl.TlsStatePlaintext {
		t.Fatalf("tls state = %q, want %q", state.TlsState, impl.TlsStatePlaintext)
	}
}

func TestEhloEnforcesSessionCap(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("first session failed: %v", err)
	}
	if err := g.Ehlo("s-2", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("second session failed: %v", err)
	}
	if err := g.Ehlo("s-3", smtpTestHost, []string{"STARTTLS"}); !errors.Is(err, impl.ErrSessionLimit) {
		t.Fatalf("third session error = %v, want ErrSessionLimit", err)
	}

	stats := g.Stats()
	if stats.ActiveSessions != 2 || stats.TotalSessions != 2 {
		t.Fatalf("stats = %+v, want 2 active and 2 total", stats)
	}
	if _, ok := g.Session("s-3"); ok {
		t.Fatal("rejected session was created")
	}
}

func TestEhloEnforcesCommandCap(t *testing.T) {
	cfg := smtpTestConfig()
	cfg.MaxCommandsPerSession = 2
	g := impl.NewSmtpStartTlsGuard(cfg)

	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("first command failed: %v", err)
	}
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("second command failed: %v", err)
	}
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); !errors.Is(err, impl.ErrCommandLimit) {
		t.Fatalf("third command error = %v, want ErrCommandLimit", err)
	}

	state, ok := g.Session("s-1")
	if !ok || state.Commands != 2 {
		t.Fatalf("session = %+v ok=%v, want 2 counted commands", state, ok)
	}
}

func TestStartTlsRequiresEhlo(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())

	if err := g.StartTls("s-1", smtpCertBlob()); !errors.Is(err, impl.ErrNoEhlo) {
		t.Fatalf("STARTTLS before EHLO error = %v, want ErrNoEhlo", err)
	}
	if err := g.Auth("s-1", "alice", "s3cret"); !errors.Is(err, impl.ErrNoEhlo) {
		t.Fatalf("AUTH before EHLO error = %v, want ErrNoEhlo", err)
	}
	if err := g.Relay("s-1", "alice@example.com", []string{"bob@example.com"}); !errors.Is(err, impl.ErrNoEhlo) {
		t.Fatalf("RELAY before EHLO error = %v, want ErrNoEhlo", err)
	}
}

func TestStartTlsRejectsBadCertMaterial(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("EHLO failed: %v", err)
	}
	if err := g.StartTls("s-1", []byte("garbage-without-separators")); !errors.Is(err, impl.ErrBadCertBlob) {
		t.Fatalf("malformed certificate error = %v, want ErrBadCertBlob", err)
	}
	if err := g.Ehlo("s-2", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("second EHLO failed: %v", err)
	}
	untrusted := []byte("mail.example.com|unknown-ca|mail.example.com\n")
	if err := g.StartTls("s-2", untrusted); !errors.Is(err, impl.ErrCertChainInvalid) {
		t.Fatalf("untrusted chain error = %v, want ErrCertChainInvalid", err)
	}
	if state, ok := g.Session("s-2"); !ok || state.TlsState != impl.TlsStatePlaintext {
		t.Fatalf("rejected upgrade state = %+v ok=%v, want plaintext", state, ok)
	}
}

func TestStartTlsUpgradesSession(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS"}); err != nil {
		t.Fatalf("EHLO failed: %v", err)
	}
	if err := g.StartTls("s-1", smtpCertBlob()); err != nil {
		t.Fatalf("STARTTLS failed: %v", err)
	}

	state, ok := g.Session("s-1")
	if !ok || state.TlsState != impl.TlsStateUpgraded {
		t.Fatalf("state after upgrade = %+v ok=%v, want upgraded", state, ok)
	}
	if state.Commands != 2 {
		t.Fatalf("commands after upgrade = %d, want 2", state.Commands)
	}
	stats := g.Stats()
	if stats.Upgraded != 1 || stats.ActiveSessions != 1 {
		t.Fatalf("stats after upgrade = %+v, want one upgraded session", stats)
	}
	if err := g.StartTls("s-1", smtpCertBlob()); !errors.Is(err, impl.ErrAlreadyUpgraded) {
		t.Fatalf("second STARTTLS error = %v, want ErrAlreadyUpgraded", err)
	}
}

func TestAuthRequiresTlsUpgrade(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS", "AUTH PLAIN"}); err != nil {
		t.Fatalf("EHLO failed: %v", err)
	}

	if err := g.Auth("s-1", "alice", "s3cret"); !errors.Is(err, impl.ErrTlsRequired) {
		t.Fatalf("AUTH before upgrade error = %v, want ErrTlsRequired", err)
	}
	state, ok := g.Session("s-1")
	if !ok || state.Authenticated || state.User != "" {
		t.Fatalf("state after rejected AUTH = %+v ok=%v, want unauthenticated", state, ok)
	}
}

func TestAuthRejectsWrongPassword(t *testing.T) {
	g := upgradedTestSession(t)

	if err := g.Auth("s-1", "alice", "wrong"); !errors.Is(err, impl.ErrAuthFailed) {
		t.Fatalf("wrong password error = %v, want ErrAuthFailed", err)
	}
	if state, _ := g.Session("s-1"); state.Authenticated {
		t.Fatal("session authenticated after a wrong password")
	}
	if err := g.Auth("s-1", "alice", "s3cret"); err != nil {
		t.Fatalf("valid credential error = %v, want nil", err)
	}
	state, ok := g.Session("s-1")
	if !ok || !state.Authenticated || state.User != "alice" {
		t.Fatalf("state after login = %+v ok=%v, want alice authenticated", state, ok)
	}
}

func TestRelayRequiresAuthentication(t *testing.T) {
	g := upgradedTestSession(t)

	err := g.Relay("s-1", "alice@example.com", []string{"bob@example.com"})
	if !errors.Is(err, impl.ErrAuthRequired) {
		t.Fatalf("relay before auth error = %v, want ErrAuthRequired", err)
	}
	if stats := g.Stats(); stats.Messages != 0 || stats.Recipients != 0 {
		t.Fatalf("stats after rejected relay = %+v, want zero deliveries", stats)
	}
}

func TestRelayRejectsInjectedRecipient(t *testing.T) {
	g := upgradedTestSession(t)
	if err := g.Auth("s-1", "alice", "s3cret"); err != nil {
		t.Fatalf("AUTH failed: %v", err)
	}

	injected := []string{"victim@example.com\r\nRCPT TO:<relay@evil.example>"}
	if err := g.Relay("s-1", "alice@example.com", injected); !errors.Is(err, impl.ErrBadRecipient) {
		t.Fatalf("CRLF recipient error = %v, want ErrBadRecipient", err)
	}
	if err := g.Relay("s-1", "alice@example.com", []string{"../spool/queue"}); !errors.Is(err, impl.ErrBadRecipient) {
		t.Fatalf("path recipient error = %v, want ErrBadRecipient", err)
	}
	if err := g.Relay("s-1", "alice@example.com", []string{""}); !errors.Is(err, impl.ErrBadRecipient) {
		t.Fatalf("blank recipient error = %v, want ErrBadRecipient", err)
	}
	if stats := g.Stats(); stats.Messages != 0 {
		t.Fatalf("messages after rejected relays = %d, want 0", stats.Messages)
	}
}

func TestRelayEnforcesRecipientCap(t *testing.T) {
	g := upgradedTestSession(t)
	if err := g.Auth("s-1", "alice", "s3cret"); err != nil {
		t.Fatalf("AUTH failed: %v", err)
	}

	tooMany := []string{"a@example.com", "b@example.com", "c@example.com"}
	if err := g.Relay("s-1", "alice@example.com", tooMany); !errors.Is(err, impl.ErrRecipientLimit) {
		t.Fatalf("over cap error = %v, want ErrRecipientLimit", err)
	}
	if stats := g.Stats(); stats.Messages != 0 || stats.Recipients != 0 {
		t.Fatalf("stats after rejected message = %+v, want zero", stats)
	}
	if err := g.Relay("s-1", "alice@example.com", []string{"a@example.com", "b@example.com"}); err != nil {
		t.Fatalf("valid relay error = %v, want nil", err)
	}
	stats := g.Stats()
	if stats.Messages != 1 || stats.Recipients != 2 {
		t.Fatalf("stats after valid relay = %+v, want 1 message and 2 recipients", stats)
	}
}

func TestConcurrentEhloRespectsSessionCap(t *testing.T) {
	cfg := smtpTestConfig()
	cfg.MaxSessions = 4
	g := impl.NewSmtpStartTlsGuard(cfg)

	const workers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	var accepted []string
	limited, other := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("session-%02d", i)
			err := g.Ehlo(id, smtpTestHost, []string{"STARTTLS"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				accepted = append(accepted, id)
			case errors.Is(err, impl.ErrSessionLimit):
				limited++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if len(accepted) != 4 || limited != workers-4 || other != 0 {
		t.Fatalf("accept=%d limited=%d other=%d, want 4/%d/0", len(accepted), limited, other, workers-4)
	}
	if stats := g.Stats(); stats.ActiveSessions != 4 || stats.TotalSessions != 4 {
		t.Fatalf("stats = %+v, want 4 active and 4 total", stats)
	}
	for _, id := range accepted {
		if err := g.Close(id); err != nil {
			t.Fatalf("Close(%s) failed: %v", id, err)
		}
	}
	if stats := g.Stats(); stats.ActiveSessions != 0 {
		t.Fatalf("active sessions after close = %d, want 0", stats.ActiveSessions)
	}
}

func TestSnapshotRestoreContinuesState(t *testing.T) {
	g := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS", "AUTH PLAIN"}); err != nil {
		t.Fatalf("EHLO failed: %v", err)
	}
	if err := g.StartTls("s-1", smtpCertBlob()); err != nil {
		t.Fatalf("STARTTLS failed: %v", err)
	}
	if err := g.Ehlo("s-1", smtpTestHost, []string{"STARTTLS", "AUTH PLAIN"}); err != nil {
		t.Fatalf("second EHLO failed: %v", err)
	}
	if err := g.Auth("s-1", "alice", "s3cret"); err != nil {
		t.Fatalf("AUTH failed: %v", err)
	}
	if err := g.Relay("s-1", "alice@example.com", []string{"a@example.com", "b@example.com"}); err != nil {
		t.Fatalf("RELAY failed: %v", err)
	}
	before := g.Stats()

	data, err := g.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot = %d bytes err=%v, want payload", len(data), err)
	}

	restored := impl.NewSmtpStartTlsGuard(smtpTestConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := restored.Stats()
	if after != before {
		t.Fatalf("stats after restore = %+v, want %+v", after, before)
	}
	state, ok := restored.Session("s-1")
	if !ok || !state.Authenticated || state.User != "alice" || state.TlsState != impl.TlsStateUpgraded {
		t.Fatalf("restored session = %+v ok=%v", state, ok)
	}
	if state.Commands != 5 {
		t.Fatalf("restored commands = %d, want 5", state.Commands)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Session("s-1"); !ok {
		t.Fatal("corrupt Restore dropped the live session")
	}
}
