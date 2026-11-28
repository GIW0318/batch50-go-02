package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-cloud2-01"
)

func newCache() *impl.WatchRevisionCache {
	return impl.NewWatchRevisionCache(impl.RetentionLimits{MaxObjects: 8, MaxHistory: 32})
}

func TestPutAssignsMonotonicRevision(t *testing.T) {
	c := newCache()
	r1, err := c.Put("a", []byte("v1"))
	if err != nil {
		t.Fatalf("put a: %v", err)
	}
	r2, err := c.Put("b", []byte("v2"))
	if err != nil {
		t.Fatalf("put b: %v", err)
	}
	if r1 != 1 || r2 != 2 || c.Revision() != 2 {
		t.Fatalf("want revisions 1,2 and current 2, got %d,%d,%d", r1, r2, c.Revision())
	}
}

func TestPutRejectsBlankKey(t *testing.T) {
	c := newCache()
	if _, err := c.Put("   ", []byte("v")); !errors.Is(err, impl.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey, got %v", err)
	}
	if c.Revision() != 0 {
		t.Fatalf("revision must not advance on rejection, got %d", c.Revision())
	}
}

func TestApplySharesOneRevision(t *testing.T) {
	c := newCache()
	rev, err := c.Apply([]impl.Mutation{
		{Key: "k1", Value: []byte("a")},
		{Key: "k2", Value: []byte("b")},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rev != 1 {
		t.Fatalf("want revision 1, got %d", rev)
	}
	meta := c.List()
	if len(meta) != 2 {
		t.Fatalf("want 2 live objects, got %d", len(meta))
	}
	for _, m := range meta {
		if m.Revision != 1 {
			t.Fatalf("key %s want revision 1, got %d", m.Key, m.Revision)
		}
	}
}

func TestApplyRejectsEmptyBatch(t *testing.T) {
	c := newCache()
	if _, err := c.Apply(nil); !errors.Is(err, impl.ErrEmptyBatch) {
		t.Fatalf("want ErrEmptyBatch, got %v", err)
	}
	if c.Revision() != 0 {
		t.Fatalf("revision must stay 0, got %d", c.Revision())
	}
}

func TestDeleteHidesObject(t *testing.T) {
	c := newCache()
	if _, err := c.Put("k", []byte("v")); err != nil {
		t.Fatalf("put: %v", err)
	}
	rev, err := c.Delete("k")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if rev != 2 {
		t.Fatalf("want delete revision 2, got %d", rev)
	}
	if _, _, ok := c.Get("k"); ok {
		t.Fatalf("deleted object must be invisible")
	}
	if got := len(c.List()); got != 0 {
		t.Fatalf("want empty list after delete, got %d", got)
	}
}

func TestDeleteUnknownKeyAdvancesRevision(t *testing.T) {
	c := newCache()
	if _, err := c.Put("k", []byte("v")); err != nil {
		t.Fatalf("put: %v", err)
	}
	rev, err := c.Delete("missing")
	if err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if rev != 2 || c.Revision() != 2 {
		t.Fatalf("want revision 2 after idempotent delete, got %d current %d", rev, c.Revision())
	}
}

func TestGetReturnsValueAndRevision(t *testing.T) {
	c := newCache()
	if _, err := c.Put("k", []byte("payload")); err != nil {
		t.Fatalf("put: %v", err)
	}
	value, rev, ok := c.Get("k")
	if !ok || rev != 1 || string(value) != "payload" {
		t.Fatalf("want payload at 1, got %q at %d ok=%v", value, rev, ok)
	}
	if _, _, present := c.Get("absent"); present {
		t.Fatalf("absent key must not be reported present")
	}
}

func TestListReturnsLiveObjects(t *testing.T) {
	c := newCache()
	if _, err := c.Put("alpha", []byte("1")); err != nil {
		t.Fatalf("put alpha: %v", err)
	}
	if _, err := c.Put("beta", []byte("2")); err != nil {
		t.Fatalf("put beta: %v", err)
	}
	meta := c.List()
	if len(meta) != 2 {
		t.Fatalf("want 2 entries, got %d", len(meta))
	}
	want := map[string]int64{"alpha": 1, "beta": 2}
	for _, m := range meta {
		rev, seen := want[m.Key]
		if !seen || rev != m.Revision {
			t.Fatalf("unexpected metadata %+v", m)
		}
	}
}

func TestSinceReturnsLaterEvents(t *testing.T) {
	c := newCache()
	for _, key := range []string{"a", "b", "c"} {
		if _, err := c.Put(key, []byte("v")); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	batch, err := c.Since(1)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if batch.Resync || len(batch.Events) != 2 {
		t.Fatalf("want two incremental events, got %+v", batch)
	}
	if batch.Events[0].Revision != 2 || batch.Events[1].Revision != 3 {
		t.Fatalf("want revisions 2,3 got %d,%d", batch.Events[0].Revision, batch.Events[1].Revision)
	}
	if batch.Bookmark != 3 {
		t.Fatalf("want bookmark 3, got %d", batch.Bookmark)
	}
}

func TestSinceRejectsRevisionAhead(t *testing.T) {
	c := newCache()
	if _, err := c.Put("a", []byte("v")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := c.Since(9); !errors.Is(err, impl.ErrRevisionAhead) {
		t.Fatalf("want ErrRevisionAhead, got %v", err)
	}
}

func TestWatchRespectsBatchLimit(t *testing.T) {
	c := newCache()
	for _, key := range []string{"a", "b", "c"} {
		if _, err := c.Put(key, []byte("v")); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	first, err := c.Watch(0, 2)
	if err != nil {
		t.Fatalf("watch first: %v", err)
	}
	if len(first.Events) != 2 || first.Bookmark != 2 {
		t.Fatalf("want 2 events and bookmark 2, got %+v", first)
	}
	second, err := c.Watch(first.Bookmark, 2)
	if err != nil {
		t.Fatalf("watch second: %v", err)
	}
	if len(second.Events) != 1 || second.Bookmark != 3 {
		t.Fatalf("want 1 event and bookmark 3, got %+v", second)
	}
}

func TestCompactRequiresResync(t *testing.T) {
	c := newCache()
	for _, key := range []string{"a", "b", "c"} {
		if _, err := c.Put(key, []byte("v")); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	reclaimed, err := c.Compact(2)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if reclaimed != 2 {
		t.Fatalf("want 2 reclaimed events, got %d", reclaimed)
	}
	if _, _, ok := c.Get("a"); !ok {
		t.Fatalf("compaction must keep live objects")
	}
	batch, err := c.Since(0)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if !batch.Resync || len(batch.Events) != 0 || len(batch.Baseline) != 3 {
		t.Fatalf("want resync with 3 baseline objects, got %+v", batch)
	}
}

func TestObjectCapacityHardLimit(t *testing.T) {
	c := impl.NewWatchRevisionCache(impl.RetentionLimits{MaxObjects: 1, MaxHistory: 8})
	if _, err := c.Put("a", []byte("1")); err != nil {
		t.Fatalf("put a: %v", err)
	}
	if _, err := c.Put("b", []byte("2")); !errors.Is(err, impl.ErrObjectCapacity) {
		t.Fatalf("want ErrObjectCapacity, got %v", err)
	}
	if _, rev, ok := c.Get("a"); !ok || rev != 1 {
		t.Fatalf("existing object must survive rejection, got rev %d ok=%v", rev, ok)
	}
	if c.Revision() != 1 {
		t.Fatalf("rejected write must not advance revision, got %d", c.Revision())
	}
}

func TestSnapshotRestorePreservesRevision(t *testing.T) {
	c := newCache()
	if _, err := c.Put("a", []byte("1")); err != nil {
		t.Fatalf("put a: %v", err)
	}
	if _, err := c.Put("b", []byte("2")); err != nil {
		t.Fatalf("put b: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newCache()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Revision() != 2 {
		t.Fatalf("want revision 2 after restore, got %d", restored.Revision())
	}
	value, rev, ok := restored.Get("b")
	if !ok || rev != 2 || string(value) != "2" {
		t.Fatalf("want 2 at revision 2, got %q at %d ok=%v", value, rev, ok)
	}
	next, err := restored.Put("c", []byte("3"))
	if err != nil {
		t.Fatalf("put after restore: %v", err)
	}
	if next != 3 {
		t.Fatalf("revision must not roll back after restore, got %d", next)
	}
}

func TestRestoreRejectsStaleSnapshot(t *testing.T) {
	c := newCache()
	if _, err := c.Put("a", []byte("1")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrStaleSnapshot) {
		t.Fatalf("want ErrStaleSnapshot, got %v", err)
	}
	if _, rev, ok := c.Get("a"); !ok || rev != 1 {
		t.Fatalf("failed restore must keep current state, got rev %d ok=%v", rev, ok)
	}
	if c.Revision() != 1 {
		t.Fatalf("failed restore must keep revision, got %d", c.Revision())
	}
}
