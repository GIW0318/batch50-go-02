package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-sys-02"
)

const (
	keySomaxconn  = "net.core.somaxconn"
	keyBacklog    = "kernel.backlog"
	keySwappiness = "vm.swappiness"
)

func newArbiter() *impl.SysctlBaselineArbiter {
	return impl.NewSysctlBaselineArbiter(impl.ArbiterConfig{MaxKeys: 16, MaxProfileKeys: 8})
}

func mustDefine(t *testing.T, a *impl.SysctlBaselineArbiter, key, typ string, min, max int) {
	t.Helper()
	if err := a.Define(key, typ, min, max); err != nil {
		t.Fatalf("define %s: %v", key, err)
	}
}

func mustProfile(t *testing.T, a *impl.SysctlBaselineArbiter, name string, values map[string]string) {
	t.Helper()
	if err := a.LoadProfile(name, values); err != nil {
		t.Fatalf("load profile %s: %v", name, err)
	}
}

func TestDefineRejectsUnknownType(t *testing.T) {
	a := newArbiter()
	if err := a.Define(keySwappiness, "float", 0, 100); !errors.Is(err, impl.ErrBadType) {
		t.Fatalf("want ErrBadType, got %v", err)
	}
}

func TestDefineRejectsInvertedRange(t *testing.T) {
	a := newArbiter()
	if err := a.Define(keySwappiness, "int", 100, 0); !errors.Is(err, impl.ErrBadRange) {
		t.Fatalf("want ErrBadRange, got %v", err)
	}
}

func TestLoadProfileRejectsUnknownKey(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	if err := a.LoadProfile("edge", map[string]string{"net.core.unknown": "1"}); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestLoadProfileRejectsOutOfRangeValue(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySwappiness, "int", 0, 100)
	if err := a.LoadProfile("edge", map[string]string{keySwappiness: "150"}); !errors.Is(err, impl.ErrOutOfRange) {
		t.Fatalf("want ErrOutOfRange, got %v", err)
	}
}

func TestValidateRejectsMissingProfile(t *testing.T) {
	a := newArbiter()
	if err := a.Validate("nope"); !errors.Is(err, impl.ErrNoProfile) {
		t.Fatalf("want ErrNoProfile, got %v", err)
	}
}

func TestDiffReportsIntegerDrift(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100"})
	drift, err := a.Diff("edge", map[string]string{keySomaxconn: "90"})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(drift) != 1 {
		t.Fatalf("want 1 drift, got %d: %+v", len(drift), drift)
	}
	if drift[0].Key != keySomaxconn {
		t.Fatalf("want key %s, got %s", keySomaxconn, drift[0].Key)
	}
	if drift[0].Expected != "100" || drift[0].Actual != "90" {
		t.Fatalf("unexpected drift values: %+v", drift[0])
	}
}

func TestDiffReportsNoDriftForEqualValues(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100"})
	drift, err := a.Diff("edge", map[string]string{keySomaxconn: "100"})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(drift) != 0 {
		t.Fatalf("want no drift, got %+v", drift)
	}
}

func TestPlanPutsDependencyFirst(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustDefine(t, a, keyBacklog, "int", 1, 4096)
	if err := a.Depends(keyBacklog, keySomaxconn); err != nil {
		t.Fatalf("depends: %v", err)
	}
	mustProfile(t, a, "edge", map[string]string{keyBacklog: "2", keySomaxconn: "100"})
	steps, err := a.Plan("edge")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(steps) != 2 {
		t.Fatalf("want 2 steps, got %d: %+v", len(steps), steps)
	}
	if steps[0].Key != keySomaxconn || steps[0].Value != "100" {
		t.Fatalf("unexpected first step: %+v", steps[0])
	}
	if steps[1].Key != keyBacklog || steps[1].Value != "2" {
		t.Fatalf("unexpected second step: %+v", steps[1])
	}
}

func TestPlanRejectsMissingProfile(t *testing.T) {
	a := newArbiter()
	if _, err := a.Plan("nope"); !errors.Is(err, impl.ErrNoProfile) {
		t.Fatalf("want ErrNoProfile, got %v", err)
	}
}

func TestApplyReturnsAppliedKeys(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustDefine(t, a, keyBacklog, "int", 1, 4096)
	if err := a.Depends(keyBacklog, keySomaxconn); err != nil {
		t.Fatalf("depends: %v", err)
	}
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100", keyBacklog: "2"})
	result, err := a.Apply("edge", map[string]string{keySomaxconn: "90", keyBacklog: "2"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.ID == "" {
		t.Fatalf("want non-empty result id")
	}
	if len(result.Applied) != 1 {
		t.Fatalf("want 1 applied key, got %+v", result.Applied)
	}
	if result.Applied[0] != keySomaxconn {
		t.Fatalf("want %s applied, got %s", keySomaxconn, result.Applied[0])
	}
}

func TestApplyFailsOnUnparsableCurrentValue(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100"})
	result, err := a.Apply("edge", map[string]string{keySomaxconn: "oops"})
	if !errors.Is(err, impl.ErrApplyFailed) {
		t.Fatalf("want ErrApplyFailed, got %v", err)
	}
	if result.FailedKey != keySomaxconn {
		t.Fatalf("want failed key %s, got %q", keySomaxconn, result.FailedKey)
	}
	if len(result.Applied) != 0 {
		t.Fatalf("want no applied keys, got %+v", result.Applied)
	}
}

func TestRollbackAppliedResultSucceeds(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100"})
	result, err := a.Apply("edge", map[string]string{keySomaxconn: "90"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := a.Rollback(result.ID); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

func TestRollbackUnknownResultRejected(t *testing.T) {
	a := newArbiter()
	if err := a.Rollback("missing-result"); !errors.Is(err, impl.ErrResultUnknown) {
		t.Fatalf("want ErrResultUnknown, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	mustProfile(t, a, "edge", map[string]string{keySomaxconn: "100"})
	result, err := a.Apply("edge", map[string]string{keySomaxconn: "90"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := len(restored.History()); got != 1 {
		t.Fatalf("want 1 history entry, got %d", got)
	}
	if restored.History()[0].ID != result.ID {
		t.Fatalf("want history id %q, got %q", result.ID, restored.History()[0].ID)
	}
	drift, err := restored.Diff("edge", map[string]string{keySomaxconn: "5"})
	if err != nil {
		t.Fatalf("diff after restore: %v", err)
	}
	if len(drift) != 1 {
		t.Fatalf("want 1 drift after restore, got %+v", drift)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	a := newArbiter()
	mustDefine(t, a, keySomaxconn, "int", 1, 4096)
	if err := a.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if err := a.Validate("edge"); !errors.Is(err, impl.ErrNoProfile) {
		t.Fatalf("want ErrNoProfile after failed restore, got %v", err)
	}
}
