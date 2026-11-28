package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-sre2-05"
)

var escalationBase = time.Date(2026, 11, 21, 7, 0, 0, 0, time.UTC)

func evaluatorConfig() impl.EvaluatorConfig {
	return impl.EvaluatorConfig{
		MaxPolicies: 4,
		MaxLevels:   3,
		MaxActive:   2,
		MaxSilence:  24 * time.Hour,
	}
}

func criticalPolicy() impl.Policy {
	return impl.Policy{
		ID:       "pol-critical",
		Severity: "critical",
		Labels:   map[string]string{"service": "api"},
		Levels: []impl.Level{
			{Name: "primary", AckTimeout: 5 * time.Minute},
			{Name: "secondary", AckTimeout: 10 * time.Minute},
		},
	}
}

func criticalAlert(id, fingerprint string, at time.Time) impl.Alert {
	return impl.Alert{
		ID:          id,
		Fingerprint: fingerprint,
		Severity:    "critical",
		Labels:      map[string]string{"service": "api"},
		ReportedAt:  at,
	}
}

func mustPutPolicy(t *testing.T, e *impl.EscalationPolicyEvaluator, p impl.Policy) {
	t.Helper()
	if err := e.PutPolicy(p); err != nil {
		t.Fatalf("PutPolicy(%s): %v", p.ID, err)
	}
}

func mustReport(t *testing.T, e *impl.EscalationPolicyEvaluator, a impl.Alert) impl.AlertState {
	t.Helper()
	state, err := e.Report(a)
	if err != nil {
		t.Fatalf("Report(%s): %v", a.ID, err)
	}
	return state
}

func TestPutPolicyStoresLevels(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	policyID, err := evaluator.Route(criticalAlert("alert-1", "fp-1", escalationBase))
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if policyID != "pol-critical" {
		t.Fatalf("policy id = %q, want pol-critical", policyID)
	}
}

func TestPutPolicyEnforcesLevelLimit(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	policy := criticalPolicy()
	policy.Levels = append(policy.Levels, impl.Level{Name: "third", AckTimeout: time.Minute}, impl.Level{Name: "fourth", AckTimeout: time.Minute})
	if err := evaluator.PutPolicy(policy); !errors.Is(err, impl.ErrLevelLimit) {
		t.Fatalf("over-limit levels error = %v, want ErrLevelLimit", err)
	}
}

func TestRouteMatchesSeverityAndLabels(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	policy := criticalPolicy()
	policy.Labels = map[string]string{"service": "api", "region": "cn"}
	mustPutPolicy(t, evaluator, policy)
	alert := criticalAlert("alert-2", "fp-2", escalationBase)
	alert.Labels = map[string]string{"service": "api", "region": "cn", "team": "payments"}
	policyID, err := evaluator.Route(alert)
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if policyID != "pol-critical" {
		t.Fatalf("policy id = %q, want pol-critical", policyID)
	}
}

func TestRouteRejectsNoMatch(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	alert := criticalAlert("alert-3", "fp-3", escalationBase)
	alert.Severity = "warning"
	if _, err := evaluator.Route(alert); !errors.Is(err, impl.ErrNoPolicy) {
		t.Fatalf("no-match Route error = %v, want ErrNoPolicy", err)
	}
}

func TestReportCreatesAlertAtLevelZero(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	state := mustReport(t, evaluator, criticalAlert("alert-4", "fp-4", escalationBase))
	if state.Level != 0 || state.LevelName != "primary" {
		t.Fatalf("state = %+v, want level 0 primary", state)
	}
	if state.ReportCount != 1 || state.PolicyID != "pol-critical" {
		t.Fatalf("state = %+v, want one report on pol-critical", state)
	}
	wantDeadline := escalationBase.Add(5 * time.Minute)
	if !state.LevelDeadline.Equal(wantDeadline) {
		t.Fatalf("deadline = %v, want %v", state.LevelDeadline, wantDeadline)
	}
}

func TestReportDeduplicatesFingerprint(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-5", "fp-5", escalationBase))
	second := mustReport(t, evaluator, criticalAlert("alert-5", "fp-5", escalationBase.Add(time.Minute)))
	if second.ReportCount != 2 {
		t.Fatalf("ReportCount = %d, want 2 after duplicate fingerprint", second.ReportCount)
	}
	if second.Level != 0 {
		t.Fatalf("level = %d, want duplicate report to stay at level 0", second.Level)
	}
	stored, err := evaluator.State("alert-5")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if stored.ReportCount != 2 || stored.PolicyID != "pol-critical" {
		t.Fatalf("stored state = %+v, want count 2 on pol-critical", stored)
	}
}

func TestReportEnforcesActiveLimit(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-6a", "fp-6a", escalationBase))
	mustReport(t, evaluator, criticalAlert("alert-6b", "fp-6b", escalationBase))
	if _, err := evaluator.Report(criticalAlert("alert-6c", "fp-6c", escalationBase)); !errors.Is(err, impl.ErrActiveLimit) {
		t.Fatalf("over-limit Report error = %v, want ErrActiveLimit", err)
	}
}

func TestAcknowledgeStopsEscalation(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-7", "fp-7", escalationBase))
	if err := evaluator.Acknowledge("alert-7", escalationBase.Add(time.Minute)); err != nil {
		t.Fatalf("Acknowledge: %v", err)
	}
	events, err := evaluator.Tick(escalationBase.Add(6 * time.Minute))
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %v, want none after acknowledgement", events)
	}
	state, err := evaluator.State("alert-7")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Level != 0 || !state.Acknowledged {
		t.Fatalf("state = %+v, want acknowledged at level 0", state)
	}
}

func TestResolveStopsEscalation(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-8", "fp-8", escalationBase))
	if err := evaluator.Resolve("alert-8", escalationBase.Add(time.Minute)); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	events, err := evaluator.Tick(escalationBase.Add(6 * time.Minute))
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %v, want none after resolve", events)
	}
	state, err := evaluator.State("alert-8")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if !state.Resolved || state.Level != 0 {
		t.Fatalf("state = %+v, want resolved at level 0", state)
	}
}

func TestTickEscalatesAfterTimeout(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-9", "fp-9", escalationBase))
	events, err := evaluator.Tick(escalationBase.Add(5*time.Minute + time.Second))
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %v, want exactly one escalation", events)
	}
	if events[0].FromLevel != 0 || events[0].ToLevel != 1 || events[0].AlertID != "alert-9" {
		t.Fatalf("event = %+v, want alert-9 from 0 to 1", events[0])
	}
	state, err := evaluator.State("alert-9")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Level != 1 || state.LevelName != "secondary" {
		t.Fatalf("state = %+v, want level 1 secondary", state)
	}
}

func TestTickAtMaxLevelStops(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-10", "fp-10", escalationBase))
	first, err := evaluator.Tick(escalationBase.Add(6 * time.Minute))
	if err != nil {
		t.Fatalf("first Tick: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first events = %v, want one", first)
	}
	second, err := evaluator.Tick(escalationBase.Add(16 * time.Minute))
	if err != nil {
		t.Fatalf("second Tick: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second events = %v, want none at max level", second)
	}
	state, err := evaluator.State("alert-10")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Level != 1 {
		t.Fatalf("level = %d, want 1 at max level", state.Level)
	}
}

func TestTickIsMonotonic(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-11", "fp-11", escalationBase))
	first, err := evaluator.Tick(escalationBase.Add(20 * time.Minute))
	if err != nil {
		t.Fatalf("first Tick: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first events = %v, want one escalation", first)
	}
	before, err := evaluator.State("alert-11")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	second, err := evaluator.Tick(escalationBase.Add(2 * time.Minute))
	if err != nil {
		t.Fatalf("backward Tick: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("backward Tick events = %v, want none", second)
	}
	after, err := evaluator.State("alert-11")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if after.Level != before.Level || !after.LevelDeadline.Equal(before.LevelDeadline) {
		t.Fatalf("state moved backward: before %+v after %+v", before, after)
	}
}

func TestSilenceSuppressesEvents(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-12", "fp-12", escalationBase))
	if err := evaluator.Silence("pol-critical", escalationBase, escalationBase.Add(time.Hour)); err != nil {
		t.Fatalf("Silence: %v", err)
	}
	events, err := evaluator.Tick(escalationBase.Add(6 * time.Minute))
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %v, want none inside silence window", events)
	}
	state, err := evaluator.State("alert-12")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Level != 0 {
		t.Fatalf("level = %d, want 0 inside silence window", state.Level)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	mustReport(t, evaluator, criticalAlert("alert-13", "fp-13", escalationBase))
	if _, err := evaluator.Tick(escalationBase.Add(6 * time.Minute)); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	data, err := evaluator.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	state, err := restored.State("alert-13")
	if err != nil {
		t.Fatalf("State after Restore: %v", err)
	}
	if state.Level != 1 || state.PolicyID != "pol-critical" {
		t.Fatalf("restored state = %+v, want level 1 on pol-critical", state)
	}
	policyID, err := restored.Route(criticalAlert("alert-14", "fp-14", escalationBase))
	if err != nil {
		t.Fatalf("Route after Restore: %v", err)
	}
	if policyID != "pol-critical" {
		t.Fatalf("policy id = %q, want pol-critical", policyID)
	}
}

func TestConcurrentReportSameFingerprint(t *testing.T) {
	evaluator := impl.NewEscalationPolicyEvaluator(evaluatorConfig())
	mustPutPolicy(t, evaluator, criticalPolicy())
	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			_, errs[slot] = evaluator.Report(criticalAlert("alert-15", "fp-15", escalationBase))
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Report error: %v", err)
		}
	}
	state, err := evaluator.State("alert-15")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.ReportCount != workers {
		t.Fatalf("ReportCount = %d, want %d", state.ReportCount, workers)
	}
	if state.Level != 0 {
		t.Fatalf("level = %d, want 0 after duplicate reports", state.Level)
	}
}
