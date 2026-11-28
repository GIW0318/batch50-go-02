package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch50-go-safety-sys2-01"
)

func arbiterLimits() impl.Limits {
	return impl.Limits{MaxProtectedFiles: 4, MaxBatchOps: 4, MaxAuditEntries: 6}
}

func mustRegister(t *testing.T, a *impl.ImmutableAttrArbiter, path, owner string, dir bool, size int64) {
	t.Helper()
	if err := a.Register(path, owner, dir, size); err != nil {
		t.Fatalf("Register(%q) failed: %v", path, err)
	}
}

func TestRegisterValidatesPathAndOwner(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")

	if err := a.Register("   ", "alice", false, 4); !errors.Is(err, impl.ErrPathBlank) {
		t.Fatalf("blank path error = %v, want ErrPathBlank", err)
	}
	if err := a.Register("/srv/data.bin", "  ", false, 4); !errors.Is(err, impl.ErrBlankOwner) {
		t.Fatalf("blank owner error = %v, want ErrBlankOwner", err)
	}
	if err := a.Register("/srv/data.bin", "alice", false, 4); err != nil {
		t.Fatalf("valid Register failed: %v", err)
	}
}

func TestRegisterEnforcesFileLimit(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(impl.Limits{MaxProtectedFiles: 2, MaxBatchOps: 4, MaxAuditEntries: 8}, "root")
	a.SetCaller("alice")
	for i := 0; i < 2; i++ {
		mustRegister(t, a, fmt.Sprintf("/srv/f%d.bin", i), "alice", false, 8)
	}

	err := a.Register("/srv/overflow.bin", "alice", false, 8)
	if !errors.Is(err, impl.ErrFileLimit) {
		t.Fatalf("over-limit Register error = %v, want ErrFileLimit", err)
	}
}

func TestSetImmutableRequiresOwnerOrAdmin(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	mustRegister(t, a, "/etc/svc.conf", "alice", false, 16)

	a.SetCaller("mallory")
	if err := a.SetImmutable("/etc/svc.conf", true); !errors.Is(err, impl.ErrNotOwner) {
		t.Fatalf("stranger SetImmutable error = %v, want ErrNotOwner", err)
	}
	a.SetCaller("root")
	if err := a.SetImmutable("/etc/svc.conf", true); err != nil {
		t.Fatalf("admin SetImmutable failed: %v", err)
	}
	a.SetCaller("alice")
	if err := a.SetImmutable("/etc/svc.conf", false); err != nil {
		t.Fatalf("owner clear SetImmutable failed: %v", err)
	}
}

func TestSetImmutableIsIdempotent(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/etc/ledger.db", "alice", false, 64)

	for i := 0; i < 2; i++ {
		if err := a.SetImmutable("/etc/ledger.db", true); err != nil {
			t.Fatalf("SetImmutable pass %d failed: %v", i, err)
		}
	}
	flags, err := a.Get("/etc/ledger.db")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if !flags.Immutable {
		t.Fatalf("immutable flag = %v, want true", flags.Immutable)
	}
	if flags.AppendOnly {
		t.Fatalf("append-only flag = %v, want false", flags.AppendOnly)
	}
}

func TestImmutableBlocksWriteTruncateRemove(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/etc/audit.conf", "alice", false, 32)
	if err := a.SetImmutable("/etc/audit.conf", true); err != nil {
		t.Fatalf("SetImmutable failed: %v", err)
	}

	if err := a.CanWrite("/etc/audit.conf", 0, 4); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("CanWrite immutable error = %v, want ErrImmutable", err)
	}
	if err := a.CanTruncate("/etc/audit.conf"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("CanTruncate immutable error = %v, want ErrImmutable", err)
	}
	if err := a.CanRemove("/etc/audit.conf"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("CanRemove immutable error = %v, want ErrImmutable", err)
	}
}

func TestAppendOnlyFlagsRoundTrip(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/var/log/edge.log", "alice", false, 100)

	if err := a.SetAppendOnly("/var/log/edge.log", true); err != nil {
		t.Fatalf("SetAppendOnly on failed: %v", err)
	}
	on, err := a.Get("/var/log/edge.log")
	if err != nil {
		t.Fatalf("Get after set failed: %v", err)
	}
	if !on.AppendOnly || on.Immutable {
		t.Fatalf("flags after set = %+v, want append-only only", on)
	}

	if err := a.SetAppendOnly("/var/log/edge.log", false); err != nil {
		t.Fatalf("SetAppendOnly off failed: %v", err)
	}
	off, err := a.Get("/var/log/edge.log")
	if err != nil {
		t.Fatalf("Get after clear failed: %v", err)
	}
	if off.AppendOnly || off.Immutable {
		t.Fatalf("flags after clear = %+v, want none", off)
	}
	if err := a.CanTruncate("/var/log/edge.log"); err != nil {
		t.Fatalf("CanTruncate after clear failed: %v", err)
	}
}

func TestUnknownPathReturnsNotFound(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")

	if _, err := a.Get("/srv/missing.bin"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("Get missing error = %v, want ErrPathNotFound", err)
	}
	if err := a.SetAppendOnly("/srv/missing.bin", true); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("SetAppendOnly missing error = %v, want ErrPathNotFound", err)
	}
	if err := a.CanRemove("/srv/missing.bin"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("CanRemove missing error = %v, want ErrPathNotFound", err)
	}
}

func TestUnflaggedFileAllowsNormalOps(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/srv/staging.bin", "alice", false, 32)

	if err := a.CanWrite("/srv/staging.bin", 4, 8); err != nil {
		t.Fatalf("CanWrite unflagged failed: %v", err)
	}
	if err := a.CanTruncate("/srv/staging.bin"); err != nil {
		t.Fatalf("CanTruncate unflagged failed: %v", err)
	}
	if err := a.CanRemove("/srv/staging.bin"); err != nil {
		t.Fatalf("CanRemove unflagged failed: %v", err)
	}
}

func TestRenameSameDirKeepsFlags(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)
	if err := a.SetAppendOnly("/data/a.log", true); err != nil {
		t.Fatalf("SetAppendOnly failed: %v", err)
	}

	flags, err := a.Rename("/data/a.log", "/data/b.log")
	if err != nil {
		t.Fatalf("Rename inside directory failed: %v", err)
	}
	if !flags.AppendOnly {
		t.Fatalf("returned flags = %+v, want append-only kept", flags)
	}
	got, err := a.Get("/data/b.log")
	if err != nil {
		t.Fatalf("Get renamed path failed: %v", err)
	}
	if !got.AppendOnly || got.Immutable {
		t.Fatalf("renamed flags = %+v, want append-only only", got)
	}
	if _, err := a.Get("/data/a.log"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("old path lookup error = %v, want ErrPathNotFound", err)
	}
}

func TestCrossDirectoryMoveResetsFlags(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)
	if err := a.SetAppendOnly("/data/a.log", true); err != nil {
		t.Fatalf("SetAppendOnly failed: %v", err)
	}

	flags, err := a.Rename("/data/a.log", "/var/b.log")
	if err != nil {
		t.Fatalf("cross-directory move failed: %v", err)
	}
	if flags.AppendOnly || flags.Immutable {
		t.Fatalf("flags after cross-directory move = %+v, want reset", flags)
	}
	got, err := a.Get("/var/b.log")
	if err != nil {
		t.Fatalf("Get moved path failed: %v", err)
	}
	if got.AppendOnly || got.Immutable {
		t.Fatalf("moved path flags = %+v, want reset", got)
	}
}

func TestEvaluateBatchIsAtomic(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)

	_, err := a.EvaluateBatch([]impl.Op{
		{Kind: impl.OpSetImmutable, Path: "/data/a.log", On: true},
		{Kind: impl.OpSetImmutable, Path: "/data/missing.log", On: true},
	})
	if !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("batch error = %v, want ErrPathNotFound", err)
	}
	flags, err := a.Get("/data/a.log")
	if err != nil {
		t.Fatalf("Get after failed batch failed: %v", err)
	}
	if flags.Immutable {
		t.Fatalf("first batch entry leaked into state: %+v", flags)
	}
}

func TestEvaluateBatchRejectsEmptyAndTooLong(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)

	if _, err := a.EvaluateBatch(nil); !errors.Is(err, impl.ErrBatchEmpty) {
		t.Fatalf("empty batch error = %v, want ErrBatchEmpty", err)
	}
	ops := make([]impl.Op, 0, 5)
	for i := 0; i < 5; i++ {
		ops = append(ops, impl.Op{Kind: impl.OpSetAppendOnly, Path: "/data/a.log", On: i%2 == 0})
	}
	if _, err := a.EvaluateBatch(ops); !errors.Is(err, impl.ErrBatchTooLong) {
		t.Fatalf("oversized batch error = %v, want ErrBatchTooLong", err)
	}
}

func TestEvaluateBatchAppliesValidOps(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)

	report, err := a.EvaluateBatch([]impl.Op{
		{Kind: impl.OpSetAppendOnly, Path: "/data/a.log", On: true},
	})
	if err != nil {
		t.Fatalf("valid batch failed: %v", err)
	}
	if report.Applied != 1 {
		t.Fatalf("applied = %d, want 1", report.Applied)
	}
	flags, err := a.Get("/data/a.log")
	if err != nil {
		t.Fatalf("Get after batch failed: %v", err)
	}
	if !flags.AppendOnly {
		t.Fatalf("flags after batch = %+v, want append-only", flags)
	}
}

func TestAuditTailCapsAndOrdersEntries(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/data/a.log", "alice", false, 40)
	mustRegister(t, a, "/data/b.log", "alice", false, 40)
	mustRegister(t, a, "/data/c.log", "alice", false, 40)

	if err := a.SetImmutable("/data/a.log", true); err != nil {
		t.Fatalf("SetImmutable failed: %v", err)
	}
	if err := a.SetAppendOnly("/data/b.log", true); err != nil {
		t.Fatalf("SetAppendOnly failed: %v", err)
	}
	if err := a.SetImmutable("/data/c.log", true); err != nil {
		t.Fatalf("second SetImmutable failed: %v", err)
	}

	tail := a.AuditTail(2)
	if len(tail) != 2 {
		t.Fatalf("AuditTail(2) length = %d, want 2", len(tail))
	}
	if tail[len(tail)-1].Kind != impl.OpSetImmutable || tail[len(tail)-1].Path != "/data/c.log" {
		t.Fatalf("newest audit entry = %+v, want the last immutable change", tail[len(tail)-1])
	}
	if tail[0].Path != "/data/b.log" {
		t.Fatalf("older audit entry = %+v, want /data/b.log", tail[0])
	}
	all := a.AuditTail(50)
	if len(all) != 3 {
		t.Fatalf("AuditTail(50) length = %d, want 3", len(all))
	}
}

func TestSnapshotRestoreKeepsFlagsAndAudit(t *testing.T) {
	a := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	a.SetCaller("alice")
	mustRegister(t, a, "/etc/anchors.conf", "alice", false, 24)
	if err := a.SetImmutable("/etc/anchors.conf", true); err != nil {
		t.Fatalf("SetImmutable failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	b := impl.NewImmutableAttrArbiter(arbiterLimits(), "root")
	b.SetCaller("alice")
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	flags, err := b.Get("/etc/anchors.conf")
	if err != nil {
		t.Fatalf("Get after Restore failed: %v", err)
	}
	if !flags.Immutable {
		t.Fatalf("restored flags = %+v, want immutable", flags)
	}
	if tail := b.AuditTail(5); len(tail) != 1 {
		t.Fatalf("restored audit length = %d, want 1", len(tail))
	}

	if err := b.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, err := b.Get("/etc/anchors.conf"); err != nil {
		t.Fatalf("corrupt Restore destroyed valid state: %v", err)
	}
}
