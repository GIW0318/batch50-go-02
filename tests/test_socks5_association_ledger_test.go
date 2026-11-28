package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-net2-04"
)

var ledgerClock = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func newLedger() *impl.Socks5AssociationLedger {
	return impl.NewSocks5AssociationLedger(impl.LedgerConfig{
		RequireAuth:     true,
		Users:           map[string]string{"alice": "secret", "bob": "hunter2"},
		MaxAssocPerUser: 2,
		MaxUDPTargets:   2,
		LeaseTTL:        time.Minute,
	})
}

func ipv4Addr(host string, port uint16) impl.Addr {
	return impl.Addr{Type: 1, Host: host, Port: port}
}

func readyLedger(t *testing.T) *impl.Socks5AssociationLedger {
	t.Helper()
	ledger := newLedger()
	if _, err := ledger.Greet([]byte{impl.MethodNoAuth, impl.MethodUserPass}); err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if err := ledger.Authenticate("alice", "secret"); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	return ledger
}

func TestGreetPrefersNoAuth(t *testing.T) {
	ledger := impl.NewSocks5AssociationLedger(impl.LedgerConfig{
		RequireAuth:     false,
		MaxAssocPerUser: 2,
		MaxUDPTargets:   2,
		LeaseTTL:        time.Minute,
	})
	method, err := ledger.Greet([]byte{impl.MethodUserPass, impl.MethodNoAuth})
	if err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if method.Code != impl.MethodNoAuth {
		t.Fatalf("selected method = %#x, want no-auth %#x", method.Code, impl.MethodNoAuth)
	}
	if method.Name != "no-auth" {
		t.Fatalf("method name = %q, want no-auth", method.Name)
	}
}

func TestGreetSelectsUserPassWhenAuthRequired(t *testing.T) {
	ledger := newLedger()
	method, err := ledger.Greet([]byte{impl.MethodNoAuth, impl.MethodUserPass})
	if err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if method.Code != impl.MethodUserPass {
		t.Fatalf("selected method = %#x, want user-pass %#x", method.Code, impl.MethodUserPass)
	}
	if method.Name != "user-pass" {
		t.Fatalf("method name = %q, want user-pass", method.Name)
	}
}

func TestGreetRejectsUnsupportedMethods(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.Greet([]byte{0x01, 0x03}); !errors.Is(err, impl.ErrNoAcceptableMethod) {
		t.Fatalf("unsupported methods error = %v, want ErrNoAcceptableMethod", err)
	}
	if _, err := ledger.Greet(nil); !errors.Is(err, impl.ErrNoAcceptableMethod) {
		t.Fatalf("empty methods error = %v, want ErrNoAcceptableMethod", err)
	}
}

func TestAuthenticateRejectsBadCredentials(t *testing.T) {
	ledger := newLedger()
	if _, err := ledger.Greet([]byte{impl.MethodUserPass}); err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if err := ledger.Authenticate("alice", "wrong"); !errors.Is(err, impl.ErrAuthRejected) {
		t.Fatalf("wrong password error = %v, want ErrAuthRejected", err)
	}
	if err := ledger.Authenticate("carol", "secret"); !errors.Is(err, impl.ErrAuthRejected) {
		t.Fatalf("unknown user error = %v, want ErrAuthRejected", err)
	}
}

func TestHandshakeOrderEnforced(t *testing.T) {
	ledger := impl.NewSocks5AssociationLedger(impl.LedgerConfig{
		RequireAuth:     false,
		MaxAssocPerUser: 2,
		MaxUDPTargets:   2,
		LeaseTTL:        time.Minute,
	})
	if _, err := ledger.Greet([]byte{impl.MethodNoAuth}); err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if err := ledger.Authenticate("alice", "secret"); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("authenticate after no-auth error = %v, want ErrHandshakeOrder", err)
	}

	userpass := newLedger()
	if _, err := userpass.Greet([]byte{impl.MethodUserPass}); err != nil {
		t.Fatalf("Greet failed: %v", err)
	}
	if _, err := userpass.Connect(ipv4Addr("93.184.216.34", 443)); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("connect before authenticate error = %v, want ErrHandshakeOrder", err)
	}
}

func TestConnectCreatesActiveAssociation(t *testing.T) {
	ledger := readyLedger(t)
	ledger.SetNow(ledgerClock)

	assoc, err := ledger.Connect(ipv4Addr("93.184.216.34", 443))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if assoc.ID == "" {
		t.Fatal("Connect returned empty association id")
	}
	if assoc.Kind != impl.AssocConnect || assoc.State != impl.StateActive {
		t.Fatalf("association kind/state = %s/%s, want connect/active", assoc.Kind, assoc.State)
	}
	if assoc.Target.Host != "93.184.216.34" || assoc.Target.Port != 443 {
		t.Fatalf("target = %+v, want 93.184.216.34:443", assoc.Target)
	}
	if !assoc.ExpiresAt.Equal(ledgerClock.Add(time.Minute)) {
		t.Fatalf("lease expiry = %v, want %v", assoc.ExpiresAt, ledgerClock.Add(time.Minute))
	}
}

func TestConnectRejectsInvalidAddress(t *testing.T) {
	ledger := readyLedger(t)
	if _, err := ledger.Connect(impl.Addr{Type: 1, Host: "", Port: 443}); !errors.Is(err, impl.ErrAddressInvalid) {
		t.Fatalf("empty host error = %v, want ErrAddressInvalid", err)
	}
	if _, err := ledger.Connect(impl.Addr{Type: 9, Host: "1.2.3.4", Port: 80}); !errors.Is(err, impl.ErrAddressType) {
		t.Fatalf("unknown address type error = %v, want ErrAddressType", err)
	}
}

func TestConnectEnforcesUserAssociationLimit(t *testing.T) {
	ledger := readyLedger(t)
	first, err := ledger.Connect(ipv4Addr("93.184.216.34", 443))
	if err != nil {
		t.Fatalf("first Connect failed: %v", err)
	}
	if _, err := ledger.Connect(ipv4Addr("93.184.216.35", 443)); err != nil {
		t.Fatalf("second Connect failed: %v", err)
	}
	if _, err := ledger.Connect(ipv4Addr("93.184.216.36", 443)); !errors.Is(err, impl.ErrAssociationLimit) {
		t.Fatalf("third Connect error = %v, want ErrAssociationLimit", err)
	}
	if err := ledger.Close(first.ID); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := ledger.Connect(ipv4Addr("93.184.216.36", 443)); err != nil {
		t.Fatalf("Connect after release failed: %v", err)
	}
}

func TestAssociateUDPBindsClientAndLease(t *testing.T) {
	ledger := readyLedger(t)
	ledger.SetNow(ledgerClock)

	assoc, err := ledger.AssociateUDP(ipv4Addr("192.0.2.77", 5353))
	if err != nil {
		t.Fatalf("AssociateUDP failed: %v", err)
	}
	if assoc.Kind != impl.AssocUDP || assoc.State != impl.StateActive {
		t.Fatalf("association kind/state = %s/%s, want udp/active", assoc.Kind, assoc.State)
	}
	if assoc.Client.Host != "192.0.2.77" || assoc.Client.Port != 5353 {
		t.Fatalf("client binding = %+v, want 192.0.2.77:5353", assoc.Client)
	}
	if !assoc.ExpiresAt.Equal(ledgerClock.Add(time.Minute)) {
		t.Fatalf("lease expiry = %v, want %v", assoc.ExpiresAt, ledgerClock.Add(time.Minute))
	}
}

func TestForwardRejectsConnectAssociation(t *testing.T) {
	ledger := readyLedger(t)
	assoc, err := ledger.Connect(ipv4Addr("93.184.216.34", 443))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if err := ledger.Forward(assoc.ID, []byte("1.1.1.1:53")); !errors.Is(err, impl.ErrNotUDPAssociation) {
		t.Fatalf("forward on connect association error = %v, want ErrNotUDPAssociation", err)
	}
}

func TestForwardEnforcesUDPTargetLimit(t *testing.T) {
	ledger := readyLedger(t)
	assoc, err := ledger.AssociateUDP(ipv4Addr("192.0.2.77", 5353))
	if err != nil {
		t.Fatalf("AssociateUDP failed: %v", err)
	}
	if err := ledger.Forward(assoc.ID, []byte("1.1.1.1:53")); err != nil {
		t.Fatalf("first Forward failed: %v", err)
	}
	if err := ledger.Forward(assoc.ID, []byte("1.1.1.1:53")); err != nil {
		t.Fatalf("repeat Forward failed: %v", err)
	}
	if err := ledger.Forward(assoc.ID, []byte("8.8.8.8:53")); err != nil {
		t.Fatalf("second target Forward failed: %v", err)
	}
	if err := ledger.Forward(assoc.ID, []byte("9.9.9.9:53")); !errors.Is(err, impl.ErrTargetLimit) {
		t.Fatalf("third target error = %v, want ErrTargetLimit", err)
	}
	if state := ledger.State(assoc.ID); state.Targets != 2 {
		t.Fatalf("association targets = %d, want 2", state.Targets)
	}
}

func TestReapExpiresLeases(t *testing.T) {
	ledger := readyLedger(t)
	ledger.SetNow(ledgerClock)
	assoc, err := ledger.AssociateUDP(ipv4Addr("192.0.2.77", 5353))
	if err != nil {
		t.Fatalf("AssociateUDP failed: %v", err)
	}
	ledger.SetNow(ledgerClock.Add(2 * time.Minute))
	if err := ledger.Forward(assoc.ID, []byte("1.1.1.1:53")); !errors.Is(err, impl.ErrAssocExpired) {
		t.Fatalf("forward after expiry error = %v, want ErrAssocExpired", err)
	}
	if reaped := ledger.Reap(ledgerClock.Add(2 * time.Minute)); reaped != 1 {
		t.Fatalf("reaped count = %d, want 1", reaped)
	}
	if state := ledger.State(assoc.ID); state.State != impl.StateClosed {
		t.Fatalf("state after reap = %q, want closed", state.State)
	}
}

func TestCloseUnknownAssociation(t *testing.T) {
	ledger := readyLedger(t)
	if err := ledger.Close("assoc-missing"); !errors.Is(err, impl.ErrAssocNotFound) {
		t.Fatalf("close unknown error = %v, want ErrAssocNotFound", err)
	}
	assoc, err := ledger.Connect(ipv4Addr("93.184.216.34", 443))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if err := ledger.Close(assoc.ID); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if state := ledger.State(assoc.ID); state.State != impl.StateClosed {
		t.Fatalf("state after close = %q, want closed", state.State)
	}
	if got := ledger.Stats().Closed; got != 1 {
		t.Fatalf("closed count = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	ledger := readyLedger(t)
	ledger.SetNow(ledgerClock)
	assoc, err := ledger.Connect(ipv4Addr("93.184.216.34", 443))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newLedger()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	state := restored.State(assoc.ID)
	if state.Kind != impl.AssocConnect || state.State != impl.StateActive {
		t.Fatalf("restored association = %+v, want connect/active", state)
	}
	if got := restored.Stats().Connect; got != 1 {
		t.Fatalf("restored connect count = %d, want 1", got)
	}

	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if state := restored.State(assoc.ID); state.State != impl.StateActive {
		t.Fatalf("corrupt Restore changed state to %q, want active", state.State)
	}
}

func TestConcurrentConnectHonoursLimit(t *testing.T) {
	ledger := readyLedger(t)
	const workers = 8

	var wg sync.WaitGroup
	assocs := make([]impl.Assoc, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			assocs[i], errs[i] = ledger.Connect(ipv4Addr(fmt.Sprintf("198.51.100.%d", i+1), 443))
		}(i)
	}
	wg.Wait()

	allowed, limited, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		switch {
		case errs[i] == nil:
			if assocs[i].ID == "" {
				t.Fatalf("worker %d got an empty association id", i)
			}
			allowed++
		case errors.Is(errs[i], impl.ErrAssociationLimit):
			limited++
		default:
			other++
		}
	}
	if allowed != 2 || limited != workers-2 || other != 0 {
		t.Fatalf("connect results allowed=%d limited=%d other=%d, want 2/%d/0", allowed, limited, other, workers-2)
	}
	if got := ledger.Stats().Connect; got != 2 {
		t.Fatalf("ledger connect count = %d, want 2", got)
	}
}
