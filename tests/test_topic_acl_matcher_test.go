package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-net-01"
)

func aclConfig() impl.AclConfig {
	return impl.AclConfig{MaxFilterLen: 40, MaxTopicLen: 80, DefaultQuota: 4}
}

func grantRead(t *testing.T, m *impl.TopicAclMatcher, principal string, filters ...string) {
	t.Helper()
	for _, filter := range filters {
		if err := m.Grant(principal, filter, impl.AccessRead); err != nil {
			t.Fatalf("Grant(%q) failed: %v", filter, err)
		}
	}
}

func TestGrantRejectsBlankPrincipalAndFilter(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	if err := m.Grant("   ", "plant/#", impl.AccessRead); !errors.Is(err, impl.ErrBlankPrincipal) {
		t.Fatalf("blank principal error = %v, want ErrBlankPrincipal", err)
	}
	if err := m.Grant("collector-1", "  ", impl.AccessRead); !errors.Is(err, impl.ErrBlankFilter) {
		t.Fatalf("blank filter error = %v, want ErrBlankFilter", err)
	}
	if err := m.Grant("collector-1", "plant/#", impl.Access("audit")); !errors.Is(err, impl.ErrBadAccess) {
		t.Fatalf("unknown access error = %v, want ErrBadAccess", err)
	}
}

func TestGrantRejectsOverlongFilter(t *testing.T) {
	m := impl.NewTopicAclMatcher(impl.AclConfig{MaxFilterLen: 12, MaxTopicLen: 40, DefaultQuota: 2})
	if err := m.Grant("collector-1", "factory/line-one/sensor", impl.AccessRead); !errors.Is(err, impl.ErrFilterTooLong) {
		t.Fatalf("overlong filter error = %v, want ErrFilterTooLong", err)
	}
	if got := m.Grants("collector-1"); len(got) != 0 {
		t.Fatalf("rejected filter left %d grants", len(got))
	}
}

func TestGrantRejectsWildcardMixedIntoLevel(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	filters := []string{"sport/te+am", "+sport/score", "sport/++/score"}
	for _, filter := range filters {
		if err := m.Grant("collector-1", filter, impl.AccessRead); !errors.Is(err, impl.ErrBadFilter) {
			t.Fatalf("filter %q error = %v, want ErrBadFilter", filter, err)
		}
	}
}

func TestGrantsAreSortedAndDetached(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, m, "collector-1", "zeta/1", "alpha/#", "alpha/+", "mid/2")

	got := m.Grants("collector-1")
	want := []string{"alpha/#", "alpha/+", "mid/2", "zeta/1"}
	if len(got) != len(want) {
		t.Fatalf("grant count = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Filter != want[i] {
			t.Fatalf("grant[%d].Filter = %q, want %q", i, got[i].Filter, want[i])
		}
	}
	if got[0].Seq >= got[1].Seq {
		t.Fatalf("grant sequence not increasing: %d then %d", got[0].Seq, got[1].Seq)
	}
	got[0].Filter = "mutated/filter"
	if again := m.Grants("collector-1"); again[0].Filter != "alpha/#" {
		t.Fatalf("returned grants alias internal state, first = %q", again[0].Filter)
	}
}

func TestAuthorizeReadGrantDoesNotGrantWrite(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, m, "collector-1", "plant/+/temp")

	decision, err := m.Authorize("collector-1", "plant/room-a/temp", impl.AccessRead)
	if err != nil {
		t.Fatalf("read authorize failed: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("read authorize denied: %+v", decision)
	}
	if decision.MatchedFilter != "plant/+/temp" {
		t.Fatalf("matched filter = %q, want plant/+/temp", decision.MatchedFilter)
	}

	decision, err = m.Authorize("collector-1", "plant/room-a/temp", impl.AccessWrite)
	if err != nil {
		t.Fatalf("write authorize returned error: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("read grant also allowed write: %+v", decision)
	}
	if decision.Reason == "" {
		t.Fatal("denial carried an empty reason")
	}
}

func TestAuthorizeDeniesTopicOutsideGrants(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, m, "collector-1", "plant/+/temp")

	decision, err := m.Authorize("collector-1", "plant/room-a/humidity", impl.AccessRead)
	if err != nil {
		t.Fatalf("authorize failed: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("unrelated topic allowed: %+v", decision)
	}
	if decision.MatchedFilter != "" {
		t.Fatalf("denied request reported filter %q", decision.MatchedFilter)
	}
	if decision.Reason == "" {
		t.Fatal("denial carried an empty reason")
	}
}

func TestAuthorizeRejectsWildcardTopic(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, m, "collector-1", "plant/#")

	for _, topic := range []string{"plant/+/temp", "plant/room/#"} {
		if _, err := m.Authorize("collector-1", topic, impl.AccessRead); !errors.Is(err, impl.ErrTopicWildcard) {
			t.Fatalf("topic %q error = %v, want ErrTopicWildcard", topic, err)
		}
	}
	if _, err := m.Authorize("collector-1", "", impl.AccessRead); !errors.Is(err, impl.ErrBlankTopic) {
		t.Fatalf("blank topic error = %v, want ErrBlankTopic", err)
	}
}

func TestMatchPlusMatchesExactlyOneLevel(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())

	ok, err := m.Match("sport/+/score", "sport/tennis/score")
	if err != nil {
		t.Fatalf("match returned error: %v", err)
	}
	if !ok {
		t.Fatal("plus did not match a single level")
	}

	ok, err = m.Match("sport/+/score", "sport/tennis/player/score")
	if err != nil {
		t.Fatalf("match returned error: %v", err)
	}
	if ok {
		t.Fatal("plus matched more than one level")
	}
}

func TestMatchHashMatchesRemainingLevels(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())

	ok, err := m.Match("sport/#", "sport/tennis/player")
	if err != nil {
		t.Fatalf("match returned error: %v", err)
	}
	if !ok {
		t.Fatal("hash did not match remaining levels")
	}

	ok, err = m.Match("sport/#", "sport")
	if err != nil {
		t.Fatalf("match returned error: %v", err)
	}
	if !ok {
		t.Fatal("hash did not match zero remaining levels")
	}
}

func TestMatchRejectsMalformedFilters(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	cases := []struct {
		filter string
		want   error
	}{
		{"", impl.ErrBlankFilter},
		{"   ", impl.ErrBlankFilter},
		{"sport/te+am", impl.ErrBadFilter},
	}
	for _, tc := range cases {
		if _, err := m.Match(tc.filter, "sport/tennis/score"); !errors.Is(err, tc.want) {
			t.Fatalf("filter %q error = %v, want %v", tc.filter, err, tc.want)
		}
	}
}

func TestSetQuotaCapsSubscriptions(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	if err := m.SetQuota("collector-1", 2); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}
	if quota, ok := m.Quota("collector-1"); !ok || quota != 2 {
		t.Fatalf("Quota = (%d,%v), want (2,true)", quota, ok)
	}
	grantRead(t, m, "collector-1", "line/a", "line/b")
	if err := m.Grant("collector-1", "line/c", impl.AccessRead); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("third grant error = %v, want ErrQuotaExceeded", err)
	}
	if got := m.Grants("collector-1"); len(got) != 2 {
		t.Fatalf("grant count after quota rejection = %d, want 2", len(got))
	}
	if err := m.SetQuota("collector-1", 0); !errors.Is(err, impl.ErrInvalidQuota) {
		t.Fatalf("zero quota error = %v, want ErrInvalidQuota", err)
	}
	if err := m.SetQuota("  ", 2); !errors.Is(err, impl.ErrBlankPrincipal) {
		t.Fatalf("blank principal quota error = %v, want ErrBlankPrincipal", err)
	}
}

func TestRevokeRejectsUnknownGrant(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, m, "collector-1", "line/a")

	if err := m.Revoke("collector-1", "line/#"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("revoke unknown error = %v, want ErrGrantNotFound", err)
	}
	if got := m.Grants("collector-1"); len(got) != 1 || got[0].Filter != "line/a" {
		t.Fatalf("revoke unknown changed grants: %+v", got)
	}
}

func TestRevokeFreesQuotaSlot(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	if err := m.SetQuota("collector-1", 1); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}
	grantRead(t, m, "collector-1", "line/a")
	if err := m.Grant("collector-1", "line/b", impl.AccessRead); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("second grant error = %v, want ErrQuotaExceeded", err)
	}
	if err := m.Revoke("collector-1", "line/a"); err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if err := m.Grant("collector-1", "line/b", impl.AccessRead); err != nil {
		t.Fatalf("grant after revoke failed: %v", err)
	}
	got := m.Grants("collector-1")
	if len(got) != 1 || got[0].Filter != "line/b" {
		t.Fatalf("grants after revoke = %+v, want only line/b", got)
	}
}

func TestConcurrentGrantRespectsQuota(t *testing.T) {
	m := impl.NewTopicAclMatcher(aclConfig())
	if err := m.SetQuota("collector-hot", 3); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}

	filters := []string{"t/1", "t/2", "t/3", "t/4", "t/5", "t/6", "t/7", "t/8"}
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		accepted  int
		rejected  int
		otherErrs int
	)
	for _, filter := range filters {
		wg.Add(1)
		go func(filter string) {
			defer wg.Done()
			err := m.Grant("collector-hot", filter, impl.AccessRead)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, impl.ErrQuotaExceeded):
				rejected++
			default:
				otherErrs++
			}
		}(filter)
	}
	wg.Wait()

	if otherErrs != 0 {
		t.Fatalf("unexpected grant errors: %d", otherErrs)
	}
	if accepted != 3 || rejected != 5 {
		t.Fatalf("accepted=%d rejected=%d, want accepted=3 rejected=5", accepted, rejected)
	}
	if got := m.Grants("collector-hot"); len(got) != 3 {
		t.Fatalf("grant count = %d, want 3", len(got))
	}
}

func TestSnapshotRestoreAndBadSnapshot(t *testing.T) {
	source := impl.NewTopicAclMatcher(aclConfig())
	grantRead(t, source, "collector-1", "plant/+/temp")
	if err := source.SetQuota("collector-1", 5); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}
	data, err := source.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	target := impl.NewTopicAclMatcher(impl.AclConfig{MaxFilterLen: 8, MaxTopicLen: 8, DefaultQuota: 1})
	if err := target.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	decision, err := target.Authorize("collector-1", "plant/room-b/temp", impl.AccessRead)
	if err != nil || !decision.Allowed {
		t.Fatalf("restored authorization = %+v, err=%v", decision, err)
	}
	if quota, ok := target.Quota("collector-1"); !ok || quota != 5 {
		t.Fatalf("restored quota = (%d,%v), want (5,true)", quota, ok)
	}
	if err := target.Grant("collector-2", "site/north-line/collector", impl.AccessRead); err != nil {
		t.Fatalf("restored config rejected grant: %v", err)
	}

	if err := target.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	decision, err = target.Authorize("collector-1", "plant/room-b/temp", impl.AccessRead)
	if err != nil || !decision.Allowed {
		t.Fatalf("state destroyed by failed restore: %+v err=%v", decision, err)
	}
}
