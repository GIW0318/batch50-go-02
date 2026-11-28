package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-vuln-01"
)

func archiveDefaults() impl.Budget {
	return impl.Budget{MaxEntries: 16, MaxBytes: 1 << 20, MaxRatio: 50}
}

func archiveLimits() impl.Limits {
	return impl.Limits{MaxEntries: 16, MaxBytes: 1 << 20, MaxRatio: 50}
}

func fileEntry(name string, size, compressed int64) impl.Entry {
	return impl.Entry{Name: name, Kind: impl.EntryKindFile, Size: size, CompressedSize: compressed}
}

func auditedArchive(t *testing.T, entries []impl.Entry) *impl.ArchiveTraversalAuditor {
	t.Helper()
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	if err := auditor.OpenArchive("arc-1", entries, archiveLimits()); err != nil {
		t.Fatalf("OpenArchive failed: %v", err)
	}
	if _, err := auditor.Audit(); err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	return auditor
}

func TestOpenArchiveRejectsBlankID(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	err := auditor.OpenArchive("   ", []impl.Entry{fileEntry("a.txt", 4, 4)}, archiveLimits())
	if !errors.Is(err, impl.ErrBlankArchiveID) {
		t.Fatalf("blank archive id error = %v, want ErrBlankArchiveID", err)
	}
}

func TestOpenArchiveRejectsEmptyEntries(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	err := auditor.OpenArchive("arc-empty", nil, archiveLimits())
	if !errors.Is(err, impl.ErrNoEntries) {
		t.Fatalf("empty archive error = %v, want ErrNoEntries", err)
	}
}

func TestOpenArchiveRejectsEntryCountOverLimit(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	entries := []impl.Entry{
		fileEntry("a.txt", 1, 1),
		fileEntry("b.txt", 1, 1),
		fileEntry("c.txt", 1, 1),
	}
	limits := impl.Limits{MaxEntries: 2, MaxBytes: 1 << 20, MaxRatio: 50}
	err := auditor.OpenArchive("arc-many", entries, limits)
	if !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("entry count error = %v, want ErrEntryLimit", err)
	}
}

func TestOpenArchiveRejectsByteBudget(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	entries := []impl.Entry{
		fileEntry("a.bin", 60, 60),
		fileEntry("b.bin", 60, 60),
	}
	limits := impl.Limits{MaxEntries: 16, MaxBytes: 100, MaxRatio: 1000}
	err := auditor.OpenArchive("arc-bytes", entries, limits)
	if !errors.Is(err, impl.ErrByteBudget) {
		t.Fatalf("byte budget error = %v, want ErrByteBudget", err)
	}
}

func TestOpenArchiveRejectsRatioBudget(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	entries := []impl.Entry{fileEntry("bomb.bin", 10000, 100)}
	limits := impl.Limits{MaxEntries: 16, MaxBytes: 1 << 20, MaxRatio: 10}
	err := auditor.OpenArchive("arc-ratio", entries, limits)
	if !errors.Is(err, impl.ErrRatioBudget) {
		t.Fatalf("ratio budget error = %v, want ErrRatioBudget", err)
	}
}

func TestNormalizeCollapsesDotSegments(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	got, err := auditor.Normalize("a/./b//c/../d")
	if err != nil {
		t.Fatalf("Normalize returned error: %v", err)
	}
	if got != "a/b/d" {
		t.Fatalf("Normalize result = %q, want %q", got, "a/b/d")
	}
}

func TestNormalizeRejectsUnsafeNames(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	cases := []struct {
		name string
		want error
	}{
		{"../../etc/passwd", impl.ErrTraversal},
		{"/etc/passwd", impl.ErrBadName},
		{"C:/Windows/system32", impl.ErrBadName},
		{"a\\b.txt", impl.ErrBadName},
		{"logs/app.log.", impl.ErrBadName},
	}
	for _, tc := range cases {
		if _, err := auditor.Normalize(tc.name); !errors.Is(err, tc.want) {
			t.Fatalf("Normalize(%q) error = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestCheckAllowsRegularFile(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	verdict, err := auditor.Check(fileEntry("var//log/./app.log", 12, 6))
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if !verdict.Allowed {
		t.Fatalf("regular file rejected with reason %q", verdict.Reason)
	}
	if verdict.Normalized != "var/log/app.log" {
		t.Fatalf("normalized name = %q, want %q", verdict.Normalized, "var/log/app.log")
	}
	if verdict.Reason != impl.ReasonOK {
		t.Fatalf("reason = %q, want %q", verdict.Reason, impl.ReasonOK)
	}
}

func TestCheckRejectsSymlinkEscape(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	verdict, err := auditor.Check(impl.Entry{
		Name:       "data/link",
		Kind:       impl.EntryKindSymlink,
		LinkTarget: "../../etc/shadow",
	})
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if verdict.Allowed {
		t.Fatal("symlink escaping the archive root was allowed")
	}
	if verdict.Reason != impl.ReasonSymlinkEscape {
		t.Fatalf("reason = %q, want %q", verdict.Reason, impl.ReasonSymlinkEscape)
	}
}

func TestAuditSortsEntriesAndCounts(t *testing.T) {
	entries := []impl.Entry{
		fileEntry("z/last.txt", 5, 5),
		fileEntry("a//first.txt", 7, 7),
		fileEntry("m/mid.txt", 3, 3),
	}
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	if err := auditor.OpenArchive("arc-1", entries, archiveLimits()); err != nil {
		t.Fatalf("OpenArchive failed: %v", err)
	}
	report, err := auditor.Audit()
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if report.ArchiveID != "arc-1" {
		t.Fatalf("report archive id = %q, want %q", report.ArchiveID, "arc-1")
	}
	if report.Allowed != 3 || report.Rejected != 0 {
		t.Fatalf("counts = allowed:%d rejected:%d, want 3/0", report.Allowed, report.Rejected)
	}
	if report.TotalBytes != 15 {
		t.Fatalf("total bytes = %d, want 15", report.TotalBytes)
	}
	if math.Abs(report.Ratio-1.0) > 1e-9 {
		t.Fatalf("ratio = %v, want 1.0", report.Ratio)
	}
	if len(report.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(report.Entries))
	}
	wantOrder := []string{"a/first.txt", "m/mid.txt", "z/last.txt"}
	for i, want := range wantOrder {
		if report.Entries[i].Normalized != want {
			t.Fatalf("entry %d = %q, want %q", i, report.Entries[i].Normalized, want)
		}
	}
}

func TestAuditIsIdempotent(t *testing.T) {
	auditor := auditedArchive(t, []impl.Entry{
		fileEntry("b.txt", 2, 2),
		fileEntry("a.txt", 3, 3),
	})
	first, err := auditor.Audit()
	if err != nil {
		t.Fatalf("second Audit failed: %v", err)
	}
	second, err := auditor.Audit()
	if err != nil {
		t.Fatalf("third Audit failed: %v", err)
	}
	if first.Allowed != 2 || second.Allowed != 2 {
		t.Fatalf("allowed counts = %d/%d, want 2/2", first.Allowed, second.Allowed)
	}
	if len(second.Entries) != len(first.Entries) {
		t.Fatalf("entry counts differ: %d vs %d", len(first.Entries), len(second.Entries))
	}
	if first.ArchiveID != second.ArchiveID || second.ArchiveID != "arc-1" {
		t.Fatalf("archive ids = %q/%q, want arc-1", first.ArchiveID, second.ArchiveID)
	}
}

func TestCommitRequiresAudit(t *testing.T) {
	auditor := impl.NewArchiveTraversalAuditor(archiveDefaults())
	entries := []impl.Entry{fileEntry("a.txt", 1, 1)}
	if err := auditor.OpenArchive("arc-1", entries, archiveLimits()); err != nil {
		t.Fatalf("OpenArchive failed: %v", err)
	}
	err := auditor.Commit([]string{"a.txt"})
	if !errors.Is(err, impl.ErrNotAudited) {
		t.Fatalf("commit before audit error = %v, want ErrNotAudited", err)
	}
}

func TestCommitRejectsUnknownEntry(t *testing.T) {
	auditor := auditedArchive(t, []impl.Entry{fileEntry("a.txt", 1, 1)})
	err := auditor.Commit([]string{"ghost.txt"})
	if !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("commit unknown entry error = %v, want ErrUnknownEntry", err)
	}
}

func TestCommitAllowsSingleConcurrentWinner(t *testing.T) {
	auditor := auditedArchive(t, []impl.Entry{
		fileEntry("a.txt", 1, 1),
		fileEntry("b.txt", 1, 1),
	})
	plan := []string{"a.txt", "b.txt"}
	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			errs[idx] = auditor.Commit(plan)
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	conflicts := 0
	for _, err := range errs {
		if err == nil {
			successes++
			continue
		}
		if errors.Is(err, impl.ErrAlreadyCommitted) {
			conflicts++
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent commit results = %d success, %d conflict, want 1/1", successes, conflicts)
	}
}

func TestSnapshotRestoreKeepsAuditAndBudget(t *testing.T) {
	auditor := auditedArchive(t, []impl.Entry{
		fileEntry("a.txt", 4, 2),
		fileEntry("b.txt", 6, 3),
	})
	if err := auditor.SetBudget(impl.Budget{MaxEntries: 8, MaxBytes: 1 << 20, MaxRatio: 20}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	data, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	restored := impl.NewArchiveTraversalAuditor(archiveDefaults())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	report, err := restored.Audit()
	if err != nil {
		t.Fatalf("Audit after restore failed: %v", err)
	}
	if report.ArchiveID != "arc-1" || report.Allowed != 2 || report.TotalBytes != 10 {
		t.Fatalf("restored report = %+v, want arc-1 with 2 allowed and 10 bytes", report)
	}
	reason, err := restored.Explain("a.txt")
	if err != nil {
		t.Fatalf("Explain after restore failed: %v", err)
	}
	if reason != impl.ReasonOK {
		t.Fatalf("restored reason = %q, want %q", reason, impl.ReasonOK)
	}
}
