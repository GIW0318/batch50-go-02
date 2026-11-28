package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-sys-03"
)

const logPath = "/var/log/app/app.log"

var testNow = time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC)

func newFence() *impl.LogRotationFence {
	return impl.NewLogRotationFence(impl.FenceConfig{MaxTargets: 8})
}

func basePolicy() impl.Policy {
	return impl.Policy{MaxBytes: 1024, MaxFiles: 3, Mode: 0640, UID: 1000, GID: 1000}
}

func registered(t *testing.T) *impl.LogRotationFence {
	t.Helper()
	f := newFence()
	if err := f.Register("app", logPath, basePolicy()); err != nil {
		t.Fatalf("register: %v", err)
	}
	return f
}

func mustPlan(t *testing.T, f *impl.LogRotationFence, size int64) impl.RotationPlan {
	t.Helper()
	plan, err := f.Plan("app", size, testNow)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return plan
}

func mustCommit(t *testing.T, f *impl.LogRotationFence, size int64) impl.RotationPlan {
	t.Helper()
	plan := mustPlan(t, f, size)
	if err := f.Commit("app", plan); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return plan
}

func TestRegisterRejectsDuplicateName(t *testing.T) {
	f := newFence()
	if err := f.Register("app", logPath, basePolicy()); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := f.Register("app", "/var/log/app/other.log", basePolicy()); !errors.Is(err, impl.ErrDuplicateTarget) {
		t.Fatalf("want ErrDuplicateTarget, got %v", err)
	}
}

func TestRegisterRejectsPathTraversal(t *testing.T) {
	f := newFence()
	if err := f.Register("app", "../app.log", basePolicy()); !errors.Is(err, impl.ErrBadPath) {
		t.Fatalf("want ErrBadPath, got %v", err)
	}
}

func TestPlanRejectsUnknownTarget(t *testing.T) {
	f := newFence()
	if _, err := f.Plan("nope", 4096, testNow); !errors.Is(err, impl.ErrUnknownTarget) {
		t.Fatalf("want ErrUnknownTarget, got %v", err)
	}
}

func TestPlanRejectsSizeBelowThreshold(t *testing.T) {
	f := registered(t)
	if _, err := f.Plan("app", 512, testNow); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("want ErrNotDue, got %v", err)
	}
}

func TestPlanAssignsNextSequence(t *testing.T) {
	f := registered(t)
	plan := mustPlan(t, f, 2048)
	if plan.Sequence != 1 {
		t.Fatalf("want sequence 1, got %d", plan.Sequence)
	}
	if plan.From != logPath {
		t.Fatalf("want from %s, got %s", logPath, plan.From)
	}
	if plan.To != logPath+".1" {
		t.Fatalf("want to %s.1, got %s", logPath, plan.To)
	}
	if !plan.At.Equal(testNow) {
		t.Fatalf("want plan time %v, got %v", testNow, plan.At)
	}
}

func TestValidateRejectsSymlink(t *testing.T) {
	f := registered(t)
	meta := impl.FileMeta{Path: logPath, IsSymlink: true, Mode: 0640, UID: 1000, GID: 1000}
	if err := f.Validate("app", meta); !errors.Is(err, impl.ErrSymlinkTarget) {
		t.Fatalf("want ErrSymlinkTarget, got %v", err)
	}
}

func TestValidateRejectsReplacedParent(t *testing.T) {
	f := registered(t)
	meta := impl.FileMeta{Path: logPath, ParentChanged: true, Mode: 0640, UID: 1000, GID: 1000}
	if err := f.Validate("app", meta); !errors.Is(err, impl.ErrParentReplaced) {
		t.Fatalf("want ErrParentReplaced, got %v", err)
	}
}

func TestValidateRejectsOwnerMismatch(t *testing.T) {
	f := registered(t)
	meta := impl.FileMeta{Path: logPath, Mode: 0640, UID: 1001, GID: 1000}
	if err := f.Validate("app", meta); !errors.Is(err, impl.ErrOwnerMismatch) {
		t.Fatalf("want ErrOwnerMismatch, got %v", err)
	}
}

func TestValidateAcceptsMatchingMeta(t *testing.T) {
	f := registered(t)
	meta := impl.FileMeta{Path: logPath, Mode: 0640, UID: 1000, GID: 1000}
	if err := f.Validate("app", meta); err != nil {
		t.Fatalf("want accepted meta, got %v", err)
	}
}

func TestCommitRecordsRotatedFile(t *testing.T) {
	f := registered(t)
	plan := mustCommit(t, f, 2048)
	history := f.History("app")
	if len(history) != 1 {
		t.Fatalf("want 1 rotated file, got %v", history)
	}
	if history[0] != plan.To {
		t.Fatalf("want %s in history, got %s", plan.To, history[0])
	}
	if current := f.Current("app"); current != plan.To {
		t.Fatalf("want current %s, got %s", plan.To, current)
	}
}

func TestCommitRejectsStalePlan(t *testing.T) {
	f := registered(t)
	plan := mustPlan(t, f, 2048)
	plan.Sequence = 7
	if err := f.Commit("app", plan); !errors.Is(err, impl.ErrStalePlan) {
		t.Fatalf("want ErrStalePlan, got %v", err)
	}
}

func TestReopenWithoutPendingRejected(t *testing.T) {
	f := registered(t)
	if err := f.Reopen("app"); !errors.Is(err, impl.ErrNoPendingRotation) {
		t.Fatalf("want ErrNoPendingRotation, got %v", err)
	}
}

func TestReopenAfterCommitRestoresCurrent(t *testing.T) {
	f := registered(t)
	mustCommit(t, f, 2048)
	if err := f.Reopen("app"); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if current := f.Current("app"); current != logPath {
		t.Fatalf("want current %s after reopen, got %s", logPath, current)
	}
	if err := f.Reopen("app"); !errors.Is(err, impl.ErrNoPendingRotation) {
		t.Fatalf("want ErrNoPendingRotation on second reopen, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	f := registered(t)
	plan := mustCommit(t, f, 2048)
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newFence()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if current := restored.Current("app"); current != plan.To {
		t.Fatalf("want current %s after restore, got %s", plan.To, current)
	}
	if history := restored.History("app"); len(history) != 1 || history[0] != plan.To {
		t.Fatalf("unexpected restored history: %v", history)
	}
	names := restored.List()
	if len(names) != 1 || names[0] != "app" {
		t.Fatalf("unexpected restored targets: %v", names)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	f := registered(t)
	if err := f.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if names := f.List(); len(names) != 1 {
		t.Fatalf("want registered target preserved, got %v", names)
	}
}
