package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Rule actions.
const (
	ActionAllow = "allow"
	ActionBlock = "block"
)

// Decision reasons.
const (
	ReasonPolicyAllow = "policy_allow"
	ReasonPolicyBlock = "policy_block"
	ReasonNoPolicy    = "no_policy"
	ReasonTempGrant   = "temp_grant"
)

// Hotplug event actions.
const (
	EventAdd    = "add"
	EventRemove = "remove"
)

var (
	ErrBlankRule        = errors.New("rule id is required")
	ErrBadAction        = errors.New("rule action is not supported")
	ErrRuleNoMatcher    = errors.New("rule has no matcher")
	ErrDuplicateRule    = errors.New("rule already exists")
	ErrRuleNotFound     = errors.New("rule not found")
	ErrBlankDevice      = errors.New("device fingerprint is required")
	ErrBadTTL           = errors.New("grant ttl must be positive")
	ErrTTLTooLong       = errors.New("grant ttl exceeds the limit")
	ErrGrantLimit       = errors.New("temporary grant limit reached per port")
	ErrTenantGrantLimit = errors.New("temporary grant limit reached per tenant")
	ErrTicketNotFound   = errors.New("grant ticket not found")
	ErrBadSnapshot      = errors.New("invalid usb policy snapshot")
)

// Limits caps concurrent grants and the temporary window.
type Limits struct {
	MaxGrantsPerPort   int
	MaxGrantsPerTenant int
	MaxTTL             time.Duration
}

// Rule is one admission policy entry.
type Rule struct {
	ID             string `json:"id"`
	Tenant         string `json:"tenant"`
	Action         string `json:"action"`
	VendorID       string `json:"vendor_id"`
	ProductID      string `json:"product_id"`
	Serial         string `json:"serial"`
	InterfaceClass int    `json:"interface_class"`
	PortPath       string `json:"port_path"`
}

// Device is one USB device as seen on a physical port.
type Device struct {
	Tenant         string `json:"tenant"`
	VendorID       string `json:"vendor_id"`
	ProductID      string `json:"product_id"`
	Serial         string `json:"serial"`
	InterfaceClass int    `json:"interface_class"`
	PortPath       string `json:"port_path"`
	Fingerprint    string `json:"fingerprint"`
}

// Decision is the admission verdict for one device.
type Decision struct {
	Allowed bool   `json:"allowed"`
	RuleID  string `json:"rule_id"`
	Reason  string `json:"reason"`
	Ticket  string `json:"ticket"`
}

// Ticket is one temporary admission grant.
type Ticket struct {
	ID          string    `json:"id"`
	Tenant      string    `json:"tenant"`
	Fingerprint string    `json:"fingerprint"`
	PortPath    string    `json:"port_path"`
	ExpiresAt   time.Time `json:"expires_at"`
	Revoked     bool      `json:"revoked"`
}

// Event is one hotplug notification.
type Event struct {
	Action string `json:"action"`
	Device Device `json:"device"`
}

// Entry is one audit record.
type Entry struct {
	Seq      int64  `json:"seq"`
	Action   string `json:"action"`
	PortPath string `json:"port_path"`
	RuleID   string `json:"rule_id"`
	Allowed  bool   `json:"allowed"`
}

// UsbDeviceAuthorizer matches policies and tracks temporary grants.
type UsbDeviceAuthorizer struct {
	mu      sync.Mutex
	limits  Limits
	now     time.Time
	rules   map[string]*Rule
	order   []string
	grants  map[string]*Ticket
	present map[string]string
	audit   []Entry
	seq     int64
}

func NewUsbDeviceAuthorizer(limits Limits) *UsbDeviceAuthorizer {
	return &UsbDeviceAuthorizer{
		limits:  limits,
		rules:   map[string]*Rule{},
		grants:  map[string]*Ticket{},
		present: map[string]string{},
	}
}

func (a *UsbDeviceAuthorizer) SetNow(now time.Time) {}

func (a *UsbDeviceAuthorizer) AddRule(rule Rule) error {
	return errNotImplemented
}

func (a *UsbDeviceAuthorizer) RemoveRule(id string) error {
	return errNotImplemented
}

func (a *UsbDeviceAuthorizer) Evaluate(dev Device) Decision {
	return Decision{}
}

func (a *UsbDeviceAuthorizer) GrantTemp(dev Device, ttl time.Duration) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (a *UsbDeviceAuthorizer) Revoke(ticket string) error {
	return errNotImplemented
}

func (a *UsbDeviceAuthorizer) Hotplug(ev Event) []Decision {
	return nil
}

func (a *UsbDeviceAuthorizer) AuditTail(n int) []Entry {
	return nil
}

func (a *UsbDeviceAuthorizer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *UsbDeviceAuthorizer) Restore(data []byte) error {
	return errNotImplemented
}
