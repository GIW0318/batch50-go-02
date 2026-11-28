package task

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-cloud-04"
)

var lcNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

func lcLimits() impl.Limits {
	return impl.Limits{
		MaxRules:     8,
		MaxPrefixLen: 16,
		MaxVersions:  4,
	}
}

func newPlanner(t *testing.T) *impl.ObjectLifecyclePlanner {
	t.Helper()
	planner := impl.NewObjectLifecyclePlanner(lcLimits())
	if err := planner.SetClockSkew(2 * time.Minute); err != nil {
		t.Fatalf("SetClockSkew failed: %v", err)
	}
	return planner
}

func mustRule(t *testing.T, planner *impl.ObjectLifecyclePlanner, rule impl.Rule) {
	t.Helper()
	if err := planner.AddRule(rule); err != nil {
		t.Fatalf("AddRule(%+v) failed: %v", rule, err)
	}
}

func TestAddRuleRejectsInvalidRule(t *testing.T) {
	planner := newPlanner(t)

	if err := planner.AddRule(impl.Rule{ID: "  ", Prefix: "logs/", ExpireDays: 1}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank rule id error = %v, want ErrInvalidRule", err)
	}
	if err := planner.AddRule(impl.Rule{ID: "r-empty", Prefix: "logs/"}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("rule without any action error = %v, want ErrInvalidRule", err)
	}
	if err := planner.AddRule(impl.Rule{ID: "r-negative", Prefix: "logs/", ExpireDays: -1}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("negative days error = %v, want ErrInvalidRule", err)
	}
	if err := planner.AddRule(impl.Rule{ID: "r-ok", Prefix: "logs/", ExpireDays: 1}); err != nil {
		t.Fatalf("AddRule valid failed: %v", err)
	}
}

func TestAddRuleRejectsDuplicateID(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "keep-7d", Prefix: "logs/", ExpireDays: 7})

	if err := planner.AddRule(impl.Rule{ID: "keep-7d", Prefix: "archive/", ExpireDays: 30}); !errors.Is(err, impl.ErrDuplicateRule) {
		t.Fatalf("duplicate rule id error = %v, want ErrDuplicateRule", err)
	}
	if got := len(planner.Rules()); got != 1 {
		t.Fatalf("rule count = %d, want 1", got)
	}
}

func TestAddRuleRejectsRuleLimit(t *testing.T) {
	limits := lcLimits()
	limits.MaxRules = 2
	planner := impl.NewObjectLifecyclePlanner(limits)
	if err := planner.SetClockSkew(0); err != nil {
		t.Fatalf("SetClockSkew failed: %v", err)
	}
	mustRule(t, planner, impl.Rule{ID: "r1", Prefix: "logs/", ExpireDays: 1})
	mustRule(t, planner, impl.Rule{ID: "r2", Prefix: "logs/", ExpireDays: 2})

	if err := planner.AddRule(impl.Rule{ID: "r3", Prefix: "logs/", ExpireDays: 3}); !errors.Is(err, impl.ErrRuleLimit) {
		t.Fatalf("rule over limit error = %v, want ErrRuleLimit", err)
	}
}

func TestAddRuleRejectsLongPrefix(t *testing.T) {
	planner := newPlanner(t)
	longPrefix := "logs/" + strings.Repeat("a", 20)

	if err := planner.AddRule(impl.Rule{ID: "r-long", Prefix: longPrefix, ExpireDays: 1}); !errors.Is(err, impl.ErrPrefixTooLong) {
		t.Fatalf("long prefix error = %v, want ErrPrefixTooLong", err)
	}
}

func TestMatchOrdersByPriority(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "r30", Prefix: "logs/", ExpireDays: 30})
	mustRule(t, planner, impl.Rule{ID: "r7", Prefix: "logs/2026/", ExpireDays: 7})
	mustRule(t, planner, impl.Rule{ID: "rcold", Prefix: "logs/", ExpireDays: 3, Tags: map[string]string{"class": "cold"}})

	rules, err := planner.Match("logs/2026/a.log", map[string]string{"class": "cold"})
	if err != nil {
		t.Fatalf("Match failed: %v", err)
	}
	if len(rules) != 3 {
		t.Fatalf("matched rules = %d, want 3", len(rules))
	}
	order := []string{rules[0].ID, rules[1].ID, rules[2].ID}
	if !reflect.DeepEqual(order, []string{"rcold", "r7", "r30"}) {
		t.Fatalf("match order = %v, want [rcold r7 r30]", order)
	}
}

func TestPlanPicksShortestExpiry(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "r30", Prefix: "logs/", ExpireDays: 30})
	mustRule(t, planner, impl.Rule{ID: "r10", Prefix: "logs/2026/", ExpireDays: 10})
	created := lcNow.Add(-24 * time.Hour)

	action, err := planner.Plan("logs/2026/a.log", impl.Meta{Key: "logs/2026/a.log", CreatedAt: created}, lcNow)
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if action.Kind != impl.ActionExpire {
		t.Fatalf("action kind = %q, want %q", action.Kind, impl.ActionExpire)
	}
	if action.RuleID != "r10" {
		t.Fatalf("action rule = %q, want r10", action.RuleID)
	}
	if want := created.AddDate(0, 0, 10); !action.At.Equal(want) {
		t.Fatalf("action time = %v, want %v", action.At, want)
	}
}

func TestPlanKeepsUnmatchedObject(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "r30", Prefix: "logs/", ExpireDays: 30})

	action, err := planner.Plan("metrics/x.prom", impl.Meta{Key: "metrics/x.prom", CreatedAt: lcNow}, lcNow)
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if action.Kind != impl.ActionKeep {
		t.Fatalf("action kind = %q, want %q", action.Kind, impl.ActionKeep)
	}
	if action.RuleID != "" {
		t.Fatalf("action rule = %q, want empty", action.RuleID)
	}
	if action.Reason != impl.ReasonNoRule {
		t.Fatalf("action reason = %q, want %q", action.Reason, impl.ReasonNoRule)
	}
}

func TestPlanDaysFromCreationNotNow(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "r3", Prefix: "logs/", ExpireDays: 3})
	created := lcNow.Add(-120 * time.Hour)

	action, err := planner.Plan("logs/old.log", impl.Meta{Key: "logs/old.log", CreatedAt: created}, lcNow)
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if want := created.AddDate(0, 0, 3); !action.At.Equal(want) {
		t.Fatalf("action time = %v, want creation based %v", action.At, want)
	}
	if action.Kind != impl.ActionExpire {
		t.Fatalf("action kind = %q, want %q", action.Kind, impl.ActionExpire)
	}
}

func TestExpireAtUsesWholeDays(t *testing.T) {
	planner := newPlanner(t)
	created := time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)
	rule := impl.Rule{ID: "r3", Prefix: "logs/", ExpireDays: 3}

	at, err := planner.ExpireAt(rule, impl.Meta{CreatedAt: created})
	if err != nil {
		t.Fatalf("ExpireAt failed: %v", err)
	}
	if want := created.AddDate(0, 0, 3); !at.Equal(want) {
		t.Fatalf("expire time = %v, want %v", at, want)
	}
	if at.Hour() != 10 || at.Minute() != 30 {
		t.Fatalf("expire time %v did not keep the creation clock", at)
	}
}

func TestExpireAtRejectsNonPositiveDays(t *testing.T) {
	planner := newPlanner(t)
	meta := impl.Meta{CreatedAt: lcNow}

	for _, days := range []int{0, -2} {
		rule := impl.Rule{ID: "r", Prefix: "logs/", ExpireDays: days}
		if _, err := planner.ExpireAt(rule, meta); !errors.Is(err, impl.ErrInvalidRule) {
			t.Fatalf("days %d error = %v, want ErrInvalidRule", days, err)
		}
	}
}

func TestValidateRejectsIncompleteRule(t *testing.T) {
	good := newPlanner(t)
	mustRule(t, good, impl.Rule{ID: "ok", Prefix: "logs/", ExpireDays: 30})
	if err := good.Validate(); err != nil {
		t.Fatalf("Validate on complete rules failed: %v", err)
	}

	bad := newPlanner(t)
	mustRule(t, bad, impl.Rule{ID: "no-class", Prefix: "logs/", TransitionDays: 7})
	if err := bad.Validate(); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("Validate on transition rule without storage class error = %v, want ErrInvalidRule", err)
	}
}

func TestNoncurrentPlanOrdersActions(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "nc", Prefix: "logs/", NoncurrentDays: 2})
	base := lcNow.Add(-72 * time.Hour)
	versions := []impl.Version{
		{ID: "v-old", CreatedAt: base, BecameNoncurrentAt: base},
		{ID: "v-new", CreatedAt: base.Add(24 * time.Hour), BecameNoncurrentAt: base.Add(24 * time.Hour)},
	}

	actions, err := planner.NoncurrentPlan("logs/a.log", versions, lcNow)
	if err != nil {
		t.Fatalf("NoncurrentPlan failed: %v", err)
	}
	if len(actions) != 2 {
		t.Fatalf("actions = %d, want 2", len(actions))
	}
	if !actions[0].At.Before(actions[1].At) {
		t.Fatalf("actions are not ordered by time: %v then %v", actions[0].At, actions[1].At)
	}
	if actions[0].Kind != impl.ActionExpire || actions[0].RuleID != "nc" {
		t.Fatalf("first action = %+v, want expire from rule nc", actions[0])
	}
}

func TestNoncurrentPlanEnforcesVersionLimit(t *testing.T) {
	limits := lcLimits()
	limits.MaxVersions = 2
	planner := impl.NewObjectLifecyclePlanner(limits)
	if err := planner.SetClockSkew(0); err != nil {
		t.Fatalf("SetClockSkew failed: %v", err)
	}
	mustRule(t, planner, impl.Rule{ID: "nc", Prefix: "logs/", NoncurrentDays: 1})
	versions := []impl.Version{
		{ID: "v1", BecameNoncurrentAt: lcNow.Add(-48 * time.Hour)},
		{ID: "v2", BecameNoncurrentAt: lcNow.Add(-36 * time.Hour)},
		{ID: "v3", BecameNoncurrentAt: lcNow.Add(-24 * time.Hour)},
	}

	if _, err := planner.NoncurrentPlan("logs/a.log", versions, lcNow); !errors.Is(err, impl.ErrVersionLimit) {
		t.Fatalf("version over limit error = %v, want ErrVersionLimit", err)
	}
}

func TestAbortMultipartReturnsExpiredUploads(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "mp", Prefix: "uploads/", AbortMultipartDays: 3})
	uploads := []impl.Upload{
		{ID: "u-new", InitiatedAt: lcNow.Add(-24 * time.Hour)},
		{ID: "u-old", InitiatedAt: lcNow.Add(-96 * time.Hour)},
		{ID: "u-old2", InitiatedAt: lcNow.Add(-120 * time.Hour)},
	}

	got := planner.AbortMultipart("uploads/a.bin", uploads, lcNow)
	if !reflect.DeepEqual(got, []string{"u-old", "u-old2"}) {
		t.Fatalf("expired uploads = %v, want [u-old u-old2]", got)
	}
}

func TestSnapshotRestorePreservesRules(t *testing.T) {
	planner := newPlanner(t)
	mustRule(t, planner, impl.Rule{ID: "r30", Prefix: "logs/", ExpireDays: 30})
	mustRule(t, planner, impl.Rule{ID: "rcold", Prefix: "logs/", ExpireDays: 3, Tags: map[string]string{"class": "cold"}})

	blob, err := planner.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(blob) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewObjectLifecyclePlanner(lcLimits())
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := len(restored.Rules()); got != 2 {
		t.Fatalf("restored rules = %d, want 2", got)
	}
	action, err := restored.Plan("logs/a.log", impl.Meta{Key: "logs/a.log", CreatedAt: lcNow.Add(-31 * 24 * time.Hour)}, lcNow)
	if err != nil {
		t.Fatalf("Plan after restore failed: %v", err)
	}
	if action.Kind != impl.ActionExpire || action.RuleID != "r30" {
		t.Fatalf("action after restore = %+v, want expire from rule r30", action)
	}

	if err := restored.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := len(restored.Rules()); got != 2 {
		t.Fatalf("rules after corrupt restore = %d, want 2", got)
	}
}
