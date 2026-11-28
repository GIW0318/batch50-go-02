package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	MethodNoAuth   uint8 = 0x00
	MethodUserPass uint8 = 0x02
)

const (
	AssocConnect = "connect"
	AssocUDP     = "udp"
)

const (
	StatePending = "pending"
	StateActive  = "active"
	StatePaused  = "paused"
	StateClosed  = "closed"
)

var (
	ErrNoAcceptableMethod = errors.New("no acceptable authentication method")
	ErrHandshakeOrder     = errors.New("handshake step out of order")
	ErrAuthRejected       = errors.New("authentication rejected")
	ErrAddressInvalid     = errors.New("invalid address")
	ErrAddressType        = errors.New("unsupported address type")
	ErrAssociationLimit   = errors.New("association limit reached")
	ErrTargetLimit        = errors.New("udp target limit reached")
	ErrAssocNotFound      = errors.New("association not found")
	ErrAssocClosed        = errors.New("association closed")
	ErrAssocExpired       = errors.New("association lease expired")
	ErrNotUDPAssociation  = errors.New("association is not udp")
	ErrBadSnapshot        = errors.New("invalid snapshot")
)

type LedgerConfig struct {
	RequireAuth     bool
	Users           map[string]string
	MaxAssocPerUser int
	MaxUDPTargets   int
	LeaseTTL        time.Duration
}

type Method struct {
	Code uint8
	Name string
}

type Addr struct {
	Type byte
	Host string
	Port uint16
}

type Assoc struct {
	ID        string
	Kind      string
	State     string
	User      string
	Client    Addr
	Target    Addr
	ExpiresAt time.Time
}

type AssocState struct {
	ID        string
	Kind      string
	State     string
	Targets   int
	ExpiresAt time.Time
}

type LedgerStats struct {
	Users   int
	Connect int
	UDP     int
	Closed  int
}

type Socks5AssociationLedger struct {
	cfg LedgerConfig
	now time.Time
}

func NewSocks5AssociationLedger(cfg LedgerConfig) *Socks5AssociationLedger {
	return &Socks5AssociationLedger{cfg: cfg}
}

func (l *Socks5AssociationLedger) SetNow(now time.Time) {
	l.now = now
}

func (l *Socks5AssociationLedger) Greet(methods []byte) (Method, error) {
	return Method{}, errNotImplemented
}

func (l *Socks5AssociationLedger) Authenticate(user, pass string) error {
	return errNotImplemented
}

func (l *Socks5AssociationLedger) Connect(addr Addr) (Assoc, error) {
	return Assoc{}, errNotImplemented
}

func (l *Socks5AssociationLedger) AssociateUDP(addr Addr) (Assoc, error) {
	return Assoc{}, errNotImplemented
}

func (l *Socks5AssociationLedger) Forward(assocID string, pkt []byte) error {
	return errNotImplemented
}

func (l *Socks5AssociationLedger) Close(assocID string) error {
	return errNotImplemented
}

func (l *Socks5AssociationLedger) State(assocID string) AssocState {
	return AssocState{}
}

func (l *Socks5AssociationLedger) Reap(now time.Time) int {
	return 0
}

func (l *Socks5AssociationLedger) Stats() LedgerStats {
	return LedgerStats{}
}

func (l *Socks5AssociationLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *Socks5AssociationLedger) Restore(data []byte) error {
	return errNotImplemented
}
