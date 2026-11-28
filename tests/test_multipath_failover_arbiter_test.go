package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-sys-virt-05"
)

var mpClock = time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)

func mpPolicy() impl.Policy {
	return impl.Policy{
		MaxInFlight:   4,
		MaxRetries:    2,
		FailbackDelay: 10 * time.Second,
		MaxPaths:      8,
	}
}

func mpFixture(t *testing.T) *impl.MultipathFailoverArbiter {
	t.Helper()
	m := impl.NewMultipathFailoverArbiter(mpPolicy())
	if err := m.SetNow(mpClock); err != nil {
		t.Fatalf("SetNow failed: %v", err)
	}
	for _, p := range []struct {
		id    string
		group string
		prio  int
	}{
		{"p-a1", "grp-a", 20},
		{"p-a2", "grp-a", 10},
		{"p-b1", "grp-b", 5},
	} {
		if err := m.AddPath(p.id, p.group, p.prio); err != nil {
			t.Fatalf("AddPath(%s) failed: %v", p.id, err)
		}
	}
	return m
}

func TestAddPathRejectsInvalidInput(t *testing.T) {
	m := impl.NewMultipathFailoverArbiter(mpPolicy())

	if err := m.AddPath("", "grp-a", 1); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("blank id error = %v, want ErrInvalidPath", err)
	}
	if err := m.AddPath("p-a1", "  ", 1); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("blank group error = %v, want ErrInvalidPath", err)
	}
	if err := m.AddPath("p-a1", "grp-a", -1); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("negative priority error = %v, want ErrInvalidPriority", err)
	}
	if err := m.AddPath("p-a1", "grp-a", 1); err != nil {
		t.Fatalf("valid AddPath failed: %v", err)
	}
	if err := m.AddPath("p-a1", "grp-a", 1); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate path error = %v, want ErrPathExists", err)
	}

	capped := impl.Policy{MaxInFlight: 4, MaxRetries: 2, FailbackDelay: time.Second, MaxPaths: 2}
	limited := impl.NewMultipathFailoverArbiter(capped)
	if err := limited.AddPath("p1", "g1", 1); err != nil {
		t.Fatalf("AddPath p1 failed: %v", err)
	}
	if err := limited.AddPath("p2", "g2", 1); err != nil {
		t.Fatalf("AddPath p2 failed: %v", err)
	}
	if err := limited.AddPath("p3", "g3", 1); !errors.Is(err, impl.ErrPathLimit) {
		t.Fatalf("path limit error = %v, want ErrPathLimit", err)
	}
}

func TestActivePathSelectionRoutesSubmit(t *testing.T) {
	m := mpFixture(t)

	stats := m.Stats()
	if stats.Paths != 3 || stats.ActiveGroup != "grp-a" || stats.ActivePath != "p-a1" {
		t.Fatalf("stats = %+v, want grp-a/p-a1 active with three paths", stats)
	}
	path, err := m.Submit("io-1", 0, 4096)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if path.ID != "p-a1" || path.Group != "grp-a" {
		t.Fatalf("submitted path = %+v, want p-a1 in grp-a", path)
	}
}

func TestSubmitValidatesIOAndRejectsDuplicate(t *testing.T) {
	m := mpFixture(t)

	if _, err := m.Submit(" ", 0, 4096); !errors.Is(err, impl.ErrBadIO) {
		t.Fatalf("blank io id error = %v, want ErrBadIO", err)
	}
	if _, err := m.Submit("io-neg", -1, 4096); !errors.Is(err, impl.ErrBadIO) {
		t.Fatalf("negative lba error = %v, want ErrBadIO", err)
	}
	if _, err := m.Submit("io-zero", 0, 0); !errors.Is(err, impl.ErrBadIO) {
		t.Fatalf("zero length error = %v, want ErrBadIO", err)
	}
	if _, err := m.Submit("io-1", 0, 4096); err != nil {
		t.Fatalf("valid Submit failed: %v", err)
	}
	if _, err := m.Submit("io-1", 0, 4096); !errors.Is(err, impl.ErrDuplicateIO) {
		t.Fatalf("duplicate submit error = %v, want ErrDuplicateIO", err)
	}
}

func TestSubmitEnforcesInFlightLimit(t *testing.T) {
	policy := mpPolicy()
	policy.MaxInFlight = 2
	m := impl.NewMultipathFailoverArbiter(policy)
	if err := m.AddPath("p-a1", "grp-a", 20); err != nil {
		t.Fatalf("AddPath failed: %v", err)
	}

	for _, id := range []string{"io-1", "io-2"} {
		if _, err := m.Submit(id, 0, 512); err != nil {
			t.Fatalf("Submit %s failed: %v", id, err)
		}
	}
	if _, err := m.Submit("io-3", 0, 512); !errors.Is(err, impl.ErrInFlightLimit) {
		t.Fatalf("third submit error = %v, want ErrInFlightLimit", err)
	}
}

func TestCompleteSuccessRemovesIO(t *testing.T) {
	m := mpFixture(t)
	if _, err := m.Submit("io-1", 0, 4096); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}

	if err := m.Complete("io-1", true); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if got := m.InFlight(); len(got) != 0 {
		t.Fatalf("in flight after completion = %v, want empty", got)
	}
	if completed := m.Stats().Completed; completed != 1 {
		t.Fatalf("completed count = %d, want 1", completed)
	}
	if err := m.Complete("io-1", true); !errors.Is(err, impl.ErrIOCompleted) {
		t.Fatalf("duplicate completion error = %v, want ErrIOCompleted", err)
	}
	if err := m.Complete("ghost", true); !errors.Is(err, impl.ErrUnknownIO) {
		t.Fatalf("unknown io error = %v, want ErrUnknownIO", err)
	}
}

func TestCompleteFailureRequeuesToPeer(t *testing.T) {
	m := mpFixture(t)
	path, err := m.Submit("io-1", 1024, 4096)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if path.ID != "p-a1" {
		t.Fatalf("initial path = %s, want p-a1", path.ID)
	}

	if err := m.Complete("io-1", false); err != nil {
		t.Fatalf("failed Complete should requeue, got %v", err)
	}
	pending := m.InFlight()
	if len(pending) != 1 {
		t.Fatalf("in flight after requeue = %v, want one entry", pending)
	}
	if pending[0].PathID != "p-a2" || pending[0].Attempts != 2 {
		t.Fatalf("requeued io = %+v, want p-a2 on attempt 2", pending[0])
	}
	if retries := m.Stats().Retries; retries != 1 {
		t.Fatalf("retry count = %d, want 1", retries)
	}
}

func TestRetryLimitFailsIO(t *testing.T) {
	policy := mpPolicy()
	policy.MaxRetries = 1
	m := impl.NewMultipathFailoverArbiter(policy)
	if err := m.AddPath("p-a1", "grp-a", 20); err != nil {
		t.Fatalf("AddPath p-a1 failed: %v", err)
	}
	if err := m.AddPath("p-a2", "grp-a", 10); err != nil {
		t.Fatalf("AddPath p-a2 failed: %v", err)
	}
	if _, err := m.Submit("io-1", 0, 4096); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}

	if err := m.Complete("io-1", false); err != nil {
		t.Fatalf("first failure should requeue, got %v", err)
	}
	if err := m.Complete("io-1", false); !errors.Is(err, impl.ErrRetryExhausted) {
		t.Fatalf("exhausted retry error = %v, want ErrRetryExhausted", err)
	}
	if got := m.Stats().Failed; got != 1 {
		t.Fatalf("failed io count = %d, want 1", got)
	}
	if got := m.InFlight(); len(got) != 0 {
		t.Fatalf("in flight after exhaustion = %v, want empty", got)
	}
}

func TestFailPathSwitchesGroup(t *testing.T) {
	m := mpFixture(t)

	if err := m.Fail("p-a1", "cable pulled"); err != nil {
		t.Fatalf("Fail p-a1 failed: %v", err)
	}
	if stats := m.Stats(); stats.ActivePath != "p-a2" || stats.ActiveGroup != "grp-a" {
		t.Fatalf("stats after first fail = %+v, want p-a2 still in grp-a", stats)
	}
	if err := m.Fail("p-a2", "switch reset"); err != nil {
		t.Fatalf("Fail p-a2 failed: %v", err)
	}
	stats := m.Stats()
	if stats.ActiveGroup != "grp-b" || stats.ActivePath != "p-b1" || stats.GroupSwitches != 1 {
		t.Fatalf("stats after group exhaustion = %+v, want grp-b/p-b1 and one switch", stats)
	}
	if err := m.Fail("p-a1", "again"); err != nil {
		t.Fatalf("repeated Fail on failed path should be idempotent, got %v", err)
	}
	if err := m.Fail("ghost", "missing"); !errors.Is(err, impl.ErrUnknownPath) {
		t.Fatalf("unknown path error = %v, want ErrUnknownPath", err)
	}
}

func TestReinstateRequiresFailedPath(t *testing.T) {
	m := mpFixture(t)

	if err := m.Reinstate("p-a1"); !errors.Is(err, impl.ErrPathHealthy) {
		t.Fatalf("reinstate healthy path error = %v, want ErrPathHealthy", err)
	}
	if err := m.Fail("p-a2", "link down"); err != nil {
		t.Fatalf("Fail failed: %v", err)
	}
	if err := m.Reinstate("p-a2"); err != nil {
		t.Fatalf("Reinstate failed path failed: %v", err)
	}
	if err := m.Probe("p-a2", mpClock); err != nil {
		t.Fatalf("probe on reinstated path failed: %v", err)
	}
	if err := m.Reinstate("ghost"); !errors.Is(err, impl.ErrUnknownPath) {
		t.Fatalf("reinstate unknown path error = %v, want ErrUnknownPath", err)
	}
}

func TestProbeOnlyAcceptsProbingPath(t *testing.T) {
	m := mpFixture(t)

	if err := m.Probe("p-a1", mpClock); !errors.Is(err, impl.ErrNotProbing) {
		t.Fatalf("probe healthy path error = %v, want ErrNotProbing", err)
	}
	if err := m.Fail("p-a2", "flap"); err != nil {
		t.Fatalf("Fail failed: %v", err)
	}
	if err := m.Reinstate("p-a2"); err != nil {
		t.Fatalf("Reinstate failed: %v", err)
	}
	if err := m.Probe("p-a2", mpClock); err != nil {
		t.Fatalf("probe reinstated path failed: %v", err)
	}
	if err := m.Probe("ghost", mpClock); !errors.Is(err, impl.ErrUnknownPath) {
		t.Fatalf("probe unknown path error = %v, want ErrUnknownPath", err)
	}
}

func TestFailoverReturnsBestHealthyPath(t *testing.T) {
	m := mpFixture(t)

	best, err := m.Failover(mpClock)
	if err != nil {
		t.Fatalf("Failover failed: %v", err)
	}
	if best.ID != "p-a1" {
		t.Fatalf("failover path = %s, want p-a1", best.ID)
	}
	if err := m.Fail("p-a1", "down"); err != nil {
		t.Fatalf("Fail p-a1 failed: %v", err)
	}
	if err := m.Fail("p-a2", "down"); err != nil {
		t.Fatalf("Fail p-a2 failed: %v", err)
	}
	backup, err := m.Failover(mpClock)
	if err != nil {
		t.Fatalf("Failover to backup failed: %v", err)
	}
	if backup.ID != "p-b1" || m.Stats().ActiveGroup != "grp-b" {
		t.Fatalf("backup path = %+v, want p-b1 in grp-b", backup)
	}
	if m.Stats().Failovers < 1 {
		t.Fatal("failover count was not incremented")
	}
}

func TestFailoverAfterFailbackDelay(t *testing.T) {
	m := mpFixture(t)
	for _, id := range []string{"p-a1", "p-a2", "p-b1"} {
		if err := m.Fail(id, "fabric down"); err != nil {
			t.Fatalf("Fail(%s) failed: %v", id, err)
		}
	}
	if _, err := m.Failover(mpClock); !errors.Is(err, impl.ErrNoPath) {
		t.Fatalf("Failover without healthy path error = %v, want ErrNoPath", err)
	}

	if err := m.Reinstate("p-b1"); err != nil {
		t.Fatalf("Reinstate failed: %v", err)
	}
	if err := m.Probe("p-b1", mpClock); err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	path, err := m.Failover(mpClock.Add(11 * time.Second))
	if err != nil {
		t.Fatalf("Failover after failback delay failed: %v", err)
	}
	if path.ID != "p-b1" || m.Stats().ActivePath != "p-b1" {
		t.Fatalf("restored path = %+v, want p-b1 active", path)
	}
}

func TestInFlightSortedAndStatsCounts(t *testing.T) {
	m := mpFixture(t)
	for _, id := range []string{"io-3", "io-1", "io-2"} {
		if _, err := m.Submit(id, 0, 4096); err != nil {
			t.Fatalf("Submit %s failed: %v", id, err)
		}
	}

	pending := m.InFlight()
	if len(pending) != 3 {
		t.Fatalf("in flight count = %d, want 3", len(pending))
	}
	want := []string{"io-1", "io-2", "io-3"}
	for i, id := range want {
		if pending[i].ID != id {
			t.Fatalf("in flight %d = %s, want %s (full %+v)", i, pending[i].ID, id, pending)
		}
	}
	stats := m.Stats()
	if stats.InFlight != 3 || stats.Paths != 3 {
		t.Fatalf("stats = %+v, want three in flight over three paths", stats)
	}
}

func TestSetPolicyRejectsInvalidPolicy(t *testing.T) {
	m := impl.NewMultipathFailoverArbiter(mpPolicy())

	cases := []struct {
		name  string
		patch func(*impl.Policy)
	}{
		{"zero in flight", func(p *impl.Policy) { p.MaxInFlight = 0 }},
		{"negative retries", func(p *impl.Policy) { p.MaxRetries = -1 }},
		{"zero failback", func(p *impl.Policy) { p.FailbackDelay = 0 }},
		{"zero path cap", func(p *impl.Policy) { p.MaxPaths = 0 }},
	}
	for _, tc := range cases {
		bad := mpPolicy()
		tc.patch(&bad)
		if err := m.SetPolicy(bad); !errors.Is(err, impl.ErrBadPolicy) {
			t.Fatalf("%s policy error = %v, want ErrBadPolicy", tc.name, err)
		}
	}
	if err := m.SetPolicy(mpPolicy()); err != nil {
		t.Fatalf("valid SetPolicy failed: %v", err)
	}
}

func TestSnapshotRestoreKeepsPathsAndIOs(t *testing.T) {
	m := mpFixture(t)
	if _, err := m.Submit("io-1", 8192, 2048); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewMultipathFailoverArbiter(mpPolicy())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	stats := restored.Stats()
	if stats.Paths != 3 || stats.ActivePath != "p-a1" || stats.InFlight != 1 {
		t.Fatalf("restored stats = %+v, want three paths, p-a1 active, one io", stats)
	}
	pending := restored.InFlight()
	if len(pending) != 1 || pending[0].ID != "io-1" || pending[0].PathID != "p-a1" {
		t.Fatalf("restored in flight = %+v, want io-1 on p-a1", pending)
	}

	if err := restored.Restore([]byte(`{"paths":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if kept := restored.InFlight(); len(kept) != 1 {
		t.Fatalf("corrupt Restore damaged the in-flight table: %+v", kept)
	}
}
