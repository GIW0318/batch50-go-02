package task

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-net2-03"
)

var v1IPv4Line = []byte("PROXY TCP4 192.0.2.10 198.51.100.20 3456 443\r\n")

var v2Signature = []byte{0x0d, 0x0a, 0x0d, 0x0a, 0x00, 0x0d, 0x0a, 0x51, 0x55, 0x49, 0x54, 0x0a}

func newFence() *impl.ProxyHeaderFence {
	return impl.NewProxyHeaderFence(impl.FenceConfig{
		MaxHeaderBytes: 512,
		MaxTLVs:        2,
		MaxTLVBytes:    32,
	})
}

func buildV2(famProto byte, src, dst netip.Addr, sport, dport uint16, tlvs []byte) []byte {
	body := make([]byte, 0, 40+len(tlvs))
	body = append(body, src.AsSlice()...)
	body = append(body, dst.AsSlice()...)
	body = binary.BigEndian.AppendUint16(body, sport)
	body = binary.BigEndian.AppendUint16(body, dport)
	body = append(body, tlvs...)
	pkt := make([]byte, 0, 16+len(body))
	pkt = append(pkt, v2Signature...)
	pkt = append(pkt, 0x21, famProto)
	pkt = binary.BigEndian.AppendUint16(pkt, uint16(len(body)))
	pkt = append(pkt, body...)
	return pkt
}

func buildTLV(typ byte, value []byte) []byte {
	out := []byte{typ, byte(len(value))}
	return append(out, value...)
}

func TestSetTrustedMembership(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	if !fence.Trusted(netip.MustParseAddr("10.1.2.3")) {
		t.Fatal("10.1.2.3 should be trusted inside 10.0.0.0/8")
	}
	if fence.Trusted(netip.MustParseAddr("192.0.2.1")) {
		t.Fatal("192.0.2.1 should not be trusted")
	}
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}); err != nil {
		t.Fatalf("second SetTrusted failed: %v", err)
	}
	if fence.Trusted(netip.MustParseAddr("10.1.2.3")) {
		t.Fatal("previous prefix should be replaced, not appended")
	}
	if !fence.Trusted(netip.MustParseAddr("192.0.2.5")) {
		t.Fatal("192.0.2.5 should be trusted after replacement")
	}
}

func TestSetTrustedRejectsInvalidList(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted(nil); !errors.Is(err, impl.ErrNoTrustedCIDR) {
		t.Fatalf("empty prefix list error = %v, want ErrNoTrustedCIDR", err)
	}
	if err := fence.SetTrusted([]netip.Prefix{{}}); !errors.Is(err, impl.ErrInvalidCIDR) {
		t.Fatalf("invalid prefix error = %v, want ErrInvalidCIDR", err)
	}
}

func TestParseV1IPv4TCP(t *testing.T) {
	fence := newFence()
	addr, err := fence.ParseV1(v1IPv4Line)
	if err != nil {
		t.Fatalf("ParseV1 failed: %v", err)
	}
	if addr.Family != impl.FamilyInet || addr.Transport != impl.TransportStream {
		t.Fatalf("family/transport = %s/%s, want inet/stream", addr.Family, addr.Transport)
	}
	if addr.Source != netip.MustParseAddr("192.0.2.10") || addr.Dest != netip.MustParseAddr("198.51.100.20") {
		t.Fatalf("addresses = %s -> %s, want 192.0.2.10 -> 198.51.100.20", addr.Source, addr.Dest)
	}
	if addr.SourcePort != 3456 || addr.DestPort != 443 {
		t.Fatalf("ports = %d -> %d, want 3456 -> 443", addr.SourcePort, addr.DestPort)
	}
}

func TestParseV1RejectsMissingCRLF(t *testing.T) {
	fence := newFence()
	if _, err := fence.ParseV1([]byte("PROXY TCP4 192.0.2.10 198.51.100.20 3456 443")); !errors.Is(err, impl.ErrMalformedHeader) {
		t.Fatalf("missing CRLF error = %v, want ErrMalformedHeader", err)
	}
	if _, err := fence.ParseV1([]byte("PROXY TCP4 192.0.2.10 198.51.100.20\r\n")); !errors.Is(err, impl.ErrMalformedHeader) {
		t.Fatalf("short field list error = %v, want ErrMalformedHeader", err)
	}
}

func TestParseV1RejectsUnsupportedProtocol(t *testing.T) {
	fence := newFence()
	if _, err := fence.ParseV1([]byte("PROXY FOO4 192.0.2.10 198.51.100.20 3456 443\r\n")); !errors.Is(err, impl.ErrUnsupportedFamily) {
		t.Fatalf("unsupported protocol error = %v, want ErrUnsupportedFamily", err)
	}
}

func TestParseV2IPv4TCP(t *testing.T) {
	fence := newFence()
	pkt := buildV2(0x11,
		netip.MustParseAddr("192.0.2.10"),
		netip.MustParseAddr("198.51.100.20"),
		3456, 443, nil)
	addr, err := fence.ParseV2(pkt)
	if err != nil {
		t.Fatalf("ParseV2 failed: %v", err)
	}
	if addr.Family != impl.FamilyInet || addr.Transport != impl.TransportStream {
		t.Fatalf("family/transport = %s/%s, want inet/stream", addr.Family, addr.Transport)
	}
	if addr.Source != netip.MustParseAddr("192.0.2.10") || addr.Dest != netip.MustParseAddr("198.51.100.20") {
		t.Fatalf("addresses = %s -> %s", addr.Source, addr.Dest)
	}
	if addr.SourcePort != 3456 || addr.DestPort != 443 {
		t.Fatalf("ports = %d -> %d, want 3456 -> 443", addr.SourcePort, addr.DestPort)
	}
}

func TestParseV2IPv6UDP(t *testing.T) {
	fence := newFence()
	pkt := buildV2(0x22,
		netip.MustParseAddr("2001:db8::1"),
		netip.MustParseAddr("2001:db8::2"),
		5000, 53, nil)
	addr, err := fence.ParseV2(pkt)
	if err != nil {
		t.Fatalf("ParseV2 failed: %v", err)
	}
	if addr.Family != impl.FamilyInet6 || addr.Transport != impl.TransportDgram {
		t.Fatalf("family/transport = %s/%s, want inet6/dgram", addr.Family, addr.Transport)
	}
	if addr.Source != netip.MustParseAddr("2001:db8::1") || addr.Dest != netip.MustParseAddr("2001:db8::2") {
		t.Fatalf("addresses = %s -> %s", addr.Source, addr.Dest)
	}
	if addr.SourcePort != 5000 || addr.DestPort != 53 {
		t.Fatalf("ports = %d -> %d, want 5000 -> 53", addr.SourcePort, addr.DestPort)
	}
}

func TestParseV2RejectsShortPacket(t *testing.T) {
	fence := newFence()
	pkt := append([]byte{}, v2Signature...)
	pkt = append(pkt, 0x21, 0x11, 0x00, 0x20)
	pkt = append(pkt, 0x01, 0x02, 0x03, 0x04)
	if _, err := fence.ParseV2(pkt); !errors.Is(err, impl.ErrMalformedHeader) {
		t.Fatalf("short packet error = %v, want ErrMalformedHeader", err)
	}
}

func TestParseV2ReportsTLVs(t *testing.T) {
	fence := newFence()
	pkt := buildV2(0x11,
		netip.MustParseAddr("192.0.2.10"),
		netip.MustParseAddr("198.51.100.20"),
		3456, 443, buildTLV(0x03, []byte("abcd")))
	if _, err := fence.ParseV2(pkt); err != nil {
		t.Fatalf("ParseV2 failed: %v", err)
	}
	tlvs := fence.TLVs()
	if len(tlvs) != 1 {
		t.Fatalf("TLV count = %d, want 1", len(tlvs))
	}
	if tlvs[0].Type != 0x03 || tlvs[0].Length != 4 || string(tlvs[0].Value) != "abcd" {
		t.Fatalf("TLV = %+v, want type 3 length 4 value abcd", tlvs[0])
	}
}

func TestParseV2EnforcesTLVLimit(t *testing.T) {
	fence := newFence()
	tlvs := append(buildTLV(0x01, []byte("aaaa")), buildTLV(0x02, []byte("bbbb"))...)
	tlvs = append(tlvs, buildTLV(0x03, []byte("cccc"))...)
	pkt := buildV2(0x11,
		netip.MustParseAddr("192.0.2.10"),
		netip.MustParseAddr("198.51.100.20"),
		3456, 443, tlvs)
	if _, err := fence.ParseV2(pkt); !errors.Is(err, impl.ErrTLVLimit) {
		t.Fatalf("too many TLVs error = %v, want ErrTLVLimit", err)
	}
}

func TestAcceptTrustedHeaderRewritesSource(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	raw := append([]byte{}, v1IPv4Line...)
	raw = append(raw, []byte("GET / HTTP/1.1\r\n\r\n")...)
	conn, err := fence.Accept(netip.MustParseAddr("10.1.2.3"), raw)
	if err != nil {
		t.Fatalf("Accept trusted header failed: %v", err)
	}
	if conn.Source != netip.MustParseAddr("192.0.2.10") {
		t.Fatalf("connection source = %s, want header source 192.0.2.10", conn.Source)
	}
	if !conn.Parsed || conn.Version != impl.VersionV1 {
		t.Fatalf("parsed=%v version=%q, want true/v1", conn.Parsed, conn.Version)
	}
	if string(conn.Payload) != "GET / HTTP/1.1\r\n\r\n" {
		t.Fatalf("payload = %q, want request bytes after the header", conn.Payload)
	}
}

func TestAcceptSecondHeaderIgnored(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	remote := netip.MustParseAddr("10.1.2.3")
	if _, err := fence.Accept(remote, append([]byte{}, v1IPv4Line...)); err != nil {
		t.Fatalf("first Accept failed: %v", err)
	}
	secondRaw := []byte("PROXY TCP4 203.0.113.50 198.51.100.20 4000 80\r\n")
	conn, err := fence.Accept(remote, secondRaw)
	if err != nil {
		t.Fatalf("second Accept failed: %v", err)
	}
	if conn.Parsed {
		t.Fatal("second header on the same connection should not be parsed")
	}
	if conn.Source != remote {
		t.Fatalf("connection source = %s, want remote %s", conn.Source, remote)
	}
	if string(conn.Payload) != string(secondRaw) {
		t.Fatal("second header should be delivered as ordinary payload")
	}
}

func TestAcceptEnforcesHeaderBudget(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	raw := append([]byte{}, v1IPv4Line...)
	raw = append(raw, make([]byte, 600)...)
	if _, err := fence.Accept(netip.MustParseAddr("10.1.2.3"), raw); !errors.Is(err, impl.ErrHeaderTooLong) {
		t.Fatalf("over budget header error = %v, want ErrHeaderTooLong", err)
	}
	if got := fence.Stats().Rejected; got != 1 {
		t.Fatalf("rejected count = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	pkt := buildV2(0x11,
		netip.MustParseAddr("192.0.2.10"),
		netip.MustParseAddr("198.51.100.20"),
		3456, 443, buildTLV(0x03, []byte("abcd")))
	if _, err := fence.Accept(netip.MustParseAddr("10.1.2.3"), pkt); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	data, err := fence.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newFence()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	if !restored.Trusted(netip.MustParseAddr("10.1.2.3")) {
		t.Fatal("restored fence lost trusted prefixes")
	}
	if got := restored.Stats().ParsedHeaders; got != 1 {
		t.Fatalf("restored parsed headers = %d, want 1", got)
	}
	tlvs := restored.TLVs()
	if len(tlvs) != 1 || string(tlvs[0].Value) != "abcd" {
		t.Fatalf("restored TLVs = %+v, want one abcd value", tlvs)
	}

	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if !restored.Trusted(netip.MustParseAddr("10.1.2.3")) {
		t.Fatal("corrupt Restore should keep the last valid state")
	}
}

func TestAcceptConcurrentTrustedConnections(t *testing.T) {
	fence := newFence()
	if err := fence.SetTrusted([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); err != nil {
		t.Fatalf("SetTrusted failed: %v", err)
	}
	const workers = 8

	var wg sync.WaitGroup
	conns := make([]impl.Conn, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			raw := []byte(fmt.Sprintf("PROXY TCP4 192.0.2.%d 198.51.100.20 1000 80\r\n", i+1))
			remote := netip.MustParseAddr(fmt.Sprintf("10.0.0.%d", i+1))
			conns[i], errs[i] = fence.Accept(remote, raw)
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Accept error = %v", i, errs[i])
		}
		want := netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1))
		if conns[i].Source != want {
			t.Fatalf("worker %d source = %s, want %s", i, conns[i].Source, want)
		}
	}
	if got := fence.Stats().ParsedHeaders; got != workers {
		t.Fatalf("parsed header count = %d, want %d", got, workers)
	}
}
