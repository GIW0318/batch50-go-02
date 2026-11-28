package task

import (
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-net2-05"
)

var guardClock = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func newGuard() *impl.NeighborBindingGuard {
	return impl.NewNeighborBindingGuard(impl.GuardConfig{
		ReachableTTL:        time.Minute,
		StaleTTL:            2 * time.Minute,
		MaxMigrations:       2,
		MigrationWindow:     10 * time.Minute,
		MaxBindingsPerIface: 4,
		MaxAddressesPerMAC:  2,
		MaxQuarantine:       2,
	})
}

func guardIP(s string) netip.Addr {
	return netip.MustParseAddr(s)
}

func TestAddStaticValidatesFields(t *testing.T) {
	guard := newGuard()
	if err := guard.AddStatic(netip.Addr{}, "aa:bb:cc:dd:ee:01", "eth0"); !errors.Is(err, impl.ErrInvalidBinding) {
		t.Fatalf("zero address error = %v, want ErrInvalidBinding", err)
	}
	if err := guard.AddStatic(guardIP("192.0.2.1"), "", "eth0"); !errors.Is(err, impl.ErrInvalidBinding) {
		t.Fatalf("blank mac error = %v, want ErrInvalidBinding", err)
	}
	if err := guard.AddStatic(guardIP("192.0.2.1"), "aa:bb:cc:dd:ee:01", ""); !errors.Is(err, impl.ErrInvalidBinding) {
		t.Fatalf("blank interface error = %v, want ErrInvalidBinding", err)
	}
}

func TestAddStaticOverridesDynamic(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	if _, err := guard.Learn(guardIP("192.0.2.10"), "aa:bb:cc:dd:ee:10", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if err := guard.AddStatic(guardIP("192.0.2.10"), "aa:bb:cc:dd:ee:99", "eth0"); err != nil {
		t.Fatalf("AddStatic failed: %v", err)
	}
	binding, ok := guard.Lookup(guardIP("192.0.2.10"))
	if !ok {
		t.Fatal("binding missing after AddStatic")
	}
	if !binding.Static {
		t.Fatal("binding should be marked static")
	}
	if binding.MAC != "aa:bb:cc:dd:ee:99" {
		t.Fatalf("mac = %q, want the static link address", binding.MAC)
	}
	if binding.State != impl.StateReachable {
		t.Fatalf("state = %q, want reachable", binding.State)
	}
}

func TestAddStaticConflictingMACRejected(t *testing.T) {
	guard := newGuard()
	if err := guard.AddStatic(guardIP("192.0.2.20"), "aa:bb:cc:dd:ee:20", "eth0"); err != nil {
		t.Fatalf("first AddStatic failed: %v", err)
	}
	if err := guard.AddStatic(guardIP("192.0.2.20"), "aa:bb:cc:dd:ee:21", "eth0"); !errors.Is(err, impl.ErrStaticConflict) {
		t.Fatalf("conflicting AddStatic error = %v, want ErrStaticConflict", err)
	}
	binding, ok := guard.Lookup(guardIP("192.0.2.20"))
	if !ok || binding.MAC != "aa:bb:cc:dd:ee:20" {
		t.Fatalf("binding after conflict = %+v ok=%v, want original mac", binding, ok)
	}
}

func TestLearnNewBindingReachable(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)

	state, err := guard.Learn(guardIP("192.0.2.30"), "aa:bb:cc:dd:ee:30", "eth0")
	if err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if state != impl.StateReachable {
		t.Fatalf("state = %q, want reachable", state)
	}
	binding, ok := guard.Lookup(guardIP("192.0.2.30"))
	if !ok {
		t.Fatal("new binding was not recorded")
	}
	if binding.MAC != "aa:bb:cc:dd:ee:30" || binding.Iface != "eth0" {
		t.Fatalf("binding = %+v, want mac aa:bb:cc:dd:ee:30 on eth0", binding)
	}
	if binding.Migrations != 0 {
		t.Fatalf("migrations = %d, want 0 for a new binding", binding.Migrations)
	}
	if got := guard.Stats().Total; got != 1 {
		t.Fatalf("total bindings = %d, want 1", got)
	}
}

func TestLearnSameMACRefreshKeepsMigrations(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	if _, err := guard.Learn(guardIP("192.0.2.40"), "aa:bb:cc:dd:ee:40", "eth0"); err != nil {
		t.Fatalf("first Learn failed: %v", err)
	}
	guard.SetNow(guardClock.Add(30 * time.Second))
	state, err := guard.Learn(guardIP("192.0.2.40"), "aa:bb:cc:dd:ee:40", "eth0")
	if err != nil {
		t.Fatalf("second Learn failed: %v", err)
	}
	if state != impl.StateReachable {
		t.Fatalf("state = %q, want reachable", state)
	}
	binding, _ := guard.Lookup(guardIP("192.0.2.40"))
	if binding.Migrations != 0 {
		t.Fatalf("migrations = %d, want 0 after a refresh", binding.Migrations)
	}
	if !binding.UpdatedAt.Equal(guardClock.Add(30 * time.Second)) {
		t.Fatalf("updated at = %v, want %v", binding.UpdatedAt, guardClock.Add(30*time.Second))
	}
}

func TestLearnMigratesToQuarantineAfterThreshold(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.50")
	for i := 1; i <= 3; i++ {
		if _, err := guard.Learn(target, fmt.Sprintf("aa:bb:cc:dd:ee:%02d", 50+i), "eth0"); err != nil {
			t.Fatalf("Learn %d failed: %v", i, err)
		}
	}
	state, err := guard.Learn(target, "aa:bb:cc:dd:ee:60", "eth0")
	if err != nil {
		t.Fatalf("threshold Learn failed: %v", err)
	}
	if state != impl.StateQuarantine {
		t.Fatalf("state = %q, want quarantine after exceeding migration threshold", state)
	}
	binding, ok := guard.Lookup(target)
	if !ok || binding.State != impl.StateQuarantine {
		t.Fatalf("binding after threshold = %+v ok=%v, want quarantine", binding, ok)
	}
}

func TestLookupReturnsBindingAndMiss(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	if _, err := guard.Learn(guardIP("192.0.2.70"), "aa:bb:cc:dd:ee:70", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if _, ok := guard.Lookup(guardIP("192.0.2.70")); !ok {
		t.Fatal("lookup of learned address should succeed")
	}
	if _, ok := guard.Lookup(guardIP("192.0.2.71")); ok {
		t.Fatal("lookup of unknown address should report a miss")
	}
}

func TestQuarantineAndRelease(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.80")
	if _, err := guard.Learn(target, "aa:bb:cc:dd:ee:80", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if err := guard.Quarantine(target); err != nil {
		t.Fatalf("Quarantine failed: %v", err)
	}
	if binding, _ := guard.Lookup(target); binding.State != impl.StateQuarantine {
		t.Fatalf("state after Quarantine = %q, want quarantine", binding.State)
	}
	if err := guard.Release(target); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if binding, _ := guard.Lookup(target); binding.State != impl.StateProbe {
		t.Fatalf("state after Release = %q, want probe", binding.State)
	}
	if got := guard.Stats().Quarantined; got != 0 {
		t.Fatalf("quarantined count = %d, want 0 after release", got)
	}
}

func TestAgeDemotesReachableToStale(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.90")
	if _, err := guard.Learn(target, "aa:bb:cc:dd:ee:90", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if aged := guard.Age(guardClock.Add(61 * time.Second)); aged != 1 {
		t.Fatalf("aged count = %d, want 1", aged)
	}
	binding, ok := guard.Lookup(target)
	if !ok {
		t.Fatal("aged binding should remain present as stale")
	}
	if binding.State != impl.StateStale {
		t.Fatalf("state = %q, want stale", binding.State)
	}
}

func TestProbeRestoresReachable(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.100")
	if _, err := guard.Learn(target, "aa:bb:cc:dd:ee:00", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if aged := guard.Age(guardClock.Add(61 * time.Second)); aged != 1 {
		t.Fatalf("aged count = %d, want 1", aged)
	}
	guard.SetNow(guardClock.Add(70 * time.Second))
	if err := guard.Probe(target, true); err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	binding, ok := guard.Lookup(target)
	if !ok || binding.State != impl.StateReachable {
		t.Fatalf("binding after probe = %+v ok=%v, want reachable", binding, ok)
	}
}

func TestIfaceBindingLimit(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	for i := 1; i <= 4; i++ {
		if _, err := guard.Learn(guardIP(fmt.Sprintf("192.0.2.%d", 110+i)), fmt.Sprintf("aa:bb:cc:dd:ee:%02d", 10+i), "eth0"); err != nil {
			t.Fatalf("Learn %d failed: %v", i, err)
		}
	}
	if _, err := guard.Learn(guardIP("192.0.2.120"), "aa:bb:cc:dd:ee:20", "eth0"); !errors.Is(err, impl.ErrIfaceLimit) {
		t.Fatalf("over limit Learn error = %v, want ErrIfaceLimit", err)
	}
	if _, err := guard.Learn(guardIP("192.0.2.120"), "aa:bb:cc:dd:ee:20", "eth1"); err != nil {
		t.Fatalf("Learn on another interface failed: %v", err)
	}
}

func TestQuarantineEntryLimit(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	for i := 1; i <= 3; i++ {
		if _, err := guard.Learn(guardIP(fmt.Sprintf("192.0.2.%d", 130+i)), fmt.Sprintf("aa:bb:cc:dd:ee:%02d", 30+i), "eth0"); err != nil {
			t.Fatalf("Learn %d failed: %v", i, err)
		}
	}
	if err := guard.Quarantine(guardIP("192.0.2.131")); err != nil {
		t.Fatalf("first Quarantine failed: %v", err)
	}
	if err := guard.Quarantine(guardIP("192.0.2.132")); err != nil {
		t.Fatalf("second Quarantine failed: %v", err)
	}
	if err := guard.Quarantine(guardIP("192.0.2.133")); !errors.Is(err, impl.ErrQuarantineLimit) {
		t.Fatalf("third Quarantine error = %v, want ErrQuarantineLimit", err)
	}
	if got := guard.Stats().Quarantined; got != 2 {
		t.Fatalf("quarantined count = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	if err := guard.AddStatic(guardIP("192.0.2.200"), "aa:bb:cc:dd:ee:aa", "eth0"); err != nil {
		t.Fatalf("AddStatic failed: %v", err)
	}
	if _, err := guard.Learn(guardIP("192.0.2.201"), "aa:bb:cc:dd:ee:ab", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	data, err := guard.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	static, ok := restored.Lookup(guardIP("192.0.2.200"))
	if !ok || !static.Static {
		t.Fatalf("restored static binding = %+v ok=%v", static, ok)
	}
	dynamic, ok := restored.Lookup(guardIP("192.0.2.201"))
	if !ok || dynamic.MAC != "aa:bb:cc:dd:ee:ab" {
		t.Fatalf("restored dynamic binding = %+v ok=%v", dynamic, ok)
	}
	if got := restored.Stats().Total; got != 2 {
		t.Fatalf("restored total = %d, want 2", got)
	}

	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Lookup(guardIP("192.0.2.200")); !ok {
		t.Fatal("corrupt Restore dropped the last valid state")
	}
}

func TestConcurrentLearnSameIPIsAtomic(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.210")
	const workers = 8

	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = guard.Learn(target, fmt.Sprintf("aa:bb:cc:dd:ee:%02d", 40+i), "eth0")
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Learn error = %v", i, errs[i])
		}
	}
	if got := guard.Stats().Total; got != 1 {
		t.Fatalf("total bindings = %d, want exactly 1 for the shared address", got)
	}
	if _, ok := guard.Lookup(target); !ok {
		t.Fatal("shared address should still be present after concurrent learns")
	}
}

func TestAgeRemovesLongStaleBinding(t *testing.T) {
	guard := newGuard()
	guard.SetNow(guardClock)
	target := guardIP("192.0.2.220")
	if _, err := guard.Learn(target, "aa:bb:cc:dd:ee:50", "eth0"); err != nil {
		t.Fatalf("Learn failed: %v", err)
	}
	if aged := guard.Age(guardClock.Add(61 * time.Second)); aged != 1 {
		t.Fatalf("first age count = %d, want 1", aged)
	}
	if aged := guard.Age(guardClock.Add(182 * time.Second)); aged != 1 {
		t.Fatalf("second age count = %d, want 1 removal", aged)
	}
	if _, ok := guard.Lookup(target); ok {
		t.Fatal("long stale binding should be removed by aging")
	}
	if got := guard.Stats().Total; got != 0 {
		t.Fatalf("total bindings = %d, want 0 after removal", got)
	}
}
