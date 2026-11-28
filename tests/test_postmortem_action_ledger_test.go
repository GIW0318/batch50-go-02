package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-sre2-01"
)

var ledgerBase = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func ledgerConfig() impl.LedgerConfig {
	return impl.LedgerConfig{
		MaxActions:          6,
		MaxDependencies:     3,
		MaxEvidence:         2,
		MaxEscalationLevels: 3,
	}
}

func ledgerItem(source, title, owner string, deadline time.Time) impl.ActionItem {
	return impl.ActionItem{Source: source, Title: title, Owner: owner, Deadline: deadline}
}

func mustRegister(t *testing.T, l *impl.PostmortemActionLedger, item impl.ActionItem) string {
	t.Helper()
	id, err := l.Register(item)
	if err != nil || id == "" {
		t.Fatalf("Register(%q) = %q, %v; want non-empty id and nil error", item.Title, id, err)
	}
	return id
}

func TestRegisterCreatesPendingAction(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	id, err := ledger.Register(ledgerItem("INC-42", "rotate payment certs", "ops-1", ledgerBase.Add(24*time.Hour)))
	if err != nil {
		t.Fatalf("Register valid action: %v", err)
	}
	if id == "" {
		t.Fatal("Register returned an empty action id")
	}
	state, err := ledger.Status(id)
	if err != nil {
		t.Fatalf("Status(%q): %v", id, err)
	}
	if state.State != impl.ActionPending {
		t.Fatalf("state = %q, want %q", state.State, impl.ActionPending)
	}
	if state.Owner != "ops-1" {
		t.Fatalf("owner = %q, want ops-1", state.Owner)
	}
}

func TestRegisterIsIdempotentBySourceAndTitle(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	item := ledgerItem("INC-42", "add disk alert", "sre-2", ledgerBase.Add(48*time.Hour))
	first := mustRegister(t, ledger, item)
	second, err := ledger.Register(item)
	if err != nil {
		t.Fatalf("duplicate Register: %v", err)
	}
	if second != first {
		t.Fatalf("duplicate Register id = %q, want %q", second, first)
	}
}

func TestRegisterRejectsBlankFields(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	if _, err := ledger.Register(ledgerItem("INC-42", "   ", "ops-1", ledgerBase)); !errors.Is(err, impl.ErrInvalidAction) {
		t.Fatalf("blank title error = %v, want ErrInvalidAction", err)
	}
	if _, err := ledger.Register(ledgerItem("  ", "rotate certs", "ops-1", ledgerBase)); !errors.Is(err, impl.ErrInvalidAction) {
		t.Fatalf("blank source error = %v, want ErrInvalidAction", err)
	}
}

func TestRegisterEnforcesActionLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxActions = 1
	ledger := impl.NewPostmortemActionLedger(cfg)
	mustRegister(t, ledger, ledgerItem("INC-1", "first action", "ops-1", ledgerBase))
	if _, err := ledger.Register(ledgerItem("INC-2", "second action", "ops-2", ledgerBase)); !errors.Is(err, impl.ErrActionLimit) {
		t.Fatalf("over-limit Register error = %v, want ErrActionLimit", err)
	}
}

func TestAddDependencyRecordsEdge(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	base := mustRegister(t, ledger, ledgerItem("INC-7", "restore replication", "db-1", ledgerBase))
	next := mustRegister(t, ledger, ledgerItem("INC-7", "verify failover", "db-2", ledgerBase))
	if err := ledger.AddDependency(next, base); err != nil {
		t.Fatalf("AddDependency: %v", err)
	}
	deps, err := ledger.Dependencies(next)
	if err != nil {
		t.Fatalf("Dependencies: %v", err)
	}
	if len(deps) != 1 || deps[0] != base {
		t.Fatalf("dependencies = %v, want [%s]", deps, base)
	}
}

func TestAddDependencyRejectsUnknownTarget(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	id := mustRegister(t, ledger, ledgerItem("INC-9", "collect traces", "sre-3", ledgerBase))
	if err := ledger.AddDependency(id, "act-missing"); !errors.Is(err, impl.ErrDependencyNotFound) {
		t.Fatalf("unknown dependency error = %v, want ErrDependencyNotFound", err)
	}
}

func TestStartRejectsOpenDependency(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	base := mustRegister(t, ledger, ledgerItem("INC-11", "restore cache", "cache-1", ledgerBase))
	next := mustRegister(t, ledger, ledgerItem("INC-11", "warm cache", "cache-2", ledgerBase))
	if err := ledger.AddDependency(next, base); err != nil {
		t.Fatalf("AddDependency: %v", err)
	}
	if err := ledger.Start(next, ledgerBase); !errors.Is(err, impl.ErrDependenciesOpen) {
		t.Fatalf("Start with open dependency error = %v, want ErrDependenciesOpen", err)
	}
	state, err := ledger.Status(next)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.State != impl.ActionPending {
		t.Fatalf("state = %q, want %q", state.State, impl.ActionPending)
	}
}

func TestStartMovesToInProgress(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	id := mustRegister(t, ledger, ledgerItem("INC-12", "renew root CA", "sec-1", ledgerBase.Add(time.Hour)))
	if err := ledger.Start(id, ledgerBase); err != nil {
		t.Fatalf("Start: %v", err)
	}
	state, err := ledger.Status(id)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.State != impl.ActionInProgress {
		t.Fatalf("state = %q, want %q", state.State, impl.ActionInProgress)
	}
}

func TestAttachEvidenceEnforcesLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxEvidence = 1
	ledger := impl.NewPostmortemActionLedger(cfg)
	id := mustRegister(t, ledger, ledgerItem("INC-14", "ship runbook", "sre-1", ledgerBase.Add(time.Hour)))
	if err := ledger.Start(id, ledgerBase); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := ledger.AttachEvidence(id, impl.Evidence{ID: "ev-1", URI: "s3://postmortem/ev-1", At: ledgerBase}); err != nil {
		t.Fatalf("first AttachEvidence: %v", err)
	}
	if err := ledger.AttachEvidence(id, impl.Evidence{ID: "ev-2", URI: "s3://postmortem/ev-2", At: ledgerBase}); !errors.Is(err, impl.ErrEvidenceLimit) {
		t.Fatalf("over-limit evidence error = %v, want ErrEvidenceLimit", err)
	}
}

func TestSubmitForReviewRequiresEvidence(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	id := mustRegister(t, ledger, ledgerItem("INC-15", "close incident", "sre-4", ledgerBase.Add(time.Hour)))
	if err := ledger.Start(id, ledgerBase); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := ledger.SubmitForReview(id); !errors.Is(err, impl.ErrEvidenceRequired) {
		t.Fatalf("SubmitForReview without evidence error = %v, want ErrEvidenceRequired", err)
	}
}

func TestReviewApprovesAndCloses(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	id := mustRegister(t, ledger, ledgerItem("INC-18", "patch alert rule", "sre-2", ledgerBase.Add(time.Hour)))
	if err := ledger.Start(id, ledgerBase); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := ledger.AttachEvidence(id, impl.Evidence{ID: "ev-1", URI: "s3://postmortem/ev-1", At: ledgerBase}); err != nil {
		t.Fatalf("AttachEvidence: %v", err)
	}
	if err := ledger.SubmitForReview(id); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	closedAt := ledgerBase.Add(2 * time.Hour)
	if err := ledger.Review(id, "reviewer-1", true, closedAt); err != nil {
		t.Fatalf("Review approve: %v", err)
	}
	state, err := ledger.Status(id)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.State != impl.ActionClosed {
		t.Fatalf("state = %q, want %q", state.State, impl.ActionClosed)
	}
	if !state.ClosedAt.Equal(closedAt) {
		t.Fatalf("closedAt = %v, want %v", state.ClosedAt, closedAt)
	}
}

func TestOverdueListsOnlyPastDeadline(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	now := ledgerBase.Add(10 * time.Hour)
	past := mustRegister(t, ledger, ledgerItem("INC-20", "expired action", "sre-1", now.Add(-time.Hour)))
	future := mustRegister(t, ledger, ledgerItem("INC-20", "future action", "sre-2", now.Add(2*time.Hour)))
	overdue := ledger.Overdue(now)
	if len(overdue) != 1 || overdue[0] != past {
		t.Fatalf("Overdue = %v, want [%s] (future %s must stay out)", overdue, past, future)
	}
}

func TestEscalateAdvancesOneLevelIdempotently(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	now := ledgerBase.Add(10 * time.Hour)
	id := mustRegister(t, ledger, ledgerItem("INC-22", "overdue mitigation", "sre-2", now.Add(-time.Hour)))
	level, err := ledger.Escalate(id, 1)
	if err != nil || level != 1 {
		t.Fatalf("Escalate step 1 = %d, %v; want 1, nil", level, err)
	}
	level, err = ledger.Escalate(id, 1)
	if err != nil || level != 1 {
		t.Fatalf("repeated Escalate step 1 = %d, %v; want idempotent 1, nil", level, err)
	}
	level, err = ledger.Escalate(id, 2)
	if err != nil || level != 2 {
		t.Fatalf("Escalate step 2 = %d, %v; want 2, nil", level, err)
	}
	state, err := ledger.Status(id)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.EscalationLevel != 2 {
		t.Fatalf("escalation level = %d, want 2", state.EscalationLevel)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	now := ledgerBase.Add(10 * time.Hour)
	id := mustRegister(t, ledger, ledgerItem("INC-25", "restore ledger", "sre-5", now.Add(-time.Hour)))
	if err := ledger.Start(id, ledgerBase); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := ledger.AttachEvidence(id, impl.Evidence{ID: "ev-1", URI: "s3://postmortem/ev-1", At: ledgerBase}); err != nil {
		t.Fatalf("AttachEvidence: %v", err)
	}
	if _, err := ledger.Escalate(id, 1); err != nil {
		t.Fatalf("Escalate: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewPostmortemActionLedger(ledgerConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	state, err := restored.Status(id)
	if err != nil {
		t.Fatalf("Status after Restore: %v", err)
	}
	if state.State != impl.ActionInProgress || state.EvidenceCount != 1 || state.EscalationLevel != 1 {
		t.Fatalf("restored state = %+v, want in_progress with 1 evidence and level 1", state)
	}
}

func TestConcurrentRegisterSameKeySingleID(t *testing.T) {
	ledger := impl.NewPostmortemActionLedger(ledgerConfig())
	item := ledgerItem("INC-30", "dedupe concurrent filing", "sre-6", ledgerBase.Add(6*time.Hour))
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := make([]string, 0, workers)
	errs := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := ledger.Register(item)
			mu.Lock()
			defer mu.Unlock()
			ids = append(ids, id)
			errs = append(errs, err)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Register error: %v", err)
		}
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("concurrent Register ids = %v, want one shared id", ids)
		}
	}
}
