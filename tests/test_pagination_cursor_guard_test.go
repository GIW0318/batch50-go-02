package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl-03"
)

func cursorOptions() impl.Options {
	return impl.Options{Version: 3, Snapshot: 11, PageSize: 2, MaxPages: 6, MaxItems: 32}
}

func openedGuard(t *testing.T, dataset string, opts impl.Options) (*impl.PaginationCursorGuard, impl.Cursor) {
	t.Helper()
	g := impl.NewPaginationCursorGuard()
	cur, err := g.Open(dataset, opts)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dataset, err)
	}
	return g, cur
}

func keysOf(t *testing.T, page impl.Page, keys ...string) impl.Page {
	t.Helper()
	items := make([]impl.Item, 0, len(keys))
	for _, k := range keys {
		items = append(items, impl.Item{Key: k, Value: "value-" + k})
	}
	page.Items = items
	return page
}

func TestOpenRejectsInvalidOptions(t *testing.T) {
	g := impl.NewPaginationCursorGuard()
	if _, err := g.Open("  ", cursorOptions()); !errors.Is(err, impl.ErrBlankDataset) {
		t.Fatalf("blank dataset error = %v, want ErrBlankDataset", err)
	}
	badSize := cursorOptions()
	badSize.PageSize = 0
	if _, err := g.Open("orders", badSize); !errors.Is(err, impl.ErrInvalidPageSize) {
		t.Fatalf("page size error = %v, want ErrInvalidPageSize", err)
	}
	badVersion := cursorOptions()
	badVersion.Version = 0
	if _, err := g.Open("orders", badVersion); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("version error = %v, want ErrInvalidVersion", err)
	}
}

func TestOpenReturnsBoundCursor(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	if cur.ID == "" {
		t.Fatal("Open returned an empty cursor id")
	}
	if cur.Dataset != "orders" || cur.Version != 3 || cur.Snapshot != 11 || cur.Index != 0 {
		t.Fatalf("cursor = %+v, want dataset orders version 3 snapshot 11 index 0", cur)
	}
	if err := g.Validate(cur.ID); err != nil {
		t.Fatalf("Validate for a fresh cursor failed: %v", err)
	}
}

func TestValidateRejectsForeignDataset(t *testing.T) {
	g, first := openedGuard(t, "orders", cursorOptions())
	second, err := g.Open("invoices", cursorOptions())
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	if err := g.Validate(first.ID); !errors.Is(err, impl.ErrForeignDataset) {
		t.Fatalf("foreign cursor error = %v, want ErrForeignDataset", err)
	}
	if err := g.Validate(second.ID); err != nil {
		t.Fatalf("active cursor rejected: %v", err)
	}
}

func TestValidateRejectsStaleSnapshot(t *testing.T) {
	g, old := openedGuard(t, "orders", cursorOptions())
	newer := cursorOptions()
	newer.Snapshot = 12
	fresh, err := g.Open("orders", newer)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if err := g.Validate(old.ID); !errors.Is(err, impl.ErrStaleSnapshot) {
		t.Fatalf("stale cursor error = %v, want ErrStaleSnapshot", err)
	}
	if err := g.Validate(fresh.ID); err != nil {
		t.Fatalf("new cursor rejected: %v", err)
	}
}

func TestUnknownCursorIsRejected(t *testing.T) {
	g, _ := openedGuard(t, "orders", cursorOptions())
	if err := g.Validate("cursor-missing"); !errors.Is(err, impl.ErrUnknownCursor) {
		t.Fatalf("Validate missing cursor error = %v, want ErrUnknownCursor", err)
	}
	if _, err := g.Next("cursor-missing"); !errors.Is(err, impl.ErrUnknownCursor) {
		t.Fatalf("Next missing cursor error = %v, want ErrUnknownCursor", err)
	}
}

func TestNextIssuesSequentialPages(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())

	page1, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("first Next failed: %v", err)
	}
	if page1.Index != 1 || page1.ID == "" || page1.Cursor != cur.ID {
		t.Fatalf("first page = %+v, want index 1 bound to cursor %q", page1, cur.ID)
	}
	added, err := g.Accept(keysOf(t, page1, "a", "b"))
	if err != nil {
		t.Fatalf("Accept first page failed: %v", err)
	}
	if added.Page != 1 || added.Items != 2 || added.Duplicates != 0 {
		t.Fatalf("first Added = %+v, want page 1 with two new items", added)
	}

	page2, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("second Next failed: %v", err)
	}
	if page2.Index != 2 || page2.ID == page1.ID {
		t.Fatalf("second page = %+v, want index 2 with a new page id", page2)
	}
}

func TestAcceptRejectsMismatchedPage(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	page, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	forged := keysOf(t, page, "a", "b")
	forged.ID = "page-forged"
	if _, err := g.Accept(forged); !errors.Is(err, impl.ErrPageMismatch) {
		t.Fatalf("forged page error = %v, want ErrPageMismatch", err)
	}
	if stats := g.Stats(); stats.Pages != 0 || stats.Items != 0 {
		t.Fatalf("rejected page changed stats: %+v", stats)
	}
}

func TestAcceptRejectsSkippedIndex(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	page, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	jumped := keysOf(t, page, "a", "b")
	jumped.Index = 3
	if _, err := g.Accept(jumped); !errors.Is(err, impl.ErrPageSkip) {
		t.Fatalf("skipped page error = %v, want ErrPageSkip", err)
	}
	if stats := g.Stats(); stats.Items != 0 {
		t.Fatalf("skipped page was recorded: %+v", stats)
	}
}

func TestAcceptDuplicatePageIsIdempotent(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	page, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page, "a", "b")); err != nil {
		t.Fatalf("first Accept failed: %v", err)
	}
	added, err := g.Accept(keysOf(t, page, "a", "b"))
	if err != nil {
		t.Fatalf("duplicate Accept failed: %v", err)
	}
	if added.Items != 0 || added.Duplicates != 2 || added.Page != 1 {
		t.Fatalf("duplicate Added = %+v, want page 1 with two duplicates and no new items", added)
	}
	stats := g.Stats()
	if stats.Pages != 1 || stats.Items != 2 {
		t.Fatalf("stats after duplicate Accept = %+v, want one page and two items", stats)
	}
}

func TestAcceptRejectsBlankItemKey(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	page, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	page.Items = []impl.Item{{Key: "good", Value: "v"}, {Key: "   ", Value: "v"}}
	if _, err := g.Accept(page); !errors.Is(err, impl.ErrBlankItemKey) {
		t.Fatalf("blank key error = %v, want ErrBlankItemKey", err)
	}
	if stats := g.Stats(); stats.Items != 0 || stats.Pages != 0 {
		t.Fatalf("rejected page changed stats: %+v", stats)
	}
}

func TestAcceptEnforcesPageLimit(t *testing.T) {
	opts := cursorOptions()
	opts.MaxPages = 2
	g, cur := openedGuard(t, "orders", opts)

	batches := [][]string{{"a", "b"}, {"c", "d"}}
	for i, keys := range batches {
		page, err := g.Next(cur.ID)
		if err != nil {
			t.Fatalf("Next page %d failed: %v", i+1, err)
		}
		if _, err := g.Accept(keysOf(t, page, keys...)); err != nil {
			t.Fatalf("Accept page %d failed: %v", i+1, err)
		}
	}
	if _, err := g.Next(cur.ID); !errors.Is(err, impl.ErrPageLimit) {
		t.Fatalf("Next past page limit error = %v, want ErrPageLimit", err)
	}
}

func TestAcceptEnforcesItemLimit(t *testing.T) {
	opts := cursorOptions()
	opts.PageSize = 2
	opts.MaxItems = 3
	opts.MaxPages = 5
	g, cur := openedGuard(t, "orders", opts)

	page1, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next page 1 failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page1, "a", "b")); err != nil {
		t.Fatalf("Accept page 1 failed: %v", err)
	}
	page2, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next page 2 failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page2, "c", "d")); !errors.Is(err, impl.ErrItemLimit) {
		t.Fatalf("overflow page error = %v, want ErrItemLimit", err)
	}
	if stats := g.Stats(); stats.Items != 2 || stats.Pages != 1 {
		t.Fatalf("stats after rejected overflow = %+v, want one page and two items", stats)
	}
}

func TestCompleteAfterShortPage(t *testing.T) {
	opts := cursorOptions()
	opts.PageSize = 3
	g, cur := openedGuard(t, "orders", opts)

	if g.Complete() {
		t.Fatal("fresh cursor reported complete")
	}
	page1, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next page 1 failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page1, "a", "b", "c")); err != nil {
		t.Fatalf("Accept page 1 failed: %v", err)
	}
	if g.Complete() {
		t.Fatal("full page must not be treated as the end of the feed")
	}
	page2, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next page 2 failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page2, "d")); err != nil {
		t.Fatalf("Accept page 2 failed: %v", err)
	}
	if !g.Complete() {
		t.Fatal("short page should finish the collection")
	}
}

func TestSetPageSizeRejectsNonPositive(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	if err := g.SetPageSize(0); !errors.Is(err, impl.ErrInvalidPageSize) {
		t.Fatalf("zero page size error = %v, want ErrInvalidPageSize", err)
	}
	if err := g.SetPageSize(-4); !errors.Is(err, impl.ErrInvalidPageSize) {
		t.Fatalf("negative page size error = %v, want ErrInvalidPageSize", err)
	}
	if err := g.SetPageSize(4); err != nil {
		t.Fatalf("valid SetPageSize failed: %v", err)
	}
	page, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next after SetPageSize failed: %v", err)
	}
	if page.Index != 1 {
		t.Fatalf("next page index = %d, want 1", page.Index)
	}
}

func TestSnapshotRestoreRejectsCorrupt(t *testing.T) {
	g, cur := openedGuard(t, "orders", cursorOptions())
	page1, err := g.Next(cur.ID)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	if _, err := g.Accept(keysOf(t, page1, "a", "b")); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewPaginationCursorGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := restored.Stats()
	if after.Pages != before.Pages || after.Items != before.Items || after.NextIndex != before.NextIndex {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	if err := restored.Validate(cur.ID); err != nil {
		t.Fatalf("restored cursor rejected: %v", err)
	}

	if err := restored.Restore([]byte("definitely-not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := restored.Stats(); stats.Items != before.Items {
		t.Fatalf("corrupt Restore changed state: %+v", stats)
	}
}
