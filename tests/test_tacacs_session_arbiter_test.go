package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-auth2-05"
)

func arbiterConfig() impl.ArbiterConfig {
	return impl.ArbiterConfig{
		MaxSessionsPerUser:   2,
		MaxCommandsPerDevice: 4,
		MaxAccountingRecords: 3,
	}
}

func newArbiter() *impl.TacacsSessionArbiter {
	return impl.NewTacacsSessionArbiter(arbiterConfig())
}

func preparedArbiter(t *testing.T) *impl.TacacsSessionArbiter {
	t.Helper()
	arbiter := newArbiter()
	if err := arbiter.SetDeviceSecret("dev-a", "shared-a"); err != nil {
		t.Fatalf("SetDeviceSecret(dev-a) failed: %v", err)
	}
	if err := arbiter.SetDeviceSecret("dev-b", "shared-b"); err != nil {
		t.Fatalf("SetDeviceSecret(dev-b) failed: %v", err)
	}
	if err := arbiter.SetCredential("alice", "secret-1"); err != nil {
		t.Fatalf("SetCredential(alice) failed: %v", err)
	}
	if err := arbiter.SetCredential("bob", "secret-2"); err != nil {
		t.Fatalf("SetCredential(bob) failed: %v", err)
	}
	return arbiter
}

func sealPayload(t *testing.T, arbiter *impl.TacacsSessionArbiter, device string, seq uint8, payload string) []byte {
	t.Helper()
	body, err := arbiter.Seal(device, seq, payload)
	if err != nil {
		t.Fatalf("Seal(%q, %d, %q) failed: %v", device, seq, payload, err)
	}
	return body
}

func mustOpen(t *testing.T, arbiter *impl.TacacsSessionArbiter, device, user string) impl.Session {
	t.Helper()
	session, err := arbiter.OpenSession(device, user)
	if err != nil {
		t.Fatalf("OpenSession(%q, %q) failed: %v", device, user, err)
	}
	if session.ID == "" {
		t.Fatalf("OpenSession(%q, %q) returned an empty id", device, user)
	}
	return session
}

func mustAuthenticate(t *testing.T, arbiter *impl.TacacsSessionArbiter, user, password string) impl.Reply {
	t.Helper()
	body := sealPayload(t, arbiter, "dev-a", 1, "user="+user+";pass="+password)
	reply, err := arbiter.Authenticate(1, body)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if !reply.Authenticated || reply.Status != impl.StatusPass {
		t.Fatalf("authentication rejected: %+v", reply)
	}
	return reply
}

func mustAuthorize(t *testing.T, arbiter *impl.TacacsSessionArbiter, seq uint8, name string) impl.Decision {
	t.Helper()
	proof := sealPayload(t, arbiter, "dev-a", seq, "cmd="+name)
	decision, err := arbiter.Authorize(seq, impl.Command{Name: name, Proof: proof})
	if err != nil {
		t.Fatalf("Authorize(%q) failed: %v", name, err)
	}
	return decision
}

func TestSetDeviceSecretValidatesInput(t *testing.T) {
	arbiter := newArbiter()
	if err := arbiter.SetDeviceSecret("", "shared-a"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank device error = %v, want ErrInvalidInput", err)
	}
	if err := arbiter.SetDeviceSecret("dev-a", "   "); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank secret error = %v, want ErrInvalidInput", err)
	}
	if err := arbiter.SetDeviceSecret("dev-a", "shared-a"); err != nil {
		t.Fatalf("valid secret rejected: %v", err)
	}
}

func TestOpenSessionRequiresKnownDeviceAndUser(t *testing.T) {
	arbiter := preparedArbiter(t)
	if _, err := arbiter.OpenSession("   ", "alice"); !errors.Is(err, impl.ErrBlankIdentity) {
		t.Fatalf("blank identity error = %v, want ErrBlankIdentity", err)
	}
	if _, err := arbiter.OpenSession("dev-x", "alice"); !errors.Is(err, impl.ErrUnknownDevice) {
		t.Fatalf("unknown device error = %v, want ErrUnknownDevice", err)
	}
	if _, err := arbiter.OpenSession("dev-a", "nobody"); !errors.Is(err, impl.ErrUnknownUser) {
		t.Fatalf("unknown user error = %v, want ErrUnknownUser", err)
	}
}

func TestOpenSessionCreatesAuthenticatingSession(t *testing.T) {
	arbiter := preparedArbiter(t)
	session := mustOpen(t, arbiter, "dev-a", "alice")
	if session.Device != "dev-a" || session.User != "alice" {
		t.Fatalf("session identity = %q/%q, want dev-a/alice", session.Device, session.User)
	}
	if session.Phase != impl.PhaseAuthenticating {
		t.Fatalf("phase = %q, want %q", session.Phase, impl.PhaseAuthenticating)
	}
	if session.NextSeq != 1 {
		t.Fatalf("next seq = %d, want 1", session.NextSeq)
	}
	state := arbiter.SessionState(session.ID)
	if state.ID != session.ID || state.Closed || state.AuthOK {
		t.Fatalf("unexpected state: %+v", state)
	}
	if state.NextSeq != 1 {
		t.Fatalf("state next seq = %d, want 1", state.NextSeq)
	}
	if n := arbiter.AccountingCount(session.ID); n != 0 {
		t.Fatalf("accounting count = %d, want 0", n)
	}
}

func TestOpenSessionEnforcesPerUserSessionCap(t *testing.T) {
	arbiter := preparedArbiter(t)
	mustOpen(t, arbiter, "dev-a", "alice")
	mustOpen(t, arbiter, "dev-b", "alice")
	if _, err := arbiter.OpenSession("dev-a", "alice"); !errors.Is(err, impl.ErrSessionLimit) {
		t.Fatalf("third session error = %v, want ErrSessionLimit", err)
	}
	if _, err := arbiter.OpenSession("dev-a", "bob"); err != nil {
		t.Fatalf("other user was blocked: %v", err)
	}
}

func TestBindSessionRejectsUnknownAndClosed(t *testing.T) {
	arbiter := preparedArbiter(t)
	if err := arbiter.BindSession("sess-absent"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	session := mustOpen(t, arbiter, "dev-a", "alice")
	if err := arbiter.CloseSession("admin_close"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	if err := arbiter.BindSession(session.ID); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("closed session bind error = %v, want ErrSessionClosed", err)
	}
}

func TestAuthenticateSucceedsWithSealedBody(t *testing.T) {
	arbiter := preparedArbiter(t)
	session := mustOpen(t, arbiter, "dev-a", "alice")
	reply := mustAuthenticate(t, arbiter, "alice", "secret-1")
	if reply.Seq != 1 {
		t.Fatalf("reply seq = %d, want 1", reply.Seq)
	}
	state := arbiter.SessionState(session.ID)
	if state.Phase != impl.PhaseAuthorizing || !state.AuthOK {
		t.Fatalf("state after authentication = %+v", state)
	}
	if state.NextSeq != 2 {
		t.Fatalf("next seq = %d, want 2", state.NextSeq)
	}
}

func TestAuthenticateRejectsWrongPassword(t *testing.T) {
	arbiter := preparedArbiter(t)
	session := mustOpen(t, arbiter, "dev-a", "alice")
	body := sealPayload(t, arbiter, "dev-a", 1, "user=alice;pass=wrong")
	reply, err := arbiter.Authenticate(1, body)
	if err != nil {
		t.Fatalf("Authenticate returned error: %v", err)
	}
	if reply.Authenticated || reply.Status != impl.StatusFail {
		t.Fatalf("reply = %+v, want a rejection with status fail", reply)
	}
	state := arbiter.SessionState(session.ID)
	if state.AuthOK {
		t.Fatalf("session marked authenticated after a wrong password")
	}
	if state.NextSeq != 2 || state.Phase != impl.PhaseAuthenticating {
		t.Fatalf("state after failed authentication = %+v", state)
	}
}

func TestAuthenticateRejectsTamperedBody(t *testing.T) {
	arbiter := preparedArbiter(t)
	mustOpen(t, arbiter, "dev-a", "alice")
	body := sealPayload(t, arbiter, "dev-a", 1, "user=alice;pass=secret-1")
	tampered := append([]byte(nil), body...)
	tampered[0] ^= 0xff
	if _, err := arbiter.Authenticate(1, tampered); !errors.Is(err, impl.ErrBodyCorrupt) {
		t.Fatalf("tampered body error = %v, want ErrBodyCorrupt", err)
	}
}

func TestAuthenticateRejectsSeqGap(t *testing.T) {
	arbiter := preparedArbiter(t)
	session := mustOpen(t, arbiter, "dev-a", "alice")
	body := sealPayload(t, arbiter, "dev-a", 2, "user=alice;pass=secret-1")
	if _, err := arbiter.Authenticate(2, body); !errors.Is(err, impl.ErrOutOfSync) {
		t.Fatalf("sequence gap error = %v, want ErrOutOfSync", err)
	}
	if state := arbiter.SessionState(session.ID); state.NextSeq != 1 {
		t.Fatalf("sequence advanced after a gap: %d", state.NextSeq)
	}
	mustAuthenticate(t, arbiter, "alice", "secret-1")
}

func TestAuthorizeRequiresCompletedAuth(t *testing.T) {
	arbiter := preparedArbiter(t)
	mustOpen(t, arbiter, "dev-a", "alice")
	proof := sealPayload(t, arbiter, "dev-a", 1, "cmd=show")
	if _, err := arbiter.Authorize(1, impl.Command{Name: "show", Proof: proof}); !errors.Is(err, impl.ErrNotAuthenticated) {
		t.Fatalf("authorize before auth error = %v, want ErrNotAuthenticated", err)
	}
}

func TestAuthorizeAllowsGrantedAndDeniesUnknown(t *testing.T) {
	arbiter := preparedArbiter(t)
	if err := arbiter.GrantCommand("dev-a", "show", true); err != nil {
		t.Fatalf("GrantCommand failed: %v", err)
	}
	session := mustOpen(t, arbiter, "dev-a", "alice")
	mustAuthenticate(t, arbiter, "alice", "secret-1")
	allowed := mustAuthorize(t, arbiter, 2, "show")
	if !allowed.Allowed || allowed.Reason != impl.ReasonGranted {
		t.Fatalf("granted command decision = %+v", allowed)
	}
	if allowed.Seq != 2 {
		t.Fatalf("decision seq = %d, want 2", allowed.Seq)
	}
	denied := mustAuthorize(t, arbiter, 3, "reload")
	if denied.Allowed || denied.Reason != impl.ReasonDefaultDeny {
		t.Fatalf("unknown command decision = %+v", denied)
	}
	state := arbiter.SessionState(session.ID)
	if state.Commands != 2 || state.NextSeq != 4 {
		t.Fatalf("state after authorization = %+v", state)
	}
	if !state.Authorized || state.Phase != impl.PhaseAccounting {
		t.Fatalf("phase after authorization = %+v", state)
	}
}

func TestGrantCommandEnforcesDeviceCap(t *testing.T) {
	arbiter := preparedArbiter(t)
	if err := arbiter.GrantCommand("", "show", true); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank device error = %v, want ErrInvalidInput", err)
	}
	if err := arbiter.GrantCommand("dev-a", "   ", true); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank command error = %v, want ErrInvalidInput", err)
	}
	for _, name := range []string{"show", "debug", "reload", "write"} {
		if err := arbiter.GrantCommand("dev-a", name, true); err != nil {
			t.Fatalf("GrantCommand(%q) failed: %v", name, err)
		}
	}
	if err := arbiter.GrantCommand("dev-a", "erase", true); !errors.Is(err, impl.ErrCommandLimit) {
		t.Fatalf("command limit error = %v, want ErrCommandLimit", err)
	}
	if err := arbiter.GrantCommand("dev-a", "show", false); err != nil {
		t.Fatalf("updating an existing entry failed: %v", err)
	}
}

func TestAccountRequiresAuthorizationAndAppends(t *testing.T) {
	arbiter := preparedArbiter(t)
	session := mustOpen(t, arbiter, "dev-a", "alice")
	if err := arbiter.Account(1, impl.Record{Task: "start"}); !errors.Is(err, impl.ErrNotAuthorized) {
		t.Fatalf("account before auth error = %v, want ErrNotAuthorized", err)
	}
	mustAuthenticate(t, arbiter, "alice", "secret-1")
	if err := arbiter.Account(2, impl.Record{Task: "start"}); !errors.Is(err, impl.ErrNotAuthorized) {
		t.Fatalf("account before authorization error = %v, want ErrNotAuthorized", err)
	}
	if err := arbiter.GrantCommand("dev-a", "show", true); err != nil {
		t.Fatalf("GrantCommand failed: %v", err)
	}
	mustAuthorize(t, arbiter, 2, "show")
	if err := arbiter.Account(3, impl.Record{Task: "stop", Bytes: 120}); err != nil {
		t.Fatalf("Account failed: %v", err)
	}
	if n := arbiter.AccountingCount(session.ID); n != 1 {
		t.Fatalf("accounting count = %d, want 1", n)
	}
	state := arbiter.SessionState(session.ID)
	if state.Accounting != 1 || state.NextSeq != 4 {
		t.Fatalf("state after accounting = %+v", state)
	}
}

func TestCloseSessionRejectsFurtherPackets(t *testing.T) {
	arbiter := preparedArbiter(t)
	if err := arbiter.GrantCommand("dev-a", "show", true); err != nil {
		t.Fatalf("GrantCommand failed: %v", err)
	}
	session := mustOpen(t, arbiter, "dev-a", "alice")
	mustAuthenticate(t, arbiter, "alice", "secret-1")
	mustAuthorize(t, arbiter, 2, "show")
	if err := arbiter.CloseSession("admin_close"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	state := arbiter.SessionState(session.ID)
	if !state.Closed || state.Reason != "admin_close" || state.Phase != impl.PhaseClosed {
		t.Fatalf("state after close = %+v", state)
	}
	proof := sealPayload(t, arbiter, "dev-a", 3, "cmd=show")
	if _, err := arbiter.Authorize(3, impl.Command{Name: "show", Proof: proof}); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("packet after close error = %v, want ErrSessionClosed", err)
	}
	if err := arbiter.CloseSession("again"); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("second close error = %v, want ErrSessionClosed", err)
	}
}

func TestSnapshotRestoreResumesSequence(t *testing.T) {
	arbiter := preparedArbiter(t)
	if err := arbiter.GrantCommand("dev-a", "show", true); err != nil {
		t.Fatalf("GrantCommand failed: %v", err)
	}
	session := mustOpen(t, arbiter, "dev-a", "alice")
	mustAuthenticate(t, arbiter, "alice", "secret-1")
	data, err := arbiter.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot failed: err=%v len=%d", err, len(data))
	}
	restored := newArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := restored.SessionState(session.ID)
	if state.NextSeq != 2 || state.Phase != impl.PhaseAuthorizing {
		t.Fatalf("restored state = %+v, want next seq 2 in authorizing phase", state)
	}
	if err := restored.BindSession(session.ID); err != nil {
		t.Fatalf("BindSession after restore failed: %v", err)
	}
	decision := mustAuthorize(t, restored, 2, "show")
	if !decision.Allowed {
		t.Fatalf("restored authorization denied: %+v", decision)
	}
	if got := restored.AccountingCount(session.ID); got != 0 {
		t.Fatalf("restored accounting count = %d, want 0", got)
	}
}
