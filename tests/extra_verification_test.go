package task

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-net2-04"
)

func extraLedger(maxAssoc, maxTargets int) *impl.Socks5AssociationLedger {
	l := impl.NewSocks5AssociationLedger(impl.LedgerConfig{
		RequireAuth:     true,
		Users:           map[string]string{"alice": "secret"},
		MaxAssocPerUser: maxAssoc,
		MaxUDPTargets:   maxTargets,
		LeaseTTL:        time.Minute,
	})
	return l
}

func extraReady(t *testing.T, l *impl.Socks5AssociationLedger) {
	t.Helper()
	if _, err := l.Greet([]byte{impl.MethodUserPass}); err != nil {
		t.Fatal(err)
	}
	if err := l.Authenticate("alice", "secret"); err != nil {
		t.Fatal(err)
	}
}

func TestExtraQuotaAndIdempotentClose(t *testing.T) {
	l := extraLedger(2, 2)
	extraReady(t, l)
	c, err := l.Connect(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	u, err := l.AssociateUDP(ipv4Addr("2.2.2.2", 2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Connect(ipv4Addr("3.3.3.3", 3)); !errors.Is(err, impl.ErrAssociationLimit) {
		t.Fatalf("got %v", err)
	}
	if err := l.Close(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(c.ID); err != nil {
		t.Fatal(err)
	}
	if got := l.Stats().Closed; got != 1 {
		t.Fatalf("closed=%d", got)
	}
	if _, err := l.Connect(ipv4Addr("3.3.3.3", 3)); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(u.ID); err != nil {
		t.Fatal(err)
	}
}

func TestExtraConcurrentDuplicateClose(t *testing.T) {
	l := extraLedger(2, 2)
	extraReady(t, l)
	a, err := l.Connect(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Close(a.ID); err != nil {
				t.Errorf("close: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := l.Stats().Closed; got != 1 {
		t.Fatalf("closed=%d", got)
	}
	if _, err := l.Connect(ipv4Addr("2.2.2.2", 2)); err != nil {
		t.Fatal(err)
	}
}

func TestExtraDomainLengthAndExactTargets(t *testing.T) {
	l := extraLedger(2, 1)
	extraReady(t, l)
	ok := strings.Repeat("a", 255)
	if _, err := l.Connect(impl.Addr{Type: 3, Host: ok, Port: 1}); err != nil {
		t.Fatal(err)
	}
	tooLong := strings.Repeat("a", 256)
	before := l.Stats()
	if _, err := l.Connect(impl.Addr{Type: 3, Host: tooLong, Port: 1}); !errors.Is(err, impl.ErrAddressType) {
		t.Fatalf("got %v", err)
	}
	if after := l.Stats(); after != before {
		t.Fatalf("stats changed %+v -> %+v", before, after)
	}

	u, err := l.AssociateUDP(ipv4Addr("2.2.2.2", 2))
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 10)
	raw[3] = 1
	binary.BigEndian.PutUint16(raw[8:10], 53)
	if err := l.Forward(u.ID, raw); err != nil {
		t.Fatal(err)
	}
	if err := l.Forward(u.ID, raw); err != nil {
		t.Fatal(err)
	}
	if err := l.Forward(u.ID, []byte("8.8.8.8:53")); !errors.Is(err, impl.ErrTargetLimit) {
		t.Fatalf("got %v", err)
	}
}

func TestExtraSourceChangePausesAndKeepsLease(t *testing.T) {
	l := extraLedger(3, 1)
	l.SetNow(ledgerClock)
	extraReady(t, l)
	a, err := l.AssociateUDP(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Forward(a.ID, []byte("8.8.8.8:53")); err != nil {
		t.Fatal(err)
	}
	b, err := l.AssociateUDP(ipv4Addr("2.2.2.2", 2))
	if err != nil {
		t.Fatal(err)
	}
	if st := l.State(a.ID); st.State != impl.StatePaused || st.Targets != 1 {
		t.Fatalf("old state=%+v", st)
	}
	if err := l.Forward(a.ID, []byte("8.8.8.8:53")); !errors.Is(err, impl.ErrAssocPaused) {
		t.Fatalf("got %v", err)
	}
	if err := l.Close(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(b.ID); err != nil {
		t.Fatal(err)
	}
}

func TestExtraReapBoundaryAndSnapshot(t *testing.T) {
	l := extraLedger(3, 3)
	l.SetNow(ledgerClock)
	extraReady(t, l)
	future := make([]byte, 22)
	future[3] = 4
	binary.BigEndian.PutUint16(future[20:22], 53)

	u, err := l.AssociateUDP(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Forward(u.ID, future); err != nil {
		t.Fatal(err)
	}
	_, err = l.AssociateUDP(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}

	if n := l.Reap(ledgerClock.Add(59 * time.Second)); n != 0 {
		t.Fatalf("early reap=%d", n)
	}
	if n := l.Reap(ledgerClock.Add(time.Minute)); n != 2 {
		t.Fatalf("boundary reap=%d", n)
	}
	if got := l.Stats().Closed; got != 2 {
		t.Fatalf("closed=%d", got)
	}
	if err := l.Forward(u.ID, future); !errors.Is(err, impl.ErrAssocExpired) {
		t.Fatalf("got %v", err)
	}

	active := extraLedger(3, 3)
	active.SetNow(ledgerClock)
	extraReady(t, active)
	a, err := active.AssociateUDP(ipv4Addr("1.1.1.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := active.Connect(ipv4Addr("2.2.2.2", 2)); err != nil {
		t.Fatal(err)
	}
	if err := active.Forward(a.ID, []byte("8.8.8.8:53")); err != nil {
		t.Fatal(err)
	}
	data, err := active.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := extraLedger(3, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	if st := restored.State(a.ID); st.Targets != 1 || st.State != impl.StateActive {
		t.Fatalf("restored=%+v", st)
	}
	if got := restored.Stats(); got.Connect != 1 || got.UDP != 1 || got.Users != 1 {
		t.Fatalf("stats=%+v", got)
	}
	n, err := restored.Connect(ipv4Addr("3.3.3.3", 3))
	if err != nil {
		t.Fatal(err)
	}
	if n.ID == "" {
		t.Fatal("empty new id")
	}
	old := restored.State(a.ID)
	if err := restored.Restore([]byte(`{"version":1,"checksum":"bad","state":{}}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("got %v", err)
	}
	if got := restored.State(a.ID); got != old {
		t.Fatalf("corrupt restore changed state: %+v != %+v", got, old)
	}
}

func TestExtraGreetAndAuthOrder(t *testing.T) {
	l := impl.NewSocks5AssociationLedger(impl.LedgerConfig{RequireAuth: true, Users: map[string]string{"a": "b"}, MaxAssocPerUser: 1, MaxUDPTargets: 1, LeaseTTL: time.Second})
	if err := l.Authenticate("a", "b"); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("auth before greet: %v", err)
	}
	if _, err := l.Greet([]byte{impl.MethodNoAuth}); !errors.Is(err, impl.ErrNoAcceptableMethod) {
		t.Fatalf("greet: %v", err)
	}
	if _, err := l.Greet([]byte{impl.MethodUserPass}); err != nil {
		t.Fatal(err)
	}
	if err := l.Authenticate("missing", "x"); !errors.Is(err, impl.ErrAuthRejected) {
		t.Fatalf("missing: %v", err)
	}
	if err := l.Authenticate("a", "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Connect(ipv4Addr("1.1.1.1", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Greet([]byte{0xff}); !errors.Is(err, impl.ErrNoAcceptableMethod) {
		t.Fatalf("got %v", err)
	}
	if _, err := l.Connect(ipv4Addr("2.2.2.2", 2)); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("stale auth: %v", err)
	}
}

func TestExtraNoAuth(t *testing.T) {
	l := impl.NewSocks5AssociationLedger(impl.LedgerConfig{RequireAuth: false, MaxAssocPerUser: 2, MaxUDPTargets: 2, LeaseTTL: time.Minute})
	if _, err := l.Greet([]byte{impl.MethodUserPass}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Connect(ipv4Addr("1.1.1.1", 1)); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("userpass without auth: %v", err)
	}
	if _, err := l.Greet([]byte{impl.MethodNoAuth, impl.MethodUserPass}); err != nil {
		t.Fatal(err)
	}
	if err := l.Authenticate("a", "b"); !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("auth after noauth: %v", err)
	}
	if _, err := l.Connect(ipv4Addr("1.1.1.1", 1)); err != nil {
		t.Fatal(err)
	}
	if got := l.Stats().Users; got != 1 {
		t.Fatalf("anonymous users=%d", got)
	}
	_ = fmt.Sprintf("%v", l.Stats())
}
