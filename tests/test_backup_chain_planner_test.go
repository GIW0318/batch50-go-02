package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-sre2-02"
)

var plannerBase = time.Date(2026, 11, 24, 2, 0, 0, 0, time.UTC)

func plannerConfig() impl.PlannerConfig {
	return impl.PlannerConfig{
		Retention:          30 * 24 * time.Hour,
		MaxChainDepth:      4,
		MaxBackupsPerChain: 6,
		MaxTotalBytes:      1 << 40,
	}
}

func registerBackup(t *testing.T, p *impl.BackupChainPlanner, id, kind string, at time.Time) {
	t.Helper()
	got, err := p.Register(impl.Backup{ID: id, Kind: kind, CreatedAt: at})
	if err != nil || got != id {
		t.Fatalf("Register(%s) = %q, %v; want %q, nil", id, got, err, id)
	}
}

func completeBackup(t *testing.T, p *impl.BackupChainPlanner, id string, size int64) {
	t.Helper()
	if err := p.Complete(id, size); err != nil {
		t.Fatalf("Complete(%s): %v", id, err)
	}
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestRegisterFullReturnsStableID(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	id, err := planner.Register(impl.Backup{ID: "bk-full-1", Kind: impl.BackupFull, CreatedAt: plannerBase})
	if err != nil {
		t.Fatalf("Register full backup: %v", err)
	}
	if id != "bk-full-1" {
		t.Fatalf("Register id = %q, want bk-full-1", id)
	}
	status, err := planner.Status(id)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Kind != impl.BackupFull || status.Completed {
		t.Fatalf("status = %+v, want full and not completed", status)
	}
}

func TestRegisterDuplicateIsIdempotent(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	backup := impl.Backup{ID: "bk-full-2", Kind: impl.BackupFull, CreatedAt: plannerBase}
	first, err := planner.Register(backup)
	if err != nil {
		t.Fatalf("first Register: %v", err)
	}
	second, err := planner.Register(backup)
	if err != nil {
		t.Fatalf("duplicate Register: %v", err)
	}
	if second != first {
		t.Fatalf("duplicate id = %q, want %q", second, first)
	}
}

func TestRegisterRejectsBlankID(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	if _, err := planner.Register(impl.Backup{ID: "  ", Kind: impl.BackupFull, CreatedAt: plannerBase}); !errors.Is(err, impl.ErrBackupIDRequired) {
		t.Fatalf("blank id error = %v, want ErrBackupIDRequired", err)
	}
}

func TestRegisterRejectsUnknownKind(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	if _, err := planner.Register(impl.Backup{ID: "bk-diff-1", Kind: "differential", CreatedAt: plannerBase}); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidKind", err)
	}
}

func TestLinkParentRequiresCompletedParent(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	registerBackup(t, planner, "bk-full-3", impl.BackupFull, plannerBase)
	registerBackup(t, planner, "bk-inc-3", impl.BackupIncremental, plannerBase.Add(time.Hour))
	if err := planner.LinkParent("bk-inc-3", "bk-full-3"); !errors.Is(err, impl.ErrParentNotCompleted) {
		t.Fatalf("link to pending parent error = %v, want ErrParentNotCompleted", err)
	}
}

func TestLinkParentEnforcesDepthLimit(t *testing.T) {
	cfg := plannerConfig()
	cfg.MaxChainDepth = 2
	planner := impl.NewBackupChainPlanner(cfg)
	registerBackup(t, planner, "bk-full-4", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-4", 10)
	registerBackup(t, planner, "bk-inc-4a", impl.BackupIncremental, plannerBase.Add(time.Hour))
	if err := planner.LinkParent("bk-inc-4a", "bk-full-4"); err != nil {
		t.Fatalf("link first incremental: %v", err)
	}
	completeBackup(t, planner, "bk-inc-4a", 5)
	registerBackup(t, planner, "bk-inc-4b", impl.BackupIncremental, plannerBase.Add(2*time.Hour))
	if err := planner.LinkParent("bk-inc-4b", "bk-inc-4a"); !errors.Is(err, impl.ErrChainDepthLimit) {
		t.Fatalf("depth over-limit error = %v, want ErrChainDepthLimit", err)
	}
}

func TestCompleteRecordsSize(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	registerBackup(t, planner, "bk-full-5", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-5", 1024)
	status, err := planner.Status("bk-full-5")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.Completed || status.SizeBytes != 1024 {
		t.Fatalf("status = %+v, want completed with 1024 bytes", status)
	}
}

func TestCompleteEnforcesTotalBytes(t *testing.T) {
	cfg := plannerConfig()
	cfg.MaxTotalBytes = 100
	planner := impl.NewBackupChainPlanner(cfg)
	registerBackup(t, planner, "bk-full-6a", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-6a", 60)
	registerBackup(t, planner, "bk-full-6b", impl.BackupFull, plannerBase.Add(time.Hour))
	if err := planner.Complete("bk-full-6b", 60); !errors.Is(err, impl.ErrTotalBytesLimit) {
		t.Fatalf("over-byte Complete error = %v, want ErrTotalBytesLimit", err)
	}
}

func TestRecoverableChainOrdered(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	registerBackup(t, planner, "bk-full-7", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-7", 10)
	registerBackup(t, planner, "bk-inc-7a", impl.BackupIncremental, plannerBase.Add(time.Hour))
	if err := planner.LinkParent("bk-inc-7a", "bk-full-7"); err != nil {
		t.Fatalf("link first incremental: %v", err)
	}
	completeBackup(t, planner, "bk-inc-7a", 5)
	registerBackup(t, planner, "bk-inc-7b", impl.BackupIncremental, plannerBase.Add(2*time.Hour))
	if err := planner.LinkParent("bk-inc-7b", "bk-inc-7a"); err != nil {
		t.Fatalf("link second incremental: %v", err)
	}
	completeBackup(t, planner, "bk-inc-7b", 5)
	chain, err := planner.RecoverableChain("bk-inc-7b")
	if err != nil {
		t.Fatalf("RecoverableChain: %v", err)
	}
	want := []string{"bk-full-7", "bk-inc-7a", "bk-inc-7b"}
	if len(chain) != len(want) {
		t.Fatalf("chain = %v, want %v", chain, want)
	}
	for i := range want {
		if chain[i] != want[i] {
			t.Fatalf("chain = %v, want %v", chain, want)
		}
	}
}

func TestPlanRetentionMarksExpiredFull(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	now := plannerBase.Add(24 * time.Hour)
	registerBackup(t, planner, "bk-old-full", impl.BackupFull, now.Add(-100*24*time.Hour))
	completeBackup(t, planner, "bk-old-full", 10)
	registerBackup(t, planner, "bk-new-full", impl.BackupFull, now.Add(-24*time.Hour))
	completeBackup(t, planner, "bk-new-full", 10)
	plan, err := planner.PlanRetention(now)
	if err != nil {
		t.Fatalf("PlanRetention: %v", err)
	}
	if !containsID(plan.Deletable, "bk-old-full") {
		t.Fatalf("deletable = %v, want expired full bk-old-full", plan.Deletable)
	}
	if containsID(plan.Deletable, "bk-new-full") {
		t.Fatalf("deletable = %v, must keep recent full bk-new-full", plan.Deletable)
	}
}

func TestPlanRetentionKeepsRecentChain(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	now := plannerBase.Add(24 * time.Hour)
	registerBackup(t, planner, "bk-recent-full", impl.BackupFull, now.Add(-2*time.Hour))
	completeBackup(t, planner, "bk-recent-full", 10)
	registerBackup(t, planner, "bk-recent-inc", impl.BackupIncremental, now.Add(-time.Hour))
	if err := planner.LinkParent("bk-recent-inc", "bk-recent-full"); err != nil {
		t.Fatalf("LinkParent: %v", err)
	}
	completeBackup(t, planner, "bk-recent-inc", 5)
	plan, err := planner.PlanRetention(now)
	if err != nil {
		t.Fatalf("PlanRetention: %v", err)
	}
	if len(plan.Deletable) != 0 {
		t.Fatalf("deletable = %v, want empty for a fresh chain", plan.Deletable)
	}
}

func TestApplyPlanRejectsStalePlan(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	now := plannerBase.Add(24 * time.Hour)
	registerBackup(t, planner, "bk-stale-old", impl.BackupFull, now.Add(-100*24*time.Hour))
	completeBackup(t, planner, "bk-stale-old", 10)
	plan, err := planner.PlanRetention(now)
	if err != nil {
		t.Fatalf("PlanRetention: %v", err)
	}
	registerBackup(t, planner, "bk-stale-new", impl.BackupFull, now.Add(-time.Hour))
	if _, err := planner.ApplyPlan(plan); !errors.Is(err, impl.ErrStalePlan) {
		t.Fatalf("ApplyPlan after new registration error = %v, want ErrStalePlan", err)
	}
}

func TestDeleteCascadesFullChain(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	registerBackup(t, planner, "bk-full-8", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-8", 10)
	registerBackup(t, planner, "bk-inc-8a", impl.BackupIncremental, plannerBase.Add(time.Hour))
	if err := planner.LinkParent("bk-inc-8a", "bk-full-8"); err != nil {
		t.Fatalf("LinkParent a: %v", err)
	}
	completeBackup(t, planner, "bk-inc-8a", 5)
	registerBackup(t, planner, "bk-inc-8b", impl.BackupIncremental, plannerBase.Add(2*time.Hour))
	if err := planner.LinkParent("bk-inc-8b", "bk-inc-8a"); err != nil {
		t.Fatalf("LinkParent b: %v", err)
	}
	completeBackup(t, planner, "bk-inc-8b", 5)
	deleted, err := planner.Delete("bk-full-8")
	if err != nil {
		t.Fatalf("Delete full: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("deleted = %d, want 3 (full plus two increments)", deleted)
	}
	if _, err := planner.Status("bk-inc-8a"); !errors.Is(err, impl.ErrBackupNotFound) {
		t.Fatalf("Status of cascaded increment error = %v, want ErrBackupNotFound", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	registerBackup(t, planner, "bk-full-9", impl.BackupFull, plannerBase)
	completeBackup(t, planner, "bk-full-9", 10)
	registerBackup(t, planner, "bk-inc-9", impl.BackupIncremental, plannerBase.Add(time.Hour))
	if err := planner.LinkParent("bk-inc-9", "bk-full-9"); err != nil {
		t.Fatalf("LinkParent: %v", err)
	}
	completeBackup(t, planner, "bk-inc-9", 5)
	data, err := planner.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewBackupChainPlanner(plannerConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	status, err := restored.Status("bk-full-9")
	if err != nil {
		t.Fatalf("Status after Restore: %v", err)
	}
	if !status.Completed || status.SizeBytes != 10 {
		t.Fatalf("restored status = %+v, want completed with 10 bytes", status)
	}
	chain, err := restored.RecoverableChain("bk-inc-9")
	if err != nil {
		t.Fatalf("RecoverableChain after Restore: %v", err)
	}
	if len(chain) != 2 || chain[0] != "bk-full-9" || chain[1] != "bk-inc-9" {
		t.Fatalf("chain after Restore = %v, want [bk-full-9 bk-inc-9]", chain)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	planner := impl.NewBackupChainPlanner(plannerConfig())
	if err := planner.Restore([]byte("not-a-planner-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
}
