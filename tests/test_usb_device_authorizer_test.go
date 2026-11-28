package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-sys2-04"
)

var usbNow = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

func usbLimits() impl.Limits {
	return impl.Limits{
		MaxGrantsPerPort:   2,
		MaxGrantsPerTenant: 4,
		MaxTTL:             30 * time.Minute,
	}
}

func usbDevice() impl.Device {
	return impl.Device{
		Tenant:         "tenant-alpha",
		VendorID:       "1d6b",
		ProductID:      "0104",
		Serial:         "SN-1001",
		InterfaceClass: 8,
		PortPath:       "1-2.3",
		Fingerprint:    "fp-1001",
	}
}

func mustAddRule(t *testing.T, a *impl.UsbDeviceAuthorizer, rule impl.Rule) {
	t.Helper()
	if err := a.AddRule(rule); err != nil {
		t.Fatalf("AddRule(%q) failed: %v", rule.ID, err)
	}
}

func TestAddRuleValidatesFields(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())

	if err := a.AddRule(impl.Rule{ID: "  ", Action: impl.ActionAllow, VendorID: "1d6b"}); !errors.Is(err, impl.ErrBlankRule) {
		t.Fatalf("blank rule id error = %v, want ErrBlankRule", err)
	}
	if err := a.AddRule(impl.Rule{ID: "r-bad", Action: "deny", VendorID: "1d6b"}); !errors.Is(err, impl.ErrBadAction) {
		t.Fatalf("bad action error = %v, want ErrBadAction", err)
	}
	if err := a.AddRule(impl.Rule{ID: "r-open", Action: impl.ActionAllow}); !errors.Is(err, impl.ErrRuleNoMatcher) {
		t.Fatalf("empty matcher error = %v, want ErrRuleNoMatcher", err)
	}
	mustAddRule(t, a, impl.Rule{ID: "r-dup", Action: impl.ActionAllow, VendorID: "1d6b"})
	if err := a.AddRule(impl.Rule{ID: "r-dup", Action: impl.ActionBlock, VendorID: "1d6b"}); !errors.Is(err, impl.ErrDuplicateRule) {
		t.Fatalf("duplicate rule error = %v, want ErrDuplicateRule", err)
	}
}

func TestRemoveRuleNotFound(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	if err := a.RemoveRule("r-missing"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("remove missing rule error = %v, want ErrRuleNotFound", err)
	}
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b", ProductID: "0104"})
	if err := a.RemoveRule("r-allow"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if d := a.Evaluate(usbDevice()); d.Allowed {
		t.Fatalf("device allowed after rule removal: %+v", d)
	}
}

func TestEvaluateDeniesWithoutPolicy(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())

	d := a.Evaluate(usbDevice())
	if d.Allowed {
		t.Fatalf("decision = %+v, want denial", d)
	}
	if d.Reason != impl.ReasonNoPolicy {
		t.Fatalf("reason = %q, want %q", d.Reason, impl.ReasonNoPolicy)
	}
	if d.RuleID != "" {
		t.Fatalf("rule id = %q, want empty", d.RuleID)
	}
}

func TestEvaluateAllowRuleMatches(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b", ProductID: "0104"})

	d := a.Evaluate(usbDevice())
	if !d.Allowed || d.RuleID != "r-allow" || d.Reason != impl.ReasonPolicyAllow {
		t.Fatalf("decision = %+v, want allow by r-allow", d)
	}
}

func TestBlockOverridesAllow(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b"})
	mustAddRule(t, a, impl.Rule{ID: "r-block", Action: impl.ActionBlock, VendorID: "1d6b", Serial: "SN-1001"})

	d := a.Evaluate(usbDevice())
	if d.Allowed {
		t.Fatalf("decision = %+v, want block to win", d)
	}
	if d.RuleID != "r-block" || d.Reason != impl.ReasonPolicyBlock {
		t.Fatalf("decision = %+v, want block rule r-block", d)
	}
}

func TestSerialMatchRequired(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	mustAddRule(t, a, impl.Rule{ID: "r-serial", Action: impl.ActionAllow, Serial: "SN-1001"})

	other := usbDevice()
	other.Serial = ""
	if d := a.Evaluate(other); d.Allowed {
		t.Fatalf("device without serial matched a serial rule: %+v", d)
	}
	if d := a.Evaluate(usbDevice()); !d.Allowed || d.RuleID != "r-serial" {
		t.Fatalf("device with serial = %+v, want allow by r-serial", d)
	}
}

func TestPortPathMatchRequired(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	mustAddRule(t, a, impl.Rule{ID: "r-port", Action: impl.ActionAllow, PortPath: "1-2.3"})

	moved := usbDevice()
	moved.PortPath = "1-2.4"
	if d := a.Evaluate(moved); d.Allowed {
		t.Fatalf("device on another port matched a port rule: %+v", d)
	}
	if d := a.Evaluate(usbDevice()); !d.Allowed || d.RuleID != "r-port" {
		t.Fatalf("device on the pinned port = %+v, want allow by r-port", d)
	}
}

func TestGrantTempAllowsDevice(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)

	ticket, err := a.GrantTemp(usbDevice(), 10*time.Minute)
	if err != nil {
		t.Fatalf("GrantTemp failed: %v", err)
	}
	if ticket.ID == "" {
		t.Fatal("GrantTemp returned an empty ticket id")
	}
	d := a.Evaluate(usbDevice())
	if !d.Allowed || d.Reason != impl.ReasonTempGrant {
		t.Fatalf("decision = %+v, want allow by temporary grant", d)
	}
	if d.Ticket != ticket.ID {
		t.Fatalf("decision ticket = %q, want %q", d.Ticket, ticket.ID)
	}
}

func TestGrantTempEnforcesTTLAndPortLimit(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(impl.Limits{MaxGrantsPerPort: 1, MaxGrantsPerTenant: 4, MaxTTL: 30 * time.Minute})
	a.SetNow(usbNow)

	if _, err := a.GrantTemp(usbDevice(), 0); !errors.Is(err, impl.ErrBadTTL) {
		t.Fatalf("zero ttl error = %v, want ErrBadTTL", err)
	}
	if _, err := a.GrantTemp(usbDevice(), time.Hour); !errors.Is(err, impl.ErrTTLTooLong) {
		t.Fatalf("long ttl error = %v, want ErrTTLTooLong", err)
	}
	if _, err := a.GrantTemp(usbDevice(), time.Minute); err != nil {
		t.Fatalf("first GrantTemp failed: %v", err)
	}
	second := usbDevice()
	second.Fingerprint = "fp-2002"
	if _, err := a.GrantTemp(second, time.Minute); !errors.Is(err, impl.ErrGrantLimit) {
		t.Fatalf("port grant limit error = %v, want ErrGrantLimit", err)
	}
}

func TestGrantTempValidatesDeviceAndTenantCap(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(impl.Limits{MaxGrantsPerPort: 4, MaxGrantsPerTenant: 1, MaxTTL: 30 * time.Minute})
	a.SetNow(usbNow)

	blank := usbDevice()
	blank.Fingerprint = "   "
	if _, err := a.GrantTemp(blank, time.Minute); !errors.Is(err, impl.ErrBlankDevice) {
		t.Fatalf("blank fingerprint error = %v, want ErrBlankDevice", err)
	}
	if _, err := a.GrantTemp(usbDevice(), time.Minute); err != nil {
		t.Fatalf("first GrantTemp failed: %v", err)
	}
	other := usbDevice()
	other.Fingerprint = "fp-3003"
	other.PortPath = "1-2.5"
	if _, err := a.GrantTemp(other, time.Minute); !errors.Is(err, impl.ErrTenantGrantLimit) {
		t.Fatalf("tenant grant limit error = %v, want ErrTenantGrantLimit", err)
	}
}

func TestRevokeTicket(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)

	if err := a.Revoke("ticket-missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("revoke missing ticket error = %v, want ErrTicketNotFound", err)
	}
	ticket, err := a.GrantTemp(usbDevice(), time.Minute)
	if err != nil {
		t.Fatalf("GrantTemp failed: %v", err)
	}
	if err := a.Revoke(ticket.ID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if d := a.Evaluate(usbDevice()); d.Allowed {
		t.Fatalf("device still allowed after revoke: %+v", d)
	}
}

func TestHotplugRemoveInvalidatesGrant(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)
	if _, err := a.GrantTemp(usbDevice(), 10*time.Minute); err != nil {
		t.Fatalf("GrantTemp failed: %v", err)
	}

	a.Hotplug(impl.Event{Action: impl.EventRemove, Device: usbDevice()})
	if d := a.Evaluate(usbDevice()); d.Allowed {
		t.Fatalf("device allowed after unplug: %+v", d)
	}
}

func TestHotplugInsertProducesDecisionAndAudit(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b"})

	decisions := a.Hotplug(impl.Event{Action: impl.EventAdd, Device: usbDevice()})
	if len(decisions) != 1 {
		t.Fatalf("insert decisions = %d, want 1", len(decisions))
	}
	if !decisions[0].Allowed || decisions[0].RuleID != "r-allow" {
		t.Fatalf("insert decision = %+v, want allow by r-allow", decisions[0])
	}
	tail := a.AuditTail(1)
	if len(tail) != 1 {
		t.Fatalf("audit tail length = %d, want 1", len(tail))
	}
	if !tail[0].Allowed || tail[0].Action != impl.EventAdd || tail[0].PortPath != "1-2.3" {
		t.Fatalf("audit entry = %+v, want an allowed insert on 1-2.3", tail[0])
	}
}

func TestAuditTailCapsEntries(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b"})

	for i := 0; i < 3; i++ {
		dev := usbDevice()
		dev.Fingerprint = "fp-" + string(rune('a'+i))
		a.Hotplug(impl.Event{Action: impl.EventAdd, Device: dev})
	}
	tail := a.AuditTail(2)
	if len(tail) != 2 {
		t.Fatalf("AuditTail(2) length = %d, want 2", len(tail))
	}
	if tail[1].Seq <= tail[0].Seq {
		t.Fatalf("audit sequence not increasing: %+v", tail)
	}
	all := a.AuditTail(100)
	if len(all) != 3 {
		t.Fatalf("AuditTail(100) length = %d, want 3", len(all))
	}
}

func TestSnapshotRestoreKeepsRulesAndGrants(t *testing.T) {
	a := impl.NewUsbDeviceAuthorizer(usbLimits())
	a.SetNow(usbNow)
	mustAddRule(t, a, impl.Rule{ID: "r-allow", Action: impl.ActionAllow, VendorID: "1d6b", ProductID: "0104"})
	ticket, err := a.GrantTemp(usbDevice(), 10*time.Minute)
	if err != nil {
		t.Fatalf("GrantTemp failed: %v", err)
	}

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	b := impl.NewUsbDeviceAuthorizer(usbLimits())
	b.SetNow(usbNow)
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	d := b.Evaluate(usbDevice())
	if !d.Allowed || d.Ticket != ticket.ID {
		t.Fatalf("restored decision = %+v, want the temporary grant %q", d, ticket.ID)
	}

	if err := b.Restore([]byte("<<<bad>>>")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if d := b.Evaluate(usbDevice()); !d.Allowed {
		t.Fatalf("corrupt Restore destroyed grant state: %+v", d)
	}
}
