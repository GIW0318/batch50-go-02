package task

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-cloud-03"
)

var gcNow = time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC)

func gcLimits() impl.Limits {
	return impl.Limits{
		MaxBlobs:     64,
		MaxManifests: 32,
		MaxLayers:    8,
		MaxTags:      16,
	}
}

func digestOf(repeat string) string {
	return strings.Repeat(repeat, 64)
}

func newGC(t *testing.T) *impl.ImageLayerGc {
	t.Helper()
	store := impl.NewImageLayerGc(gcLimits())
	store.SetClock(gcNow)
	return store
}

func mustBlob(t *testing.T, store *impl.ImageLayerGc, blob string, size int64) {
	t.Helper()
	if err := store.PutBlob(blob, size); err != nil {
		t.Fatalf("PutBlob(%s, %d) failed: %v", blob, size, err)
	}
}

func mustManifest(t *testing.T, store *impl.ImageLayerGc, manifest string, refs, layers []string) {
	t.Helper()
	if err := store.PutManifest(manifest, refs, layers); err != nil {
		t.Fatalf("PutManifest(%s) failed: %v", manifest, err)
	}
}

func mustTag(t *testing.T, store *impl.ImageLayerGc, repo, tag, manifest string) {
	t.Helper()
	if err := store.Tag(repo, tag, manifest); err != nil {
		t.Fatalf("Tag(%s, %s) failed: %v", repo, tag, err)
	}
}

func TestPutBlobRejectsBadDigest(t *testing.T) {
	store := newGC(t)

	if err := store.PutBlob("abc", 10); !errors.Is(err, impl.ErrInvalidDigest) {
		t.Fatalf("short digest error = %v, want ErrInvalidDigest", err)
	}
	if err := store.PutBlob(strings.Repeat("z", 64), 10); !errors.Is(err, impl.ErrInvalidDigest) {
		t.Fatalf("non-hex digest error = %v, want ErrInvalidDigest", err)
	}
	if err := store.PutBlob(digestOf("a"), -5); !errors.Is(err, impl.ErrInvalidDigest) {
		t.Fatalf("negative size error = %v, want ErrInvalidDigest", err)
	}
	if err := store.PutBlob(digestOf("a"), 10); err != nil {
		t.Fatalf("PutBlob valid failed: %v", err)
	}
	if err := store.PutBlob(digestOf("a"), 10); !errors.Is(err, impl.ErrBlobExists) {
		t.Fatalf("duplicate blob error = %v, want ErrBlobExists", err)
	}
}

func TestPutManifestRejectsBadLayerDigest(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 100)

	if err := store.PutManifest(digestOf("b"), nil, []string{"short"}); !errors.Is(err, impl.ErrInvalidDigest) {
		t.Fatalf("bad layer digest error = %v, want ErrInvalidDigest", err)
	}
	tooMany := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		tooMany = append(tooMany, fmt.Sprintf("%064x", i+1))
	}
	if err := store.PutManifest(digestOf("b"), nil, tooMany); !errors.Is(err, impl.ErrLayerLimit) {
		t.Fatalf("layer limit error = %v, want ErrLayerLimit", err)
	}
	if err := store.PutManifest(digestOf("b"), nil, []string{digestOf("a")}); err != nil {
		t.Fatalf("PutManifest valid failed: %v", err)
	}
	if err := store.PutManifest(digestOf("b"), nil, nil); !errors.Is(err, impl.ErrManifestExists) {
		t.Fatalf("duplicate manifest error = %v, want ErrManifestExists", err)
	}
}

func TestTagRejectsUnknownManifest(t *testing.T) {
	store := newGC(t)

	if err := store.Tag("team/app", "v1", digestOf("b")); !errors.Is(err, impl.ErrManifestMissing) {
		t.Fatalf("tag unknown manifest error = %v, want ErrManifestMissing", err)
	}
}

func TestTagLimitEnforced(t *testing.T) {
	limits := gcLimits()
	limits.MaxTags = 2
	store := impl.NewImageLayerGc(limits)
	store.SetClock(gcNow)
	mustManifest(t, store, digestOf("b"), nil, nil)
	mustTag(t, store, "team/app", "v1", digestOf("b"))
	mustTag(t, store, "team/app", "v2", digestOf("b"))

	if err := store.Tag("team/app", "v3", digestOf("b")); !errors.Is(err, impl.ErrTagLimit) {
		t.Fatalf("tag over limit error = %v, want ErrTagLimit", err)
	}
	if err := store.Untag("team/app", "v1"); err != nil {
		t.Fatalf("Untag failed: %v", err)
	}
	if err := store.Tag("team/app", "v3", digestOf("b")); err != nil {
		t.Fatalf("Tag after freeing a slot failed: %v", err)
	}
}

func TestRefCountCountsSharedLayer(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)
	mustBlob(t, store, digestOf("b"), 10)
	mustBlob(t, store, digestOf("c"), 10)
	mustBlob(t, store, digestOf("d"), 10)
	mustManifest(t, store, digestOf("e"), []string{digestOf("d")}, []string{digestOf("a"), digestOf("b")})
	mustManifest(t, store, digestOf("f"), nil, []string{digestOf("a"), digestOf("c")})
	mustTag(t, store, "team/app", "v1", digestOf("e"))
	mustTag(t, store, "team/app", "v2", digestOf("f"))

	if got := store.RefCount(digestOf("a")); got != 2 {
		t.Fatalf("refcount of shared layer = %d, want 2", got)
	}
	if got := store.RefCount(digestOf("b")); got != 1 {
		t.Fatalf("refcount of single-use layer = %d, want 1", got)
	}
	if got := store.RefCount(digestOf("d")); got != 1 {
		t.Fatalf("refcount of config blob = %d, want 1", got)
	}
	if got := store.RefCount(strings.Repeat("9", 64)); got != 0 {
		t.Fatalf("refcount of unknown blob = %d, want 0", got)
	}
}

func TestUntagDropsTagAndRefCount(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)
	mustManifest(t, store, digestOf("b"), nil, []string{digestOf("a")})
	mustTag(t, store, "team/app", "v1", digestOf("b"))

	if err := store.Untag("team/app", "v1"); err != nil {
		t.Fatalf("Untag failed: %v", err)
	}
	if got := store.RefCount(digestOf("a")); got != 0 {
		t.Fatalf("refcount after untag = %d, want 0", got)
	}
	if err := store.Untag("team/app", "v1"); !errors.Is(err, impl.ErrTagMissing) {
		t.Fatalf("untag missing tag error = %v, want ErrTagMissing", err)
	}
}

func TestMarkReportsReachableLayers(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)
	mustBlob(t, store, digestOf("b"), 10)
	mustBlob(t, store, digestOf("d"), 10)
	mustManifest(t, store, digestOf("e"), []string{digestOf("d")}, []string{digestOf("a"), digestOf("b")})
	mustTag(t, store, "team/app", "v1", digestOf("e"))

	mark, err := store.Mark()
	if err != nil {
		t.Fatalf("Mark failed: %v", err)
	}
	if !reflect.DeepEqual(mark.Roots, []string{digestOf("e")}) {
		t.Fatalf("roots = %v, want the tagged manifest only", mark.Roots)
	}
	wantReachable := []string{digestOf("a"), digestOf("b"), digestOf("d")}
	if !reflect.DeepEqual(mark.Reachable, wantReachable) {
		t.Fatalf("reachable = %v, want %v", mark.Reachable, wantReachable)
	}
	if len(mark.Missing) != 0 {
		t.Fatalf("missing = %v, want none", mark.Missing)
	}
}

func TestMarkReportsDanglingManifest(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)
	mustManifest(t, store, digestOf("b"), nil, []string{digestOf("a")})
	mustManifest(t, store, digestOf("c"), nil, []string{digestOf("a")})
	mustTag(t, store, "team/app", "v1", digestOf("c"))

	mark, err := store.Mark()
	if err != nil {
		t.Fatalf("Mark failed: %v", err)
	}
	if !reflect.DeepEqual(mark.Dangling, []string{digestOf("b")}) {
		t.Fatalf("dangling = %v, want the untagged manifest only", mark.Dangling)
	}
	if !reflect.DeepEqual(mark.Roots, []string{digestOf("c")}) {
		t.Fatalf("roots = %v, want the tagged manifest", mark.Roots)
	}
}

func TestMarkReportsMissingLayer(t *testing.T) {
	store := newGC(t)
	mustManifest(t, store, digestOf("b"), nil, []string{digestOf("a")})
	mustTag(t, store, "team/app", "v1", digestOf("b"))

	mark, err := store.Mark()
	if err != nil {
		t.Fatalf("Mark failed: %v", err)
	}
	if !reflect.DeepEqual(mark.Missing, []string{digestOf("a")}) {
		t.Fatalf("missing = %v, want the unstored layer", mark.Missing)
	}
}

func TestSweepDeletesUnreferencedWithinBudget(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 100)

	if _, err := store.Sweep(gcNow, -1); !errors.Is(err, impl.ErrBudgetNegative) {
		t.Fatalf("negative budget error = %v, want ErrBudgetNegative", err)
	}
	report, err := store.Sweep(gcNow, 1000)
	if err != nil {
		t.Fatalf("Sweep failed: %v", err)
	}
	if !reflect.DeepEqual(report.Deleted, []string{digestOf("a")}) {
		t.Fatalf("deleted = %v, want the unreferenced blob", report.Deleted)
	}
	if report.FreedBytes != 100 {
		t.Fatalf("freed bytes = %d, want 100", report.FreedBytes)
	}
	if report.Remaining != 0 {
		t.Fatalf("remaining = %d, want 0", report.Remaining)
	}
}

func TestSweepRespectsByteBudget(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 60)
	mustBlob(t, store, digestOf("b"), 60)

	report, err := store.Sweep(gcNow, 100)
	if err != nil {
		t.Fatalf("Sweep failed: %v", err)
	}
	if len(report.Deleted) != 1 {
		t.Fatalf("deleted = %v, want exactly one blob under a 100 byte budget", report.Deleted)
	}
	if report.FreedBytes != 60 {
		t.Fatalf("freed bytes = %d, want 60", report.FreedBytes)
	}
	if report.Remaining != 1 {
		t.Fatalf("remaining = %d, want 1", report.Remaining)
	}
}

func TestSweepKeepsBlobWithinRetention(t *testing.T) {
	store := newGC(t)
	if err := store.SetRetention(impl.Retention{KeepBlobs: -time.Minute}); !errors.Is(err, impl.ErrBadRetention) {
		t.Fatalf("negative retention error = %v, want ErrBadRetention", err)
	}
	if err := store.SetRetention(impl.Retention{KeepBlobs: time.Hour}); err != nil {
		t.Fatalf("SetRetention failed: %v", err)
	}
	mustBlob(t, store, digestOf("a"), 40)

	report, err := store.Sweep(gcNow.Add(30*time.Minute), 1000)
	if err != nil {
		t.Fatalf("Sweep inside retention failed: %v", err)
	}
	if len(report.Deleted) != 0 {
		t.Fatalf("deleted = %v, want none inside the retention window", report.Deleted)
	}
	report, err = store.Sweep(gcNow.Add(2*time.Hour), 1000)
	if err != nil {
		t.Fatalf("Sweep after retention failed: %v", err)
	}
	if !reflect.DeepEqual(report.Deleted, []string{digestOf("a")}) {
		t.Fatalf("deleted = %v, want the blob after retention expired", report.Deleted)
	}
}

func TestAcquireAndReleaseLease(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)

	if _, err := store.Acquire(digestOf("a"), 0); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidTTL", err)
	}
	if _, err := store.Acquire(digestOf("f"), time.Minute); !errors.Is(err, impl.ErrBlobMissing) {
		t.Fatalf("lease on unknown blob error = %v, want ErrBlobMissing", err)
	}
	lease, err := store.Acquire(digestOf("a"), 5*time.Minute)
	if err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	if lease.ID == "" {
		t.Fatal("lease id is empty")
	}
	if lease.Blob != digestOf("a") {
		t.Fatalf("lease blob = %s, want %s", lease.Blob, digestOf("a"))
	}
	if !lease.ExpiresAt.Equal(gcNow.Add(5 * time.Minute)) {
		t.Fatalf("lease expiry = %v, want %v", lease.ExpiresAt, gcNow.Add(5*time.Minute))
	}
	if err := store.Release(lease.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if err := store.Release(lease.ID); !errors.Is(err, impl.ErrLeaseUnknown) {
		t.Fatalf("release twice error = %v, want ErrLeaseUnknown", err)
	}
}

func TestSnapshotRestorePreservesRefCounts(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)
	mustBlob(t, store, digestOf("b"), 10)
	mustManifest(t, store, digestOf("c"), nil, []string{digestOf("a"), digestOf("b")})
	mustTag(t, store, "team/app", "v1", digestOf("c"))

	blob, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(blob) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewImageLayerGc(gcLimits())
	restored.SetClock(gcNow)
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.RefCount(digestOf("a")); got != 1 {
		t.Fatalf("restored refcount = %d, want 1", got)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.RefCount(digestOf("a")); got != 1 {
		t.Fatalf("refcount after corrupt restore = %d, want 1", got)
	}
}

func TestConcurrentPutManifestKeepsRefCount(t *testing.T) {
	store := newGC(t)
	mustBlob(t, store, digestOf("a"), 10)

	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			manifest := fmt.Sprintf("%064x", 100+idx)
			errs[idx] = store.PutManifest(manifest, nil, []string{digestOf("a")})
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent PutManifest %d failed: %v", i, err)
		}
	}
	if got := store.RefCount(digestOf("a")); got != workers {
		t.Fatalf("refcount after concurrent manifests = %d, want %d", got, workers)
	}
}
