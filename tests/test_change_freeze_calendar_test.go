package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-sre-05"
)

func newCalendar() *impl.ChangeFreezeCalendar {
	return impl.NewChangeFreezeCalendar(impl.Limits{MaxWindows: 8, MaxExceptions: 8, MaxScopeKinds: 4})
}

func freezeWindow(id string, start, end int64, scope impl.Scope) impl.Window {
	return impl.Window{ID: id, Start: start, End: end, Reason: "year-end freeze", Scope: scope}
}

func changeRequest(id, env, service, kind string) impl.Request {
	return impl.Request{ID: id, Env: env, Service: service, Kind: kind}
}

func frozenCalendar(t *testing.T) *impl.ChangeFreezeCalendar {
	t.Helper()
	c := newCalendar()
	if err := c.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{})); err != nil {
		t.Fatalf("AddWindow w1: %v", err)
	}
	return c
}

func TestAddWindowRejectsBlankID(t *testing.T) {
	c := newCalendar()
	if err := c.AddWindow(freezeWindow("  ", 100, 200, impl.Scope{})); !errors.Is(err, impl.ErrBlankWindowID) {
		t.Fatalf("blank id error = %v, want ErrBlankWindowID", err)
	}
	if stats := c.Stats(); stats.Windows != 0 {
		t.Fatalf("stats = %+v, want no windows", stats)
	}
}

func TestAddWindowRejectsInvalidInterval(t *testing.T) {
	c := newCalendar()
	if err := c.AddWindow(freezeWindow("w1", 200, 200, impl.Scope{})); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("equal bounds error = %v, want ErrInvalidWindow", err)
	}
	if err := c.AddWindow(freezeWindow("w2", 300, 100, impl.Scope{})); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("reversed bounds error = %v, want ErrInvalidWindow", err)
	}
	if err := c.AddWindow(freezeWindow("w3", -10, 100, impl.Scope{})); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("negative start error = %v, want ErrInvalidWindow", err)
	}
}

func TestAddWindowRejectsDuplicateAndLimit(t *testing.T) {
	c := newCalendar()
	if err := c.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{})); err != nil {
		t.Fatalf("AddWindow: %v", err)
	}
	if err := c.AddWindow(freezeWindow("w1", 300, 400, impl.Scope{})); !errors.Is(err, impl.ErrWindowExists) {
		t.Fatalf("duplicate error = %v, want ErrWindowExists", err)
	}
	if stats := c.Stats(); stats.Windows != 1 {
		t.Fatalf("stats = %+v, want one window", stats)
	}
	small := impl.NewChangeFreezeCalendar(impl.Limits{MaxWindows: 1, MaxExceptions: 4, MaxScopeKinds: 4})
	if err := small.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{})); err != nil {
		t.Fatalf("first window: %v", err)
	}
	if err := small.AddWindow(freezeWindow("w2", 300, 400, impl.Scope{})); !errors.Is(err, impl.ErrWindowLimit) {
		t.Fatalf("window limit error = %v, want ErrWindowLimit", err)
	}
}

func TestAddWindowValidatesScope(t *testing.T) {
	c := newCalendar()
	if err := c.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{Env: "moon"})); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown env error = %v, want ErrInvalidScope", err)
	}
	if err := c.AddWindow(freezeWindow("w2", 100, 200, impl.Scope{Kinds: []string{"deploy", "reboot"}})); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidScope", err)
	}
	small := impl.NewChangeFreezeCalendar(impl.Limits{MaxWindows: 4, MaxExceptions: 4, MaxScopeKinds: 2})
	kinds := []string{"deploy", "config", "infra"}
	if err := small.AddWindow(freezeWindow("w3", 100, 200, impl.Scope{Kinds: kinds})); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("scope limit error = %v, want ErrScopeLimit", err)
	}
}

func TestRemoveWindowClearsFreeze(t *testing.T) {
	c := frozenCalendar(t)
	req := changeRequest("req-1", "prod", "core", "deploy")
	verdict, err := c.Check(req, 150)
	if err != nil {
		t.Fatalf("Check before removal: %v", err)
	}
	if verdict.Allowed {
		t.Fatalf("verdict = %+v, want blocked before removal", verdict)
	}
	if err := c.RemoveWindow("w1"); err != nil {
		t.Fatalf("RemoveWindow: %v", err)
	}
	verdict, err = c.Check(req, 150)
	if err != nil {
		t.Fatalf("Check after removal: %v", err)
	}
	if !verdict.Allowed {
		t.Fatalf("verdict = %+v, want allowed after removal", verdict)
	}
	if err := c.RemoveWindow("w1"); !errors.Is(err, impl.ErrWindowNotFound) {
		t.Fatalf("second removal error = %v, want ErrWindowNotFound", err)
	}
}

func TestCheckAllowsOutsideWindow(t *testing.T) {
	c := frozenCalendar(t)
	for _, at := range []int64{50, 250} {
		verdict, err := c.Check(changeRequest("req-1", "prod", "core", "deploy"), at)
		if err != nil {
			t.Fatalf("Check at %d: %v", at, err)
		}
		if !verdict.Allowed {
			t.Fatalf("verdict at %d = %+v, want allowed", at, verdict)
		}
		if verdict.WindowID != "" || verdict.Reason != "" {
			t.Fatalf("verdict at %d = %+v, want no window reference", at, verdict)
		}
	}
}

func TestCheckBlocksInsideWindow(t *testing.T) {
	c := frozenCalendar(t)
	verdict, err := c.Check(changeRequest("req-1", "prod", "core", "deploy"), 150)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if verdict.Allowed {
		t.Fatalf("verdict = %+v, want blocked", verdict)
	}
	if verdict.WindowID != "w1" {
		t.Fatalf("window id = %q, want w1", verdict.WindowID)
	}
	if verdict.Reason == "" {
		t.Fatalf("verdict = %+v, want the freeze reason", verdict)
	}
}

func TestCheckMatchesScope(t *testing.T) {
	c := newCalendar()
	scope := impl.Scope{Env: "prod", Service: "core", Kinds: []string{"deploy"}}
	if err := c.AddWindow(freezeWindow("w1", 100, 200, scope)); err != nil {
		t.Fatalf("AddWindow: %v", err)
	}
	hit, err := c.Check(changeRequest("req-1", "prod", "core", "deploy"), 150)
	if err != nil {
		t.Fatalf("Check hit: %v", err)
	}
	if hit.Allowed || hit.WindowID != "w1" {
		t.Fatalf("verdict = %+v, want blocked by w1", hit)
	}
	missEnv, err := c.Check(changeRequest("req-1", "staging", "core", "deploy"), 150)
	if err != nil {
		t.Fatalf("Check env miss: %v", err)
	}
	if !missEnv.Allowed {
		t.Fatalf("verdict = %+v, want allowed for another environment", missEnv)
	}
	missKind, err := c.Check(changeRequest("req-1", "prod", "core", "config"), 150)
	if err != nil {
		t.Fatalf("Check kind miss: %v", err)
	}
	if !missKind.Allowed {
		t.Fatalf("verdict = %+v, want allowed for another change kind", missKind)
	}
}

func TestCheckRejectsInvalidRequest(t *testing.T) {
	c := frozenCalendar(t)
	if _, err := c.Check(changeRequest("  ", "prod", "core", "deploy"), 150); !errors.Is(err, impl.ErrBlankRequestID) {
		t.Fatalf("blank request error = %v, want ErrBlankRequestID", err)
	}
	if _, err := c.Check(changeRequest("req-1", "prod", "core", "deploy"), -1); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("negative time error = %v, want ErrInvalidTime", err)
	}
}

func TestSetScopeRejectsUnknownEnvAndAppliesDefault(t *testing.T) {
	c := newCalendar()
	if err := c.SetScope(impl.Scope{Env: "moon"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown env error = %v, want ErrInvalidScope", err)
	}
	if err := c.SetScope(impl.Scope{Env: "prod", Service: "core", Kinds: []string{"deploy"}}); err != nil {
		t.Fatalf("valid default scope rejected: %v", err)
	}
	if err := c.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{})); err != nil {
		t.Fatalf("AddWindow with inherited scope: %v", err)
	}
	verdict, err := c.Check(changeRequest("req-1", "prod", "core", "deploy"), 150)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if verdict.Allowed || verdict.WindowID != "w1" {
		t.Fatalf("verdict = %+v, want blocked by the inherited scope", verdict)
	}
}

func TestGrantCreatesBoundException(t *testing.T) {
	c := frozenCalendar(t)
	if err := c.AddWindow(freezeWindow("w2", 500, 700, impl.Scope{})); err != nil {
		t.Fatalf("AddWindow w2: %v", err)
	}
	req := changeRequest("req-1", "prod", "core", "deploy")
	exc, err := c.Grant(req, 500)
	if err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if exc.ID == "" || exc.Until != 500 || exc.Request.ID != "req-1" {
		t.Fatalf("exception = %+v, want identified exception until 500", exc)
	}
	verdict, err := c.Check(req, 150)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !verdict.Allowed || verdict.ExceptionID != exc.ID {
		t.Fatalf("verdict = %+v, want allowed by %q", verdict, exc.ID)
	}
	expired, err := c.Check(req, 600)
	if err != nil {
		t.Fatalf("Check after expiry: %v", err)
	}
	if expired.Allowed {
		t.Fatalf("verdict = %+v, want blocked after the exception expired", expired)
	}
	if expired.WindowID != "w2" {
		t.Fatalf("window id = %q, want w2 to take over after expiry", expired.WindowID)
	}
}

func TestGrantRejectsInvalidUntil(t *testing.T) {
	c := frozenCalendar(t)
	if _, err := c.Grant(changeRequest("req-1", "prod", "core", "deploy"), 0); !errors.Is(err, impl.ErrInvalidUntil) {
		t.Fatalf("zero expiry error = %v, want ErrInvalidUntil", err)
	}
	if _, err := c.Grant(changeRequest("req-1", "prod", "core", "deploy"), -5); !errors.Is(err, impl.ErrInvalidUntil) {
		t.Fatalf("negative expiry error = %v, want ErrInvalidUntil", err)
	}
	if _, err := c.Grant(changeRequest(" ", "prod", "core", "deploy"), 500); !errors.Is(err, impl.ErrBlankRequestID) {
		t.Fatalf("blank request error = %v, want ErrBlankRequestID", err)
	}
}

func TestRevokeThenRegrantCreatesNewException(t *testing.T) {
	c := frozenCalendar(t)
	req := changeRequest("req-1", "prod", "core", "deploy")
	first, err := c.Grant(req, 5000)
	if err != nil {
		t.Fatalf("first Grant: %v", err)
	}
	if err := c.Revoke(first.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	blocked, err := c.Check(req, 150)
	if err != nil {
		t.Fatalf("Check after revoke: %v", err)
	}
	if blocked.Allowed {
		t.Fatalf("verdict = %+v, want blocked after revoke", blocked)
	}
	second, err := c.Grant(req, 5000)
	if err != nil {
		t.Fatalf("second Grant: %v", err)
	}
	if second.ID == first.ID {
		t.Fatalf("second exception reused id %q, want a new one", first.ID)
	}
	allowed, err := c.Check(req, 150)
	if err != nil {
		t.Fatalf("Check after regrant: %v", err)
	}
	if !allowed.Allowed || allowed.ExceptionID != second.ID {
		t.Fatalf("verdict = %+v, want allowed by %q", allowed, second.ID)
	}
	if err := c.Revoke("exc-missing"); !errors.Is(err, impl.ErrExceptionNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrExceptionNotFound", err)
	}
}

func TestWindowsListsOverlapping(t *testing.T) {
	c := newCalendar()
	for _, w := range []impl.Window{
		freezeWindow("w1", 100, 200, impl.Scope{}),
		freezeWindow("w2", 300, 400, impl.Scope{}),
		freezeWindow("w3", 150, 160, impl.Scope{}),
	} {
		if err := c.AddWindow(w); err != nil {
			t.Fatalf("AddWindow(%s): %v", w.ID, err)
		}
	}
	list, err := c.Windows(0, 1000)
	if err != nil {
		t.Fatalf("Windows: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("windows = %+v, want three", list)
	}
	for i, want := range []string{"w1", "w3", "w2"} {
		if list[i].ID != want {
			t.Fatalf("window %d = %q, want %q in start order", i, list[i].ID, want)
		}
	}
	if empty, err := c.Windows(0, 50); err != nil || len(empty) != 0 {
		t.Fatalf("windows before the first start = %+v err=%v, want none", empty, err)
	}
}

func TestSnapshotRestoreKeepsWindowsAndExceptions(t *testing.T) {
	c := newCalendar()
	if err := c.SetScope(impl.Scope{Env: "staging"}); err != nil {
		t.Fatalf("SetScope: %v", err)
	}
	if err := c.AddWindow(freezeWindow("w1", 100, 200, impl.Scope{})); err != nil {
		t.Fatalf("AddWindow: %v", err)
	}
	req := changeRequest("req-1", "staging", "core", "deploy")
	exc, err := c.Grant(req, 500)
	if err != nil {
		t.Fatalf("Grant: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newCalendar()
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if stats := other.Stats(); stats.Windows != 1 || stats.Exceptions != 1 || stats.Revoked != 0 {
		t.Fatalf("stats = %+v, want one window and one live exception", stats)
	}
	verdict, err := other.Check(req, 150)
	if err != nil {
		t.Fatalf("Check after restore: %v", err)
	}
	if !verdict.Allowed || verdict.ExceptionID != exc.ID {
		t.Fatalf("verdict = %+v, want allowed by %q", verdict, exc.ID)
	}
	if list, err := other.Windows(0, 1000); err != nil || len(list) != 1 || list[0].ID != "w1" {
		t.Fatalf("windows after restore = %+v err=%v, want w1", list, err)
	}
	if err := other.Restore([]byte("<<broken>>")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := other.Stats(); stats.Windows != 1 || stats.Exceptions != 1 {
		t.Fatalf("stats after corrupt restore = %+v, want intact", stats)
	}
}
