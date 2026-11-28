package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-vuln-05"
)

func takeoverBudget() impl.Budget {
	return impl.Budget{MaxHops: 8, MaxResolutions: 64, MaxRecords: 64, MaxProviders: 8}
}

func zoneRecords() []impl.Record {
	return []impl.Record{
		{Name: "www.example.com", Type: impl.RecordCNAME, Value: "edge.cdn.example.com"},
		{Name: "edge.cdn.example.com", Type: impl.RecordA, Value: "192.0.2.10"},
	}
}

func loadedAuditor(t *testing.T, records []impl.Record) *impl.SubdomainTakeoverAuditor {
	t.Helper()
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if err := auditor.LoadZone("example.com", records); err != nil {
		t.Fatalf("LoadZone failed: %v", err)
	}
	return auditor
}

func TestLoadZoneRejectsBlankZone(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if err := auditor.LoadZone("  ", zoneRecords()); !errors.Is(err, impl.ErrBlankZone) {
		t.Fatalf("blank zone error = %v, want ErrBlankZone", err)
	}
}

func TestLoadZoneRejectsEmptyRecords(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if err := auditor.LoadZone("example.com", nil); !errors.Is(err, impl.ErrNoRecords) {
		t.Fatalf("empty records error = %v, want ErrNoRecords", err)
	}
}

func TestLoadZoneRejectsBadRecordType(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	records := []impl.Record{{Name: "mail.example.com", Type: "MX", Value: "mail.example.net"}}
	if err := auditor.LoadZone("example.com", records); !errors.Is(err, impl.ErrBadRecordType) {
		t.Fatalf("bad record type error = %v, want ErrBadRecordType", err)
	}
}

func TestLoadZoneRejectsRecordOutsideZone(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	records := []impl.Record{{Name: "www.other.example", Type: impl.RecordA, Value: "192.0.2.1"}}
	if err := auditor.LoadZone("example.com", records); !errors.Is(err, impl.ErrBadRecordName) {
		t.Fatalf("outside zone error = %v, want ErrBadRecordName", err)
	}
}

func TestLoadZoneRejectsRecordLimit(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(impl.Budget{MaxHops: 8, MaxResolutions: 64, MaxRecords: 2, MaxProviders: 8})
	records := []impl.Record{
		{Name: "a.example.com", Type: impl.RecordA, Value: "192.0.2.1"},
		{Name: "b.example.com", Type: impl.RecordA, Value: "192.0.2.2"},
		{Name: "c.example.com", Type: impl.RecordA, Value: "192.0.2.3"},
	}
	if err := auditor.LoadZone("example.com", records); !errors.Is(err, impl.ErrRecordLimit) {
		t.Fatalf("record limit error = %v, want ErrRecordLimit", err)
	}
}

func TestResolveRequiresLoadedZone(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if _, err := auditor.Resolve("www.example.com"); !errors.Is(err, impl.ErrUnknownZone) {
		t.Fatalf("resolve without zone error = %v, want ErrUnknownZone", err)
	}
}

func TestResolveFollowsCnameToAddress(t *testing.T) {
	auditor := loadedAuditor(t, zoneRecords())
	chain, err := auditor.Resolve("www.example.com")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if chain.Terminal != "edge.cdn.example.com" {
		t.Fatalf("terminal = %q, want %q", chain.Terminal, "edge.cdn.example.com")
	}
	if len(chain.Hops) != 2 || chain.Hops[0] != "www.example.com" || chain.Hops[1] != "edge.cdn.example.com" {
		t.Fatalf("hops = %v, want www then edge", chain.Hops)
	}
	if chain.Status != impl.StatusResolved {
		t.Fatalf("chain status = %q, want %q", chain.Status, impl.StatusResolved)
	}
}

func TestResolveDetectsCnameLoop(t *testing.T) {
	records := []impl.Record{
		{Name: "a.example.com", Type: impl.RecordCNAME, Value: "b.example.com"},
		{Name: "b.example.com", Type: impl.RecordCNAME, Value: "a.example.com"},
	}
	auditor := loadedAuditor(t, records)
	if _, err := auditor.Resolve("a.example.com"); !errors.Is(err, impl.ErrCnameLoop) {
		t.Fatalf("loop error = %v, want ErrCnameLoop", err)
	}
}

func TestAuditFindsDanglingProvider(t *testing.T) {
	records := []impl.Record{{Name: "shop.example.com", Type: impl.RecordCNAME, Value: "shop.vendor.example.net"}}
	auditor := loadedAuditor(t, records)
	if err := auditor.SetProvider("vendor", []string{"vendor.example.net"}, []string{"vendor-404"}); err != nil {
		t.Fatalf("SetProvider failed: %v", err)
	}
	finding, err := auditor.Audit("shop.example.com")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if finding.Status != impl.StatusDangling {
		t.Fatalf("status = %q, want %q", finding.Status, impl.StatusDangling)
	}
	if finding.Provider != "vendor" {
		t.Fatalf("provider = %q, want vendor", finding.Provider)
	}
	if finding.Target != "shop.vendor.example.net" {
		t.Fatalf("target = %q, want shop.vendor.example.net", finding.Target)
	}
}

func TestAuditMarksResolvedTargetSafe(t *testing.T) {
	records := []impl.Record{{Name: "ok.example.com", Type: impl.RecordA, Value: "192.0.2.20"}}
	auditor := loadedAuditor(t, records)
	finding, err := auditor.Audit("ok.example.com")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if finding.Status != impl.StatusSafe {
		t.Fatalf("status = %q, want %q", finding.Status, impl.StatusSafe)
	}
	if finding.Provider != "" {
		t.Fatalf("provider = %q, want empty", finding.Provider)
	}
}

func TestAuditMarksUnknownTargetUncertain(t *testing.T) {
	records := []impl.Record{{Name: "ghost.example.com", Type: impl.RecordCNAME, Value: "nowhere.unknown.example"}}
	auditor := loadedAuditor(t, records)
	finding, err := auditor.Audit("ghost.example.com")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if finding.Status != impl.StatusUncertain {
		t.Fatalf("status = %q, want %q", finding.Status, impl.StatusUncertain)
	}
}

func TestSetProviderRejectsDuplicateAndBlank(t *testing.T) {
	auditor := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if err := auditor.SetProvider("  ", []string{"vendor.example.net"}, nil); !errors.Is(err, impl.ErrBlankProvider) {
		t.Fatalf("blank provider error = %v, want ErrBlankProvider", err)
	}
	if err := auditor.SetProvider("vendor", []string{"vendor.example.net"}, []string{"vendor-404"}); err != nil {
		t.Fatalf("first SetProvider failed: %v", err)
	}
	if err := auditor.SetProvider("vendor", []string{"vendor.example.net"}, nil); !errors.Is(err, impl.ErrProviderExists) {
		t.Fatalf("duplicate provider error = %v, want ErrProviderExists", err)
	}
}

func TestScanSortsAndCounts(t *testing.T) {
	records := []impl.Record{
		{Name: "c.example.com", Type: impl.RecordCNAME, Value: "c.vendor.example.net"},
		{Name: "a.example.com", Type: impl.RecordA, Value: "192.0.2.1"},
		{Name: "b.example.com", Type: impl.RecordCNAME, Value: "nowhere.unknown.example"},
	}
	auditor := loadedAuditor(t, records)
	if err := auditor.SetProvider("vendor", []string{"vendor.example.net"}, nil); err != nil {
		t.Fatalf("SetProvider failed: %v", err)
	}
	report, err := auditor.Scan()
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if len(report.Findings) != 3 {
		t.Fatalf("findings = %d, want 3", len(report.Findings))
	}
	wantOrder := []string{"a.example.com", "b.example.com", "c.example.com"}
	for i, want := range wantOrder {
		if report.Findings[i].Name != want {
			t.Fatalf("finding[%d] = %q, want %q", i, report.Findings[i].Name, want)
		}
	}
	if report.Dangling != 1 || report.Safe != 1 || report.Uncertain != 1 {
		t.Fatalf("counts = dangling:%d safe:%d uncertain:%d, want 1/1/1", report.Dangling, report.Safe, report.Uncertain)
	}
	if report.Findings[2].Provider != "vendor" {
		t.Fatalf("dangling provider = %q, want vendor", report.Findings[2].Provider)
	}
}

func TestSuppressRequiresKnownNameAndReason(t *testing.T) {
	records := []impl.Record{{Name: "shop.example.com", Type: impl.RecordCNAME, Value: "shop.vendor.example.net"}}
	auditor := loadedAuditor(t, records)
	if err := auditor.Suppress("shop.example.com", "  "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank reason error = %v, want ErrBlankReason", err)
	}
	if err := auditor.Suppress("ghost.example.com", "accepted"); !errors.Is(err, impl.ErrUnknownName) {
		t.Fatalf("unknown name error = %v, want ErrUnknownName", err)
	}
	if err := auditor.Suppress("shop.example.com", "accepted by owner"); err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	if err := auditor.Suppress("shop.example.com", "again"); !errors.Is(err, impl.ErrAlreadySuppressed) {
		t.Fatalf("duplicate suppress error = %v, want ErrAlreadySuppressed", err)
	}
}

func TestSnapshotRestoreKeepsProviderAndSuppression(t *testing.T) {
	records := []impl.Record{
		{Name: "shop.example.com", Type: impl.RecordCNAME, Value: "shop.vendor.example.net"},
		{Name: "blog.example.com", Type: impl.RecordCNAME, Value: "blog.vendor.example.net"},
	}
	auditor := loadedAuditor(t, records)
	if err := auditor.SetProvider("vendor", []string{"vendor.example.net"}, []string{"vendor-404"}); err != nil {
		t.Fatalf("SetProvider failed: %v", err)
	}
	if _, err := auditor.Audit("shop.example.com"); err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if err := auditor.Suppress("shop.example.com", "accepted by owner"); err != nil {
		t.Fatalf("Suppress failed: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	restored := impl.NewSubdomainTakeoverAuditor(takeoverBudget())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	finding, err := restored.Audit("blog.example.com")
	if err != nil {
		t.Fatalf("Audit after restore failed: %v", err)
	}
	if finding.Status != impl.StatusDangling || finding.Provider != "vendor" {
		t.Fatalf("restored finding = %+v, want dangling with provider vendor", finding)
	}
	if err := restored.Suppress("shop.example.com", "again"); !errors.Is(err, impl.ErrAlreadySuppressed) {
		t.Fatalf("restored duplicate suppress error = %v, want ErrAlreadySuppressed", err)
	}
}
