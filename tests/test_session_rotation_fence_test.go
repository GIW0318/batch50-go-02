package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth-04"
)

var fenceBase = time.Date(2026, 11, 25, 9, 15, 0, 0, time.UTC)

func fenceFixture(t *testing.T) *impl.SessionRotationFence {
	t.Helper()
	f := impl.NewSessionRotationFence(impl.FenceConfig{MaxActivePerUser: 2, DrainWindow: 90 * time.Second})
	f.SetNow(fenceBase)
	return f
}

func fenceAttrs() impl.Attrs {
	return impl.Attrs{Roles: []string{"reader", "auditor"}, Privileged: false}
}

func createSession(t *testing.T, f *impl.SessionRotationFence, userID string) impl.Session {
	t.Helper()
	session, err := f.Create(userID, fenceAttrs())
	if err != nil {
		t.Fatalf("Create(%s) failed: %v", userID, err)
	}
	return session
}

func TestCreateRejectsBlankUser(t *testing.T) {
	f := fenceFixture(t)

	if _, err := f.Create("  ", fenceAttrs()); !errors.Is(err, impl.ErrInvalidUser) {
		t.Fatalf("blank user error = %v, want ErrInvalidUser", err)
	}
}

func TestCreateReturnsActiveSession(t *testing.T) {
	f := fenceFixture(t)

	session := createSession(t, f, "user-a")
	if session.ID == "" || session.UserID != "user-a" {
		t.Fatalf("session identity = %+v", session)
	}
	if session.State != impl.SessionActive || session.Generation != 1 {
		t.Fatalf("session state = %+v, want active generation 1", session)
	}
	if !session.CreatedAt.Equal(fenceBase) {
		t.Fatalf("created at = %v, want %v", session.CreatedAt, fenceBase)
	}
}

func TestCreateEnforcesPerUserSessionCap(t *testing.T) {
	f := fenceFixture(t)

	createSession(t, f, "user-a")
	createSession(t, f, "user-a")
	if _, err := f.Create("user-a", fenceAttrs()); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("third Create error = %v, want ErrQuotaExceeded", err)
	}
	if got := f.ActiveCount("user-a"); got != 2 {
		t.Fatalf("ActiveCount = %d, want 2", got)
	}
}

func TestRotateRejectsUnknownSession(t *testing.T) {
	f := fenceFixture(t)

	_, err := f.Rotate("session-missing", impl.ReasonPrivilegeChange)
	if !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestRotateRejectsBlankReason(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")

	if _, err := f.Rotate(session.ID, " "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v, want ErrInvalidReason", err)
	}
}

func TestRotateIssuesNewIdentifierAndGeneration(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")

	rotated, err := f.Rotate(session.ID, impl.ReasonPasswordChange)
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}
	if rotated.ID == "" || rotated.ID == session.ID {
		t.Fatalf("rotated id = %q, want a fresh identifier", rotated.ID)
	}
	if rotated.Generation != 2 || rotated.State != impl.SessionActive {
		t.Fatalf("rotated session = %+v, want active generation 2", rotated)
	}
	old, ok := f.Lookup(session.ID)
	if !ok || old.State != impl.SessionDraining {
		t.Fatalf("old session = %+v ok=%v, want draining", old, ok)
	}
}

func TestRotatePreservesAttributes(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")

	rotated, err := f.Rotate(session.ID, impl.ReasonPrivilegeChange)
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}
	if rotated.UserID != "user-a" || rotated.Attrs.Privileged != session.Attrs.Privileged {
		t.Fatalf("rotated attrs = %+v, want user and privilege flag preserved", rotated.Attrs)
	}
	if len(rotated.Attrs.Roles) != 2 || rotated.Attrs.Roles[0] != "reader" || rotated.Attrs.Roles[1] != "auditor" {
		t.Fatalf("rotated roles = %v, want the original two roles", rotated.Attrs.Roles)
	}
}

func TestAuthorizeAllowsWriteOnActiveSession(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")

	decision, err := f.Authorize(session.ID, impl.OpWrite)
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if !decision.Allowed || decision.SessionID != session.ID {
		t.Fatalf("decision = %+v, want allowed on %s", decision, session.ID)
	}
}

func TestAuthorizeDeniesWriteOnDrainingSession(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")
	rotated, err := f.Rotate(session.ID, impl.ReasonPrivilegeChange)
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}

	old, err := f.Authorize(session.ID, impl.OpWrite)
	if err != nil {
		t.Fatalf("Authorize on old session returned error: %v", err)
	}
	if old.Allowed || old.Reason != impl.DenyWriteForbidden {
		t.Fatalf("old write decision = %+v, want write_forbidden", old)
	}
	fresh, err := f.Authorize(rotated.ID, impl.OpWrite)
	if err != nil || !fresh.Allowed {
		t.Fatalf("new session write decision = %+v err=%v, want allowed", fresh, err)
	}
}

func TestAuthorizeRejectsUnknownSession(t *testing.T) {
	f := fenceFixture(t)

	if _, err := f.Authorize("session-missing", impl.OpRead); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session authorize error = %v, want ErrSessionNotFound", err)
	}
}

func TestDrainStateReportsReadOnlyWindow(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")
	if _, err := f.Rotate(session.ID, impl.ReasonPrivilegeChange); err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}

	drain, err := f.DrainState(session.ID)
	if err != nil {
		t.Fatalf("DrainState failed: %v", err)
	}
	if !drain.ReadOnly || drain.Completed {
		t.Fatalf("drain = %+v, want read-only and not completed", drain)
	}
	if !drain.Until.Equal(fenceBase.Add(90 * time.Second)) {
		t.Fatalf("drain until = %v, want %v", drain.Until, fenceBase.Add(90*time.Second))
	}
}

func TestCompleteDrainClosesOldSession(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")
	if _, err := f.Rotate(session.ID, impl.ReasonPrivilegeChange); err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}

	if err := f.CompleteDrain(session.ID); err != nil {
		t.Fatalf("CompleteDrain failed: %v", err)
	}
	drain, err := f.DrainState(session.ID)
	if err != nil {
		t.Fatalf("DrainState after completion failed: %v", err)
	}
	if !drain.Completed {
		t.Fatalf("drain = %+v, want completed", drain)
	}
	closed, ok := f.Lookup(session.ID)
	if !ok || closed.State != impl.SessionClosed {
		t.Fatalf("closed session = %+v ok=%v", closed, ok)
	}
}

func TestRevokeUserClosesAllSessions(t *testing.T) {
	f := fenceFixture(t)

	createSession(t, f, "user-a")
	createSession(t, f, "user-a")
	other := createSession(t, f, "user-b")
	if revoked := f.RevokeUser("user-a"); revoked != 2 {
		t.Fatalf("RevokeUser returned %d, want 2", revoked)
	}
	if got := f.ActiveCount("user-a"); got != 0 {
		t.Fatalf("ActiveCount(user-a) = %d, want 0", got)
	}
	if stored, ok := f.Lookup(other.ID); !ok || stored.State != impl.SessionActive {
		t.Fatalf("other user session = %+v ok=%v, want untouched", stored, ok)
	}
}

func TestConcurrentRotateHasSingleWinner(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	ids := make([]string, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rotated, err := f.Rotate(session.ID, impl.ReasonPrivilegeChange)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			}
			ids = append(ids, rotated.ID)
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("concurrent rotate successes = %d, want exactly 1", successes)
	}
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("rotated ids = %v, want one shared identifier", ids)
		}
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	f := fenceFixture(t)
	session := createSession(t, f, "user-a")
	if _, err := f.Rotate(session.ID, impl.ReasonRevoked); err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}

	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSessionRotationFence(impl.FenceConfig{MaxActivePerUser: 2, DrainWindow: 90 * time.Second})
	restored.SetNow(fenceBase)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.ActiveCount("user-a"); got != 1 {
		t.Fatalf("restored ActiveCount = %d, want 1", got)
	}
	old, ok := restored.Lookup(session.ID)
	if !ok || old.State != impl.SessionDraining {
		t.Fatalf("restored old session = %+v ok=%v, want draining", old, ok)
	}
	drain, err := restored.DrainState(session.ID)
	if err != nil || !drain.ReadOnly {
		t.Fatalf("restored drain = %+v err=%v", drain, err)
	}
}
