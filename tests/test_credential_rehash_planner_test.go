package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth-05"
)

var rehashBase = time.Date(2026, 11, 26, 7, 45, 0, 0, time.UTC)

func rehashConfig() impl.PlannerConfig {
	return impl.PlannerConfig{
		MaxMigrationsPerWindow: 2,
		Window:                 time.Hour,
		MaxOpenTickets:         1,
	}
}

func rehashPolicies() [3]impl.Params {
	return [3]impl.Params{
		{Iterations: 1000, MemoryKiB: 4096},
		{Iterations: 2000, MemoryKiB: 8192},
		{Iterations: 3000, MemoryKiB: 16384},
	}
}

func rehashFixture(t *testing.T) *impl.CredentialRehashPlanner {
	t.Helper()
	p := impl.NewCredentialRehashPlanner(rehashConfig())
	p.SetNow(rehashBase)
	policies := rehashPolicies()
	for i, params := range policies {
		if err := p.RegisterPolicy(i+1, params); err != nil {
			t.Fatalf("RegisterPolicy(%d) failed: %v", i+1, err)
		}
	}
	if err := p.Enroll("user-a", "fp-1", 1); err != nil {
		t.Fatalf("Enroll(user-a) failed: %v", err)
	}
	return p
}

func TestRegisterPolicyRejectsNonPositiveVersion(t *testing.T) {
	p := impl.NewCredentialRehashPlanner(rehashConfig())
	p.SetNow(rehashBase)
	params := impl.Params{Iterations: 1000, MemoryKiB: 4096}

	if err := p.RegisterPolicy(0, params); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("zero version error = %v, want ErrInvalidVersion", err)
	}
	if err := p.RegisterPolicy(-3, params); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("negative version error = %v, want ErrInvalidVersion", err)
	}
}

func TestRegisterPolicyRejectsDuplicateVersion(t *testing.T) {
	p := rehashFixture(t)

	err := p.RegisterPolicy(3, impl.Params{Iterations: 9000, MemoryKiB: 65536})
	if !errors.Is(err, impl.ErrPolicyExists) {
		t.Fatalf("duplicate version error = %v, want ErrPolicyExists", err)
	}
}

func TestRegisterPolicyRejectsVersionRegression(t *testing.T) {
	p := impl.NewCredentialRehashPlanner(rehashConfig())
	p.SetNow(rehashBase)

	if err := p.RegisterPolicy(2, impl.Params{Iterations: 2000, MemoryKiB: 8192}); err != nil {
		t.Fatalf("RegisterPolicy(2) failed: %v", err)
	}
	err := p.RegisterPolicy(1, impl.Params{Iterations: 1000, MemoryKiB: 4096})
	if !errors.Is(err, impl.ErrVersionRegression) {
		t.Fatalf("regressed version error = %v, want ErrVersionRegression", err)
	}
}

func TestRegisterPolicyRejectsWeakerParams(t *testing.T) {
	p := impl.NewCredentialRehashPlanner(rehashConfig())
	p.SetNow(rehashBase)

	if err := p.RegisterPolicy(1, impl.Params{Iterations: 1000, MemoryKiB: 4096}); err != nil {
		t.Fatalf("RegisterPolicy(1) failed: %v", err)
	}
	err := p.RegisterPolicy(2, impl.Params{Iterations: 900, MemoryKiB: 8192})
	if !errors.Is(err, impl.ErrPolicyWeaker) {
		t.Fatalf("weaker params error = %v, want ErrPolicyWeaker", err)
	}
}

func TestCurrentVersionTracksHighest(t *testing.T) {
	p := rehashFixture(t)

	if got := p.CurrentVersion(); got != 3 {
		t.Fatalf("CurrentVersion = %d, want 3", got)
	}
}

func TestEnrollRejectsUnknownVersion(t *testing.T) {
	p := rehashFixture(t)

	if err := p.Enroll("user-z", "fp-z", 9); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("unknown version error = %v, want ErrUnknownVersion", err)
	}
}

func TestEnrollRejectsBlankFingerprint(t *testing.T) {
	p := rehashFixture(t)

	if err := p.Enroll("user-z", "   ", 1); !errors.Is(err, impl.ErrInvalidFingerprint) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidFingerprint", err)
	}
}

func TestEnrollStoresCredential(t *testing.T) {
	p := rehashFixture(t)

	cred, ok := p.Credential("user-a")
	if !ok {
		t.Fatalf("Credential(user-a) not found")
	}
	if cred.UserID != "user-a" || cred.Fingerprint != "fp-1" || cred.Version != 1 {
		t.Fatalf("stored credential = %+v", cred)
	}
	if !cred.UpdatedAt.Equal(rehashBase) {
		t.Fatalf("credential updated at = %v, want %v", cred.UpdatedAt, rehashBase)
	}
}

func TestPlanReportsUpgradeForOlderCredential(t *testing.T) {
	p := rehashFixture(t)

	plan, err := p.Plan("user-a")
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if !plan.Needed || plan.Queued {
		t.Fatalf("plan = %+v, want needed and not queued", plan)
	}
	if plan.FromVersion != 1 || plan.ToVersion != 3 {
		t.Fatalf("plan versions = %d->%d, want 1->3", plan.FromVersion, plan.ToVersion)
	}
}

func TestBeginRehashCreatesTicket(t *testing.T) {
	p := rehashFixture(t)

	ticket, err := p.BeginRehash("user-a")
	if err != nil {
		t.Fatalf("BeginRehash failed: %v", err)
	}
	if ticket.ID == "" || ticket.UserID != "user-a" {
		t.Fatalf("ticket identity = %+v", ticket)
	}
	if ticket.State != impl.TicketOpen || ticket.FromVersion != 1 || ticket.ToVersion != 3 {
		t.Fatalf("ticket = %+v, want open 1->3", ticket)
	}
	if !ticket.OpenedAt.Equal(rehashBase) {
		t.Fatalf("ticket opened at = %v, want %v", ticket.OpenedAt, rehashBase)
	}
}

func TestBeginRehashRejectsSecondInflight(t *testing.T) {
	p := rehashFixture(t)
	if _, err := p.BeginRehash("user-a"); err != nil {
		t.Fatalf("first BeginRehash failed: %v", err)
	}

	if _, err := p.BeginRehash("user-a"); !errors.Is(err, impl.ErrConcurrentRehash) {
		t.Fatalf("second BeginRehash error = %v, want ErrConcurrentRehash", err)
	}
}

func TestCommitRehashAdvancesCredential(t *testing.T) {
	p := rehashFixture(t)
	ticket, err := p.BeginRehash("user-a")
	if err != nil {
		t.Fatalf("BeginRehash failed: %v", err)
	}

	if err := p.CommitRehash(ticket.ID, "fp-2", 3); err != nil {
		t.Fatalf("CommitRehash failed: %v", err)
	}
	cred, ok := p.Credential("user-a")
	if !ok || cred.Version != 3 || cred.Fingerprint != "fp-2" {
		t.Fatalf("credential after commit = %+v ok=%v", cred, ok)
	}
	budget, err := p.Budget("user-a")
	if err != nil {
		t.Fatalf("Budget failed: %v", err)
	}
	if budget.Used != 1 || budget.Remaining != 1 {
		t.Fatalf("budget = %+v, want used 1 remaining 1", budget)
	}
}

func TestCommitRehashRejectsClosedTicket(t *testing.T) {
	p := rehashFixture(t)
	ticket, err := p.BeginRehash("user-a")
	if err != nil {
		t.Fatalf("BeginRehash failed: %v", err)
	}
	if err := p.CommitRehash(ticket.ID, "fp-2", 3); err != nil {
		t.Fatalf("first CommitRehash failed: %v", err)
	}

	if err := p.CommitRehash(ticket.ID, "fp-3", 3); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("second CommitRehash error = %v, want ErrTicketClosed", err)
	}
}

func TestAbortRehashKeepsOldCredential(t *testing.T) {
	p := rehashFixture(t)
	ticket, err := p.BeginRehash("user-a")
	if err != nil {
		t.Fatalf("BeginRehash failed: %v", err)
	}

	if err := p.AbortRehash(ticket.ID); err != nil {
		t.Fatalf("AbortRehash failed: %v", err)
	}
	stored, ok := p.TicketState(ticket.ID)
	if !ok || stored.State != impl.TicketAborted {
		t.Fatalf("ticket after abort = %+v ok=%v", stored, ok)
	}
	cred, ok := p.Credential("user-a")
	if !ok || cred.Version != 1 || cred.Fingerprint != "fp-1" {
		t.Fatalf("credential after abort = %+v ok=%v, want unchanged", cred, ok)
	}
	budget, err := p.Budget("user-a")
	if err != nil {
		t.Fatalf("Budget failed: %v", err)
	}
	if budget.Used != 0 {
		t.Fatalf("budget used = %d, want 0 after abort", budget.Used)
	}
}

func TestSnapshotRestorePreservesCredentialAndBudget(t *testing.T) {
	p := rehashFixture(t)
	ticket, err := p.BeginRehash("user-a")
	if err != nil {
		t.Fatalf("BeginRehash failed: %v", err)
	}
	if err := p.CommitRehash(ticket.ID, "fp-2", 3); err != nil {
		t.Fatalf("CommitRehash failed: %v", err)
	}

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCredentialRehashPlanner(rehashConfig())
	restored.SetNow(rehashBase)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.CurrentVersion(); got != 3 {
		t.Fatalf("restored CurrentVersion = %d, want 3", got)
	}
	cred, ok := restored.Credential("user-a")
	if !ok || cred.Version != 3 || cred.Fingerprint != "fp-2" {
		t.Fatalf("restored credential = %+v ok=%v", cred, ok)
	}
	budget, err := restored.Budget("user-a")
	if err != nil || budget.Used != 1 {
		t.Fatalf("restored budget = %+v err=%v, want used 1", budget, err)
	}
}
