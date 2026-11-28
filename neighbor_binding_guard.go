package task

import (
	"errors"
	"net/netip"
	"time"
)

var errNotImplemented = errors.New("not implemented")

type State string

const (
	StateReachable  State = "reachable"
	StateStale      State = "stale"
	StateProbe      State = "probe"
	StateQuarantine State = "quarantine"
)

var (
	ErrInvalidBinding  = errors.New("invalid binding")
	ErrStaticConflict  = errors.New("static binding conflict")
	ErrIfaceLimit      = errors.New("interface binding limit reached")
	ErrMacLimit        = errors.New("address limit per link address reached")
	ErrQuarantineLimit = errors.New("quarantine limit reached")
	ErrNotFound        = errors.New("binding not found")
	ErrNotProbeable    = errors.New("binding is not awaiting probe")
	ErrBadSnapshot     = errors.New("invalid snapshot")
)

type GuardConfig struct {
	ReachableTTL        time.Duration
	StaleTTL            time.Duration
	MaxMigrations       int
	MigrationWindow     time.Duration
	MaxBindingsPerIface int
	MaxAddressesPerMAC  int
	MaxQuarantine       int
}

type Binding struct {
	IP         netip.Addr
	MAC        string
	Iface      string
	State      State
	Static     bool
	Migrations int
	UpdatedAt  time.Time
}

type GuardStats struct {
	Total       int
	Static      int
	Dynamic     int
	Quarantined int
	Conflicts   int
}

type NeighborBindingGuard struct {
	cfg GuardConfig
	now time.Time
}

func NewNeighborBindingGuard(cfg GuardConfig) *NeighborBindingGuard {
	return &NeighborBindingGuard{cfg: cfg}
}

func (g *NeighborBindingGuard) SetNow(now time.Time) {
	g.now = now
}

func (g *NeighborBindingGuard) AddStatic(ip netip.Addr, mac string, iface string) error {
	return errNotImplemented
}

func (g *NeighborBindingGuard) Learn(ip netip.Addr, mac, iface string) (State, error) {
	return "", errNotImplemented
}

func (g *NeighborBindingGuard) Lookup(ip netip.Addr) (Binding, bool) {
	return Binding{}, false
}

func (g *NeighborBindingGuard) Quarantine(ip netip.Addr) error {
	return errNotImplemented
}

func (g *NeighborBindingGuard) Release(ip netip.Addr) error {
	return errNotImplemented
}

func (g *NeighborBindingGuard) Probe(ip netip.Addr, reachable bool) error {
	return errNotImplemented
}

func (g *NeighborBindingGuard) Age(now time.Time) int {
	return 0
}

func (g *NeighborBindingGuard) Stats() GuardStats {
	return GuardStats{}
}

func (g *NeighborBindingGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *NeighborBindingGuard) Restore(data []byte) error {
	return errNotImplemented
}
