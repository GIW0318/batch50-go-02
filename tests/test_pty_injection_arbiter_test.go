package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-sys2-05"
)

var ptyNow = time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC)

func ptyLimits() impl.Limits {
	return impl.Limits{
		MaxPTYPerUser:    2,
		MaxTicketsPerPTY: 2,
		MaxTicketTTL:     30 * time.Minute,
		MaxWriteBytes:    8,
	}
}

func mustAllocate(t *testing.T, a *impl.PtyInjectionArbiter, owner string) impl.PTY {
	t.Helper()
	pty, err := a.Allocate(owner)
	if err != nil {
		t.Fatalf("Allocate(%q) failed: %v", owner, err)
	}
	return pty
}

func TestAllocateValidatesOwner(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())

	if _, err := a.Allocate("   "); !errors.Is(err, impl.ErrBlankOwner) {
		t.Fatalf("blank owner error = %v, want ErrBlankOwner", err)
	}
	pty := mustAllocate(t, a, "alice")
	if pty.ID == "" || pty.Owner != "alice" {
		t.Fatalf("allocated pty = %+v, want an id owned by alice", pty)
	}
	if pty.State != impl.StateActive {
		t.Fatalf("pty state = %q, want %q", pty.State, impl.StateActive)
	}
}

func TestAllocateEnforcesPerUserLimit(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())

	mustAllocate(t, a, "alice")
	mustAllocate(t, a, "alice")
	if _, err := a.Allocate("alice"); !errors.Is(err, impl.ErrPTYLimit) {
		t.Fatalf("over-limit Allocate error = %v, want ErrPTYLimit", err)
	}
	if _, err := a.Allocate("bob"); err != nil {
		t.Fatalf("other user Allocate failed: %v", err)
	}
}

func TestAllocateReturnsDistinctIDs(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())

	first := mustAllocate(t, a, "alice")
	second := mustAllocate(t, a, "bob")
	if first.ID == second.ID {
		t.Fatalf("both allocations returned id %q", first.ID)
	}
	if first.Owner != "alice" || second.Owner != "bob" {
		t.Fatalf("owners = %q/%q, want alice/bob", first.Owner, second.Owner)
	}
}

func TestAttachBindsControllingSession(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")

	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("first Attach failed: %v", err)
	}
	if err := a.Attach(pty.ID, "alice-s2"); !errors.Is(err, impl.ErrSessionHeld) {
		t.Fatalf("second session Attach error = %v, want ErrSessionHeld", err)
	}
	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("idempotent Attach failed: %v", err)
	}
	info, ok := a.PTYInfo(pty.ID)
	if !ok || info.Session != "alice-s1" {
		t.Fatalf("pty info = %+v ok=%v, want holder alice-s1", info, ok)
	}
}

func TestAttachRejectsUnknownAndReleased(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())

	if err := a.Attach("pty-missing", "alice-s1"); !errors.Is(err, impl.ErrPTYNotFound) {
		t.Fatalf("unknown pty Attach error = %v, want ErrPTYNotFound", err)
	}
	pty := mustAllocate(t, a, "alice")
	if err := a.Release(pty.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if err := a.Attach(pty.ID, "alice-s1"); !errors.Is(err, impl.ErrPTYReleased) {
		t.Fatalf("released pty Attach error = %v, want ErrPTYReleased", err)
	}
}

func TestWriteRequiresAuthorization(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")
	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("Attach failed: %v", err)
	}

	a.SetSession("mallory-s1")
	if _, err := a.Write(pty.ID, []byte("id\n")); !errors.Is(err, impl.ErrNotAuthorized) {
		t.Fatalf("stranger Write error = %v, want ErrNotAuthorized", err)
	}
}

func TestWriteByHolderSucceeds(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")
	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("Attach failed: %v", err)
	}

	a.SetSession("alice-s1")
	n, err := a.Write(pty.ID, []byte("whoami\n"))
	if err != nil {
		t.Fatalf("holder Write failed: %v", err)
	}
	if n != 7 {
		t.Fatalf("written bytes = %d, want 7", n)
	}
}

func TestWriteRejectsOversizeData(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")
	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("Attach failed: %v", err)
	}

	a.SetSession("alice-s1")
	n, err := a.Write(pty.ID, []byte("012345678"))
	if !errors.Is(err, impl.ErrWriteTooLarge) {
		t.Fatalf("oversize Write error = %v, want ErrWriteTooLarge", err)
	}
	if n != 0 {
		t.Fatalf("oversize Write accepted %d bytes, want 0", n)
	}
}

func TestWriteToReleasedPTY(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")
	if err := a.Attach(pty.ID, "alice-s1"); err != nil {
		t.Fatalf("Attach failed: %v", err)
	}
	if err := a.Release(pty.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}

	a.SetSession("alice-s1")
	if _, err := a.Write(pty.ID, []byte("ls\n")); !errors.Is(err, impl.ErrPTYReleased) {
		t.Fatalf("Write to released pty error = %v, want ErrPTYReleased", err)
	}
}

func TestGrantInjectAllowsCanInject(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	a.SetNow(ptyNow)
	pty := mustAllocate(t, a, "alice")

	if a.CanInject(pty.ID, "bob-s1") {
		t.Fatal("CanInject succeeded before any ticket was issued")
	}
	ticket, err := a.GrantInject(pty.ID, "bob-s1", 10*time.Minute)
	if err != nil {
		t.Fatalf("GrantInject failed: %v", err)
	}
	if ticket.ID == "" {
		t.Fatal("GrantInject returned an empty ticket id")
	}
	if !a.CanInject(pty.ID, "bob-s1") {
		t.Fatal("CanInject rejected a granted session")
	}
	if a.CanInject(pty.ID, "carol-s1") {
		t.Fatal("CanInject accepted a session without a ticket")
	}
}

func TestGrantInjectEnforcesTTLAndTicketLimit(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(impl.Limits{MaxPTYPerUser: 2, MaxTicketsPerPTY: 1, MaxTicketTTL: 30 * time.Minute, MaxWriteBytes: 8})
	a.SetNow(ptyNow)
	pty := mustAllocate(t, a, "alice")

	if _, err := a.GrantInject(pty.ID, "bob-s1", 0); !errors.Is(err, impl.ErrBadTTL) {
		t.Fatalf("zero ttl error = %v, want ErrBadTTL", err)
	}
	if _, err := a.GrantInject(pty.ID, "bob-s1", time.Hour); !errors.Is(err, impl.ErrTTLTooLong) {
		t.Fatalf("long ttl error = %v, want ErrTTLTooLong", err)
	}
	if _, err := a.GrantInject(pty.ID, "bob-s1", time.Minute); err != nil {
		t.Fatalf("first GrantInject failed: %v", err)
	}
	if _, err := a.GrantInject(pty.ID, "carol-s1", time.Minute); !errors.Is(err, impl.ErrTicketLimit) {
		t.Fatalf("ticket limit error = %v, want ErrTicketLimit", err)
	}
}

func TestRevokeInject(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	a.SetNow(ptyNow)
	pty := mustAllocate(t, a, "alice")

	if err := a.RevokeInject("ticket-missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("revoke missing ticket error = %v, want ErrTicketNotFound", err)
	}
	ticket, err := a.GrantInject(pty.ID, "bob-s1", 10*time.Minute)
	if err != nil {
		t.Fatalf("GrantInject failed: %v", err)
	}
	if err := a.RevokeInject(ticket.ID); err != nil {
		t.Fatalf("RevokeInject failed: %v", err)
	}
	if a.CanInject(pty.ID, "bob-s1") {
		t.Fatal("CanInject still accepts a revoked ticket")
	}
}

func TestReleaseIsIdempotentAndClosesTerminal(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	pty := mustAllocate(t, a, "alice")

	if err := a.Release(pty.ID); err != nil {
		t.Fatalf("first Release failed: %v", err)
	}
	info, ok := a.PTYInfo(pty.ID)
	if !ok || info.State != impl.StateReleased {
		t.Fatalf("pty after release = %+v ok=%v, want released", info, ok)
	}
	if err := a.Release(pty.ID); err != nil {
		t.Fatalf("idempotent Release failed: %v", err)
	}
	if err := a.Release("pty-missing"); !errors.Is(err, impl.ErrPTYNotFound) {
		t.Fatalf("Release unknown pty error = %v, want ErrPTYNotFound", err)
	}
}

func TestSnapshotRestoreKeepsGrants(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	a.SetNow(ptyNow)
	pty := mustAllocate(t, a, "alice")
	ticket, err := a.GrantInject(pty.ID, "bob-s1", 10*time.Minute)
	if err != nil {
		t.Fatalf("GrantInject failed: %v", err)
	}

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	b := impl.NewPtyInjectionArbiter(ptyLimits())
	b.SetNow(ptyNow)
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !b.CanInject(pty.ID, "bob-s1") {
		t.Fatal("restored arbiter lost the injection ticket")
	}
	if info, ok := b.PTYInfo(pty.ID); !ok || info.Owner != "alice" {
		t.Fatalf("restored pty = %+v ok=%v, want owner alice", info, ok)
	}
	if ticket.ID == "" {
		t.Fatal("ticket id was empty")
	}
}

func TestRestoreCorruptKeepsState(t *testing.T) {
	a := impl.NewPtyInjectionArbiter(ptyLimits())
	a.SetNow(ptyNow)
	pty := mustAllocate(t, a, "alice")
	if _, err := a.GrantInject(pty.ID, "bob-s1", 10*time.Minute); err != nil {
		t.Fatalf("GrantInject failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	b := impl.NewPtyInjectionArbiter(ptyLimits())
	b.SetNow(ptyNow)
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if err := b.Restore([]byte("[[[corrupt")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if !b.CanInject(pty.ID, "bob-s1") {
		t.Fatal("corrupt Restore destroyed the valid ticket state")
	}
	if _, ok := b.PTYInfo(pty.ID); !ok {
		t.Fatal("corrupt Restore destroyed the terminal state")
	}
}
