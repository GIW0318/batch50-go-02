package task

import (
	"errors"
	"net/netip"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg FenceConfig
}

func NewProxyHeaderFence(cfg FenceConfig) *ProxyHeaderFence {
	return &ProxyHeaderFence{cfg: cfg}
}

func (f *ProxyHeaderFence) SetTrusted(cidrs []netip.Prefix) error {
	return errNotImplemented
}

func (f *ProxyHeaderFence) Trusted(remote netip.Addr) bool {
	return false
}

func (f *ProxyHeaderFence) ParseV1(line []byte) (Addr, error) {
	return Addr{}, errNotImplemented
}

func (f *ProxyHeaderFence) ParseV2(pkt []byte) (Addr, error) {
	return Addr{}, errNotImplemented
}

func (f *ProxyHeaderFence) Accept(remote netip.Addr, raw []byte) (Conn, error) {
	return Conn{}, errNotImplemented
}

func (f *ProxyHeaderFence) TLVs() []TLV {
	return nil
}

func (f *ProxyHeaderFence) Stats() FenceStats {
	return FenceStats{}
}

func (f *ProxyHeaderFence) Reset() error {
	return errNotImplemented
}

func (f *ProxyHeaderFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (f *ProxyHeaderFence) Restore(data []byte) error {
	return errNotImplemented
}
