package task

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"net/netip"
	"sort"
	"strconv"
	"sync"
)

const (
	VersionV1 = "v1"
	VersionV2 = "v2"
)

const (
	FamilyInet   = "inet"
	FamilyInet6  = "inet6"
	FamilyUnspec = "unspec"
)

const (
	TransportStream = "stream"
	TransportDgram  = "dgram"
)

var (
	ErrInvalidCIDR       = errors.New("invalid trusted prefix")
	ErrNoTrustedCIDR     = errors.New("trusted prefix list is empty")
	ErrMalformedHeader   = errors.New("malformed proxy header")
	ErrUnsupportedFamily = errors.New("unsupported address family")
	ErrTLVLimit          = errors.New("extension field limit reached")
	ErrHeaderTooLong     = errors.New("header exceeds byte budget")
	ErrInvalidConn       = errors.New("invalid connection input")
	ErrBadSnapshot       = errors.New("invalid snapshot")
)

var (
	v2Signature   = []byte{0x0d, 0x0a, 0x0d, 0x0a, 0x00, 0x0d, 0x0a, 0x51, 0x55, 0x49, 0x54, 0x0a}
	proxyV1Prefix = []byte("PROXY ")
	crc32cTable   = crc32.MakeTable(crc32.Castagnoli)
)

const (
	v2LocalCommand = 0x0
	v2ProxyCommand = 0x1

	tlvTypeCRC32C = 0x04

	snapshotMagic    = "PHFSNAP1"
	snapshotMaxBytes = 64 << 20
)

type FenceConfig struct {
	MaxHeaderBytes int
	MaxTLVs        int
	MaxTLVBytes    int
}

type Addr struct {
	Family     string
	Transport  string
	Source     netip.Addr
	Dest       netip.Addr
	SourcePort uint16
	DestPort   uint16
}

type TLV struct {
	Type   uint8
	Length int
	Value  []byte
}

type Conn struct {
	ID      string
	Remote  netip.Addr
	Source  netip.Addr
	Parsed  bool
	Version string
	TLVs    []TLV
	Payload []byte
}

type FenceStats struct {
	Accepted      int
	Rejected      int
	ParsedHeaders int
	PassThrough   int
}

type ProxyHeaderFence struct {
	mu      sync.Mutex
	cfg     FenceConfig
	trusted []netip.Prefix
	stats   FenceStats
	tlvs    []TLV
	seen    map[string]struct{}
}

func NewProxyHeaderFence(cfg FenceConfig) *ProxyHeaderFence {
	return &ProxyHeaderFence{
		cfg:  cfg,
		seen: make(map[string]struct{}),
	}
}

func (f *ProxyHeaderFence) SetTrusted(cidrs []netip.Prefix) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(cidrs) == 0 {
		return ErrNoTrustedCIDR
	}

	next := make([]netip.Prefix, 0, len(cidrs))
	for _, prefix := range cidrs {
		if !validPrefix(prefix) {
			return ErrInvalidCIDR
		}
		next = append(next, prefix.Masked())
	}

	f.trusted = next
	return nil
}

func (f *ProxyHeaderFence) Trusted(remote netip.Addr) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.trustedLocked(remote)
}

func (f *ProxyHeaderFence) ParseV1(line []byte) (Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	addr, err := f.parseV1Locked(line)
	if err != nil {
		return Addr{}, err
	}

	f.stats.ParsedHeaders++
	f.tlvs = nil
	return addr, nil
}

func (f *ProxyHeaderFence) ParseV2(pkt []byte) (Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	addr, tlvs, _, checksumFailed, err := f.parseV2Locked(pkt)
	if err != nil {
		if checksumFailed {
			return Addr{}, ErrMalformedHeader
		}
		return Addr{}, err
	}

	f.stats.ParsedHeaders++
	f.tlvs = cloneTLVs(tlvs)
	return addr, nil
}

func (f *ProxyHeaderFence) Accept(remote netip.Addr, raw []byte) (Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !validRemote(remote) {
		f.stats.Rejected++
		return Conn{}, ErrInvalidConn
	}

	id := remote.String()
	if _, ok := f.seen[id]; ok {
		conn := f.passThroughLocked(remote, id, raw)
		f.stats.Accepted++
		f.stats.PassThrough++
		return conn, nil
	}

	isV1 := bytes.HasPrefix(raw, proxyV1Prefix)
	isV2 := len(raw) >= len(v2Signature) && bytes.Equal(raw[:len(v2Signature)], v2Signature)
	if !isV1 && !isV2 {
		f.seen[id] = struct{}{}
		conn := f.passThroughLocked(remote, id, raw)
		f.stats.Accepted++
		f.stats.PassThrough++
		return conn, nil
	}

	if !f.trustedLocked(remote) {
		f.seen[id] = struct{}{}
		conn := f.passThroughLocked(remote, id, raw)
		f.stats.Accepted++
		f.stats.PassThrough++
		f.stats.Rejected++
		return conn, nil
	}

	if len(raw) > f.cfg.MaxHeaderBytes {
		f.stats.Rejected++
		return Conn{}, ErrHeaderTooLong
	}

	if isV1 {
		return f.acceptV1Locked(remote, id, raw)
	}
	return f.acceptV2Locked(remote, id, raw)
}

func (f *ProxyHeaderFence) TLVs() []TLV {
	f.mu.Lock()
	defer f.mu.Unlock()

	return cloneTLVs(f.tlvs)
}

func (f *ProxyHeaderFence) Stats() FenceStats {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.stats
}

func (f *ProxyHeaderFence) Reset() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.trusted = nil
	f.stats = FenceStats{}
	f.tlvs = nil
	f.seen = make(map[string]struct{})
	return nil
}

func (f *ProxyHeaderFence) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	payload := make([]byte, 0, 64)
	payload = binary.BigEndian.AppendUint32(payload, uint32(len(f.trusted)))
	for _, prefix := range f.trusted {
		addr := prefix.Addr()
		raw := addr.AsSlice()
		payload = append(payload, byte(prefix.Bits()), byte(len(raw)))
		payload = append(payload, raw...)
	}
	payload = binary.BigEndian.AppendUint64(payload, uint64(f.stats.Accepted))
	payload = binary.BigEndian.AppendUint64(payload, uint64(f.stats.Rejected))
	payload = binary.BigEndian.AppendUint64(payload, uint64(f.stats.ParsedHeaders))
	payload = binary.BigEndian.AppendUint64(payload, uint64(f.stats.PassThrough))

	payload = binary.BigEndian.AppendUint32(payload, uint32(len(f.tlvs)))
	for _, tlv := range f.tlvs {
		payload = append(payload, tlv.Type)
		payload = binary.BigEndian.AppendUint32(payload, uint32(tlv.Length))
		payload = append(payload, tlv.Value...)
	}

	keys := make([]string, 0, len(f.seen))
	for key := range f.seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	payload = binary.BigEndian.AppendUint32(payload, uint32(len(keys)))
	for _, key := range keys {
		payload = binary.BigEndian.AppendUint32(payload, uint32(len(key)))
		payload = append(payload, key...)
	}

	out := make([]byte, 0, len(snapshotMagic)+4+len(payload)+4)
	out = append(out, snapshotMagic...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(payload)))
	out = append(out, payload...)
	out = binary.BigEndian.AppendUint32(out, crc32.Checksum(out, crc32cTable))
	return out, nil
}

func (f *ProxyHeaderFence) Restore(data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	trusted, stats, tlvs, seen, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	f.trusted = trusted
	f.stats = stats
	f.tlvs = tlvs
	f.seen = seen
	return nil
}

func (f *ProxyHeaderFence) trustedLocked(remote netip.Addr) bool {
	if !validRemote(remote) {
		return false
	}
	for _, prefix := range f.trusted {
		if prefix.Contains(remote) {
			return true
		}
	}
	return false
}

func (f *ProxyHeaderFence) parseV1Locked(line []byte) (Addr, error) {
	if len(line) > f.cfg.MaxHeaderBytes {
		return Addr{}, ErrHeaderTooLong
	}
	if !bytes.HasSuffix(line, []byte("\r\n")) {
		return Addr{}, ErrMalformedHeader
	}

	body := line[:len(line)-2]
	if bytes.ContainsAny(body, "\r\n") {
		return Addr{}, ErrMalformedHeader
	}
	fields := bytes.Fields(body)
	if len(fields) < 2 || !bytes.Equal(fields[0], []byte("PROXY")) {
		return Addr{}, ErrMalformedHeader
	}

	var family string
	switch string(fields[1]) {
	case "TCP4":
		family = FamilyInet
	case "TCP6":
		family = FamilyInet6
	default:
		return Addr{}, ErrUnsupportedFamily
	}
	if len(fields) != 6 {
		return Addr{}, ErrMalformedHeader
	}

	source, ok := parseV1Addr(fields[2], family)
	if !ok {
		return Addr{}, ErrMalformedHeader
	}
	dest, ok := parseV1Addr(fields[3], family)
	if !ok {
		return Addr{}, ErrMalformedHeader
	}
	sourcePort, ok := parsePort(fields[4])
	if !ok {
		return Addr{}, ErrMalformedHeader
	}
	destPort, ok := parsePort(fields[5])
	if !ok {
		return Addr{}, ErrMalformedHeader
	}

	return Addr{
		Family:     family,
		Transport:  TransportStream,
		Source:     source,
		Dest:       dest,
		SourcePort: sourcePort,
		DestPort:   destPort,
	}, nil
}

func (f *ProxyHeaderFence) parseV2Locked(pkt []byte) (Addr, []TLV, int, bool, error) {
	if len(pkt) > f.cfg.MaxHeaderBytes {
		return Addr{}, nil, 0, false, ErrHeaderTooLong
	}
	if len(pkt) < 16 {
		return Addr{}, nil, 0, false, ErrMalformedHeader
	}
	if !bytes.Equal(pkt[:len(v2Signature)], v2Signature) {
		return Addr{}, nil, 0, false, ErrMalformedHeader
	}

	versionCommand := pkt[12]
	if versionCommand>>4 != 2 {
		return Addr{}, nil, 0, false, ErrMalformedHeader
	}
	command := versionCommand & 0x0f
	if command != v2LocalCommand && command != v2ProxyCommand {
		return Addr{}, nil, 0, false, ErrMalformedHeader
	}

	bodyLen := int(binary.BigEndian.Uint16(pkt[14:16]))
	headerLen := 16 + bodyLen
	if len(pkt) != headerLen {
		return Addr{}, nil, 0, false, ErrMalformedHeader
	}

	body := pkt[16:headerLen]
	result := Addr{
		Family:    FamilyUnspec,
		Transport: FamilyUnspec,
	}
	if command == v2LocalCommand {
		return result, nil, headerLen, false, nil
	}

	family, transport := decodeV2FamilyTransport(pkt[13])
	result.Family = family
	result.Transport = transport

	tlvStart := 0
	switch family {
	case FamilyInet:
		if len(body) < 12 {
			return Addr{}, nil, 0, false, ErrMalformedHeader
		}
		result.Source = netip.AddrFrom4([4]byte(body[0:4]))
		result.Dest = netip.AddrFrom4([4]byte(body[4:8]))
		result.SourcePort = binary.BigEndian.Uint16(body[8:10])
		result.DestPort = binary.BigEndian.Uint16(body[10:12])
		tlvStart = 12
	case FamilyInet6:
		if len(body) < 36 {
			return Addr{}, nil, 0, false, ErrMalformedHeader
		}
		result.Source = netip.AddrFrom16([16]byte(body[0:16]))
		result.Dest = netip.AddrFrom16([16]byte(body[16:32]))
		result.SourcePort = binary.BigEndian.Uint16(body[32:34])
		result.DestPort = binary.BigEndian.Uint16(body[34:36])
		tlvStart = 36
	default:
		if pkt[13]>>4 != 0 {
			return result, nil, headerLen, false, nil
		}
	}

	tlvs, checksumFailed, err := f.parseTLVsLocked(pkt, tlvStart)
	if err != nil {
		return Addr{}, nil, 0, checksumFailed, err
	}
	return result, tlvs, headerLen, false, nil
}

func (f *ProxyHeaderFence) parseTLVsLocked(pkt []byte, tlvStart int) ([]TLV, bool, error) {
	remaining := pkt[16+tlvStart:]
	capacity := min(len(remaining)/2, f.cfg.MaxTLVs)
	if capacity < 0 {
		capacity = 0
	}
	tlvs := make([]TLV, 0, capacity)

	for len(remaining) > 0 {
		if len(remaining) < 2 {
			return nil, false, ErrMalformedHeader
		}
		length := int(remaining[1])
		if length > f.cfg.MaxTLVBytes {
			return nil, false, ErrTLVLimit
		}
		if len(remaining) < 2+length {
			return nil, false, ErrMalformedHeader
		}
		if len(tlvs) >= f.cfg.MaxTLVs {
			return nil, false, ErrTLVLimit
		}

		value := append([]byte(nil), remaining[2:2+length]...)
		tlvs = append(tlvs, TLV{
			Type:   remaining[0],
			Length: length,
			Value:  value,
		})

		if remaining[0] == tlvTypeCRC32C {
			if length != 4 {
				return nil, false, ErrMalformedHeader
			}
			checksumOffset := 16 + tlvStart + (len(pkt[16+tlvStart:]) - len(remaining)) + 2
			want := binary.BigEndian.Uint32(value)
			if !validV2Checksum(pkt, checksumOffset, want) {
				return nil, true, ErrMalformedHeader
			}
		}

		remaining = remaining[2+length:]
	}

	return tlvs, false, nil
}

func (f *ProxyHeaderFence) acceptV1Locked(remote netip.Addr, id string, raw []byte) (Conn, error) {
	end := bytes.Index(raw, []byte("\r\n"))
	if end < 0 {
		f.stats.Rejected++
		return Conn{}, ErrMalformedHeader
	}
	headerEnd := end + 2

	addr, err := f.parseV1Locked(raw[:headerEnd])
	if err != nil {
		f.stats.Rejected++
		return Conn{}, err
	}

	f.seen[id] = struct{}{}
	f.stats.Accepted++
	f.stats.ParsedHeaders++
	f.tlvs = nil
	return Conn{
		ID:      id,
		Remote:  remote,
		Source:  addr.Source,
		Parsed:  true,
		Version: VersionV1,
		Payload: cloneBytes(raw[headerEnd:]),
	}, nil
}

func (f *ProxyHeaderFence) acceptV2Locked(remote netip.Addr, id string, raw []byte) (Conn, error) {
	if len(raw) < 16 {
		f.stats.Rejected++
		return Conn{}, ErrMalformedHeader
	}

	bodyLen := int(binary.BigEndian.Uint16(raw[14:16]))
	headerLen := 16 + bodyLen
	if headerLen > f.cfg.MaxHeaderBytes {
		f.stats.Rejected++
		return Conn{}, ErrHeaderTooLong
	}
	if len(raw) < headerLen {
		f.stats.Rejected++
		return Conn{}, ErrMalformedHeader
	}

	addr, tlvs, _, checksumFailed, err := f.parseV2Locked(raw[:headerLen])
	if err != nil {
		if checksumFailed {
			f.seen[id] = struct{}{}
			f.stats.Accepted++
			f.stats.Rejected++
			f.stats.PassThrough++
			return Conn{
				ID:      id,
				Remote:  remote,
				Source:  remote,
				Parsed:  false,
				Payload: cloneBytes(raw[headerLen:]),
			}, nil
		}
		f.stats.Rejected++
		return Conn{}, err
	}

	source := addr.Source
	if !source.IsValid() {
		source = remote
	}
	f.seen[id] = struct{}{}
	f.stats.Accepted++
	f.stats.ParsedHeaders++
	f.tlvs = cloneTLVs(tlvs)
	return Conn{
		ID:      id,
		Remote:  remote,
		Source:  source,
		Parsed:  true,
		Version: VersionV2,
		TLVs:    cloneTLVs(tlvs),
		Payload: cloneBytes(raw[headerLen:]),
	}, nil
}

func (f *ProxyHeaderFence) passThroughLocked(remote netip.Addr, id string, raw []byte) Conn {
	return Conn{
		ID:      id,
		Remote:  remote,
		Source:  remote,
		Payload: cloneBytes(raw),
	}
}

func validPrefix(prefix netip.Prefix) bool {
	if !prefix.IsValid() || prefix.Addr().Zone() != "" {
		return false
	}
	return prefix.Bits() >= 0 && prefix.Bits() <= prefix.Addr().BitLen()
}

func validRemote(remote netip.Addr) bool {
	return remote.IsValid() && remote.Zone() == "" && !remote.IsUnspecified()
}

func parseV1Addr(value []byte, family string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(string(value))
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	switch family {
	case FamilyInet:
		if !addr.Is4() {
			return netip.Addr{}, false
		}
	case FamilyInet6:
		if !addr.Is6() || addr.Is4In6() {
			return netip.Addr{}, false
		}
	default:
		return netip.Addr{}, false
	}
	return addr, true
}

func parsePort(value []byte) (uint16, bool) {
	if len(value) == 0 {
		return 0, false
	}
	for _, b := range value {
		if b < '0' || b > '9' {
			return 0, false
		}
	}
	port, err := strconv.ParseUint(string(value), 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(port), true
}

func decodeV2FamilyTransport(value byte) (string, string) {
	var family string
	switch value >> 4 {
	case 0x1:
		family = FamilyInet
	case 0x2:
		family = FamilyInet6
	default:
		family = FamilyUnspec
	}

	var transport string
	switch value & 0x0f {
	case 0x1:
		transport = TransportStream
	case 0x2:
		transport = TransportDgram
	default:
		transport = FamilyUnspec
	}
	return family, transport
}

func validV2Checksum(pkt []byte, checksumOffset int, want uint32) bool {
	if checksumOffset < 0 || checksumOffset+4 > len(pkt) {
		return false
	}
	copyForChecksum := append([]byte(nil), pkt...)
	clear(copyForChecksum[checksumOffset : checksumOffset+4])
	return crc32.Checksum(copyForChecksum, crc32cTable) == want
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value...)
}

func cloneTLVs(tlvs []TLV) []TLV {
	if tlvs == nil {
		return nil
	}
	out := make([]TLV, len(tlvs))
	for i, tlv := range tlvs {
		out[i] = TLV{
			Type:   tlv.Type,
			Length: tlv.Length,
			Value:  cloneBytes(tlv.Value),
		}
	}
	return out
}

func decodeSnapshot(data []byte) ([]netip.Prefix, FenceStats, []TLV, map[string]struct{}, error) {
	fail := func() ([]netip.Prefix, FenceStats, []TLV, map[string]struct{}, error) {
		return nil, FenceStats{}, nil, nil, ErrBadSnapshot
	}

	if len(data) < len(snapshotMagic)+8 || len(data) > snapshotMaxBytes {
		return fail()
	}
	if string(data[:len(snapshotMagic)]) != snapshotMagic {
		return fail()
	}

	payloadLen := int(binary.BigEndian.Uint32(data[len(snapshotMagic) : len(snapshotMagic)+4]))
	if payloadLen < 0 || len(data) != len(snapshotMagic)+4+payloadLen+4 {
		return fail()
	}
	payloadEnd := len(snapshotMagic) + 4 + payloadLen
	wantCRC := binary.BigEndian.Uint32(data[payloadEnd:])
	if crc32.Checksum(data[:payloadEnd], crc32cTable) != wantCRC {
		return fail()
	}

	payload := data[len(snapshotMagic)+4 : payloadEnd]
	offset := 0
	readUint8 := func() (uint8, bool) {
		if offset+1 > len(payload) {
			return 0, false
		}
		value := payload[offset]
		offset++
		return value, true
	}
	readUint32 := func() (uint32, bool) {
		if offset+4 > len(payload) {
			return 0, false
		}
		value := binary.BigEndian.Uint32(payload[offset : offset+4])
		offset += 4
		return value, true
	}
	readUint64 := func() (uint64, bool) {
		if offset+8 > len(payload) {
			return 0, false
		}
		value := binary.BigEndian.Uint64(payload[offset : offset+8])
		offset += 8
		return value, true
	}
	readBytes := func(length int) ([]byte, bool) {
		if length < 0 || offset+length > len(payload) {
			return nil, false
		}
		value := payload[offset : offset+length]
		offset += length
		return value, true
	}

	prefixCount, ok := readUint32()
	if !ok || uint64(prefixCount) > uint64(len(payload)) {
		return fail()
	}
	trusted := make([]netip.Prefix, 0, int(prefixCount))
	for i := uint32(0); i < prefixCount; i++ {
		bits, ok := readUint8()
		if !ok {
			return fail()
		}
		addrLen, ok := readUint8()
		if !ok {
			return fail()
		}
		raw, ok := readBytes(int(addrLen))
		if !ok {
			return fail()
		}

		var addr netip.Addr
		switch addrLen {
		case 4:
			addr = netip.AddrFrom4([4]byte(raw))
		case 16:
			addr = netip.AddrFrom16([16]byte(raw))
		default:
			return fail()
		}
		prefix := netip.PrefixFrom(addr, int(bits))
		if !validPrefix(prefix) {
			return fail()
		}
		trusted = append(trusted, prefix.Masked())
	}

	accepted, ok := readUint64()
	if !ok {
		return fail()
	}
	rejected, ok := readUint64()
	if !ok {
		return fail()
	}
	parsedHeaders, ok := readUint64()
	if !ok {
		return fail()
	}
	passThrough, ok := readUint64()
	if !ok {
		return fail()
	}
	maxInt := uint64(math.MaxInt)
	if accepted > maxInt || rejected > maxInt || parsedHeaders > maxInt || passThrough > maxInt {
		return fail()
	}
	stats := FenceStats{
		Accepted:      int(accepted),
		Rejected:      int(rejected),
		ParsedHeaders: int(parsedHeaders),
		PassThrough:   int(passThrough),
	}

	tlvCount, ok := readUint32()
	if !ok || uint64(tlvCount) > uint64(len(payload)) {
		return fail()
	}
	tlvs := make([]TLV, 0, int(tlvCount))
	for i := uint32(0); i < tlvCount; i++ {
		typ, ok := readUint8()
		if !ok {
			return fail()
		}
		length, ok := readUint32()
		if !ok || uint64(length) > uint64(len(payload)) {
			return fail()
		}
		value, ok := readBytes(int(length))
		if !ok {
			return fail()
		}
		tlvs = append(tlvs, TLV{
			Type:   typ,
			Length: int(length),
			Value:  cloneBytes(value),
		})
	}

	seenCount, ok := readUint32()
	if !ok || uint64(seenCount) > uint64(len(payload)) {
		return fail()
	}
	seen := make(map[string]struct{}, int(seenCount))
	for i := uint32(0); i < seenCount; i++ {
		length, ok := readUint32()
		if !ok || uint64(length) > uint64(len(payload)) {
			return fail()
		}
		value, ok := readBytes(int(length))
		if !ok {
			return fail()
		}
		seen[string(value)] = struct{}{}
	}

	if offset != len(payload) {
		return fail()
	}
	return trusted, stats, tlvs, seen, nil
}
