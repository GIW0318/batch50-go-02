package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-data-crawl2-01"
)

var sitemapClock = time.Date(2026, 11, 20, 8, 30, 0, 0, time.UTC)

func sitemapLimits() impl.SitemapLimits {
	return impl.SitemapLimits{
		MaxURLsPerFile:      100,
		MaxBytesPerFile:     10000,
		MaxEntries:          100,
		MaxFiles:            100,
		MaxIndexDepth:       3,
		IndexEntriesPerFile: 100,
	}
}

func sitemapURL(i int) string {
	return fmt.Sprintf("https://shop.example/item/%d", i)
}

func addSitemapURLs(t *testing.T, s *impl.SitemapIndexSplitter, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		if err := s.Add(sitemapURL(i), sitemapClock, 0.5); err != nil {
			t.Fatalf("add url %d failed: %v", i, err)
		}
	}
}

func sitemapFingerprint(files []impl.SitemapFile) string {
	out := ""
	for _, f := range files {
		out += fmt.Sprintf("%s|%d|%s|%d|", f.Name, f.Level, f.Parent, f.Bytes)
		for _, u := range f.URLs {
			out += u + ","
		}
		out += ";"
	}
	return out
}

func TestAddRejectsBlankAndDuplicate(t *testing.T) {
	s := impl.NewSitemapIndexSplitter(sitemapLimits())

	if err := s.Add("   ", sitemapClock, 0.5); !errors.Is(err, impl.ErrBlankURL) {
		t.Fatalf("blank url error = %v, want ErrBlankURL", err)
	}
	if err := s.Add(sitemapURL(1), sitemapClock, 0.5); err != nil {
		t.Fatalf("first add failed: %v", err)
	}
	if err := s.Add(sitemapURL(1), sitemapClock, 0.9); !errors.Is(err, impl.ErrDuplicateURL) {
		t.Fatalf("duplicate url error = %v, want ErrDuplicateURL", err)
	}
	if got := s.EntryCount(); got != 1 {
		t.Fatalf("entry count = %d, want 1", got)
	}
}

func TestAddRejectsInvalidLimits(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 0
	s := impl.NewSitemapIndexSplitter(limits)

	if err := s.Add(sitemapURL(1), sitemapClock, 0.5); !errors.Is(err, impl.ErrInvalidLimits) {
		t.Fatalf("invalid limits error = %v, want ErrInvalidLimits", err)
	}
	if got := s.EntryCount(); got != 0 {
		t.Fatalf("entry count after rejected add = %d, want 0", got)
	}
}

func TestAddEnforcesEntryLimit(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxEntries = 2
	s := impl.NewSitemapIndexSplitter(limits)

	addSitemapURLs(t, s, 2)
	if err := s.Add(sitemapURL(3), sitemapClock, 0.5); !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("over entry limit error = %v, want ErrEntryLimit", err)
	}
	if got := s.EntryCount(); got != 2 {
		t.Fatalf("entry count = %d, want 2", got)
	}
}

func TestPlanSplitsByCountLimit(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 2
	limits.IndexEntriesPerFile = 2
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 5)

	report, err := s.Plan()
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if report.FileCount != 3 {
		t.Fatalf("file count = %d, want 3", report.FileCount)
	}
	if report.URLCount != 5 {
		t.Fatalf("url count = %d, want 5", report.URLCount)
	}
	wantBytes := 0
	for i := 1; i <= 5; i++ {
		wantBytes += len(sitemapURL(i)) + 64
	}
	if report.TotalBytes != wantBytes {
		t.Fatalf("total bytes = %d, want %d", report.TotalBytes, wantBytes)
	}
}

func TestPlanSplitsByByteLimit(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 100
	limits.MaxBytesPerFile = 100
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 4)

	report, err := s.Plan()
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if report.FileCount != 4 {
		t.Fatalf("file count = %d, want 4 when every entry fills one file", report.FileCount)
	}
	wantBytes := 0
	for i := 1; i <= 4; i++ {
		wantBytes += len(sitemapURL(i)) + 64
	}
	if report.TotalBytes != wantBytes {
		t.Fatalf("total bytes = %d, want %d", report.TotalBytes, wantBytes)
	}
}

func TestSplitIsDeterministic(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 3
	limits.IndexEntriesPerFile = 2
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 7)

	if _, err := s.Split(); err != nil {
		t.Fatalf("first split failed: %v", err)
	}
	first := sitemapFingerprint(s.Files())
	firstCount := s.FileCount()

	if _, err := s.Split(); err != nil {
		t.Fatalf("second split failed: %v", err)
	}
	second := sitemapFingerprint(s.Files())
	if firstCount != s.FileCount() {
		t.Fatalf("file count changed between splits: %d then %d", firstCount, s.FileCount())
	}
	if first != second {
		t.Fatalf("split output is not deterministic:\nfirst  = %s\nsecond = %s", first, second)
	}
}

func TestSplitAssignsSequentialNames(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 2
	limits.IndexEntriesPerFile = 2
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 5)

	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}
	files := s.Files()
	if len(files) < 3 {
		t.Fatalf("files = %d, want at least 3", len(files))
	}
	if files[0].Name != "sitemap-00001.xml" {
		t.Fatalf("first data file = %q, want sitemap-00001.xml", files[0].Name)
	}
	if files[1].Name != "sitemap-00002.xml" {
		t.Fatalf("second data file = %q, want sitemap-00002.xml", files[1].Name)
	}
	index := s.Index()
	if len(index) != 3 {
		t.Fatalf("index files = %d, want 3", len(index))
	}
	if index[len(index)-1] != "sitemap-index-0003.xml" {
		t.Fatalf("root index = %q, want sitemap-index-0003.xml", index[len(index)-1])
	}
}

func TestNestedIndexCountsReported(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 2
	limits.IndexEntriesPerFile = 3
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 7)

	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}
	report, err := s.Plan()
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if report.FileCount != 4 {
		t.Fatalf("data file count = %d, want 4", report.FileCount)
	}
	if report.IndexCount != 3 {
		t.Fatalf("index file count = %d, want 3", report.IndexCount)
	}
	if report.Depth != 2 {
		t.Fatalf("index depth = %d, want 2", report.Depth)
	}
}

func TestValidateRejectsModifiedRegression(t *testing.T) {
	limits := sitemapLimits()
	limits.IndexEntriesPerFile = 3
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 3)

	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("fresh split should validate: %v", err)
	}
	index := s.Index()
	root := index[len(index)-1]
	if err := s.Stamp(root, sitemapClock.Add(-2*time.Hour)); err != nil {
		t.Fatalf("stamp root index failed: %v", err)
	}
	if err := s.Validate(); !errors.Is(err, impl.ErrIndexModifiedTooNew) {
		t.Fatalf("modified regression error = %v, want ErrIndexModifiedTooNew", err)
	}
}

func TestValidateBeforeSplitRejected(t *testing.T) {
	s := impl.NewSitemapIndexSplitter(sitemapLimits())
	addSitemapURLs(t, s, 2)

	if err := s.Validate(); !errors.Is(err, impl.ErrNotSplit) {
		t.Fatalf("validate before split error = %v, want ErrNotSplit", err)
	}
	if got := s.FileCount(); got != 0 {
		t.Fatalf("file count = %d, want 0 before split", got)
	}
}

func TestFileEntriesRejectsUnknownFile(t *testing.T) {
	s := impl.NewSitemapIndexSplitter(sitemapLimits())
	addSitemapURLs(t, s, 1)
	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}

	if _, err := s.FileEntries("sitemap-99999.xml"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("unknown file error = %v, want ErrUnknownFile", err)
	}
}

func TestFileEntriesKeepsRegistrationOrder(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 2
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 3)
	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}

	first, err := s.FileEntries("sitemap-00001.xml")
	if err != nil {
		t.Fatalf("first file entries failed: %v", err)
	}
	wantFirst := []string{sitemapURL(1), sitemapURL(2)}
	if len(first) != len(wantFirst) || first[0] != wantFirst[0] || first[1] != wantFirst[1] {
		t.Fatalf("first file entries = %v, want %v", first, wantFirst)
	}
	second, err := s.FileEntries("sitemap-00002.xml")
	if err != nil {
		t.Fatalf("second file entries failed: %v", err)
	}
	if len(second) != 1 || second[0] != sitemapURL(3) {
		t.Fatalf("second file entries = %v, want [%s]", second, sitemapURL(3))
	}
}

func TestRemoveUnknownEntry(t *testing.T) {
	s := impl.NewSitemapIndexSplitter(sitemapLimits())
	addSitemapURLs(t, s, 1)

	if err := s.Remove("https://shop.example/missing"); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("remove unknown entry error = %v, want ErrUnknownEntry", err)
	}
	if got := s.EntryCount(); got != 1 {
		t.Fatalf("entry count = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxURLsPerFile = 2
	s := impl.NewSitemapIndexSplitter(limits)
	addSitemapURLs(t, s, 4)
	if _, err := s.Split(); err != nil {
		t.Fatalf("split failed: %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewSitemapIndexSplitter(impl.SitemapLimits{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if restored.EntryCount() != s.EntryCount() {
		t.Fatalf("restored entries = %d, want %d", restored.EntryCount(), s.EntryCount())
	}
	if restored.FileCount() != s.FileCount() {
		t.Fatalf("restored files = %d, want %d", restored.FileCount(), s.FileCount())
	}
	if got, want := restored.Index(), s.Index(); len(got) != len(want) {
		t.Fatalf("restored index files = %v, want %v", got, want)
	}

	before := restored.EntryCount()
	if err := restored.Restore([]byte("not-a-sitemap-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.EntryCount(); got != before {
		t.Fatalf("entry count after corrupt restore = %d, want %d", got, before)
	}
}

func TestConcurrentAddSerialized(t *testing.T) {
	limits := sitemapLimits()
	limits.MaxEntries = 64
	s := impl.NewSitemapIndexSplitter(limits)

	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 1; i <= 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.Add(sitemapURL(i), sitemapClock, 0.5); err != nil {
				errs <- fmt.Errorf("add %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent add failed: %v", err)
	}
	if got := s.EntryCount(); got != 32 {
		t.Fatalf("entry count = %d, want 32", got)
	}
}
