package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch50-go-data-analysis2-04"
)

func trackerLimits() impl.TrackerLimits {
	return impl.TrackerLimits{Capacity: 4, MaxMerges: 5, MaxDecays: 5}
}

func mustAdd(t *testing.T, tracker *impl.HeavyHitterTracker, key string, n int64) {
	t.Helper()
	if err := tracker.Add(key, n); err != nil {
		t.Fatalf("add %s: %v", key, err)
	}
}

func topKeys(counters []impl.Counter) string {
	keys := make([]string, 0, len(counters))
	for _, counter := range counters {
		keys = append(keys, counter.Key)
	}
	return strings.Join(keys, ",")
}

func TestAddRequiresKey(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	if err := tracker.Add("", 1); !errors.Is(err, impl.ErrEmptyKey) {
		t.Fatalf("want ErrEmptyKey, got %v", err)
	}
}

func TestAddRejectsNonPositiveCount(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	if err := tracker.Add("page-home", 0); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("want ErrInvalidCount, got %v", err)
	}
}

func TestAddRejectsInvalidCapacity(t *testing.T) {
	limits := trackerLimits()
	limits.Capacity = 0
	tracker := impl.NewHeavyHitterTracker("shard-a", limits)
	if err := tracker.Add("page-home", 1); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("want ErrInvalidCapacity, got %v", err)
	}
}

func TestAddAccumulatesEstimate(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-home", 2)
	mustAdd(t, tracker, "page-home", 3)
	count, bound := tracker.Estimate("page-home")
	if count != 5 || bound != 0 {
		t.Fatalf("want estimate 5 bound 0, got %d bound %d", count, bound)
	}
	if tracker.Total() != 5 {
		t.Fatalf("want total 5, got %d", tracker.Total())
	}
	if tracker.Distinct() != 1 {
		t.Fatalf("want 1 distinct key, got %d", tracker.Distinct())
	}
}

func TestEstimateUnknownKeyIsZero(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-home", 4)
	count, bound := tracker.Estimate("page-never")
	if count != 0 || bound != 0 {
		t.Fatalf("want 0/0 for unknown key, got %d/%d", count, bound)
	}
}

func TestCapacityEvictionKeepsFixedSize(t *testing.T) {
	limits := trackerLimits()
	limits.Capacity = 2
	tracker := impl.NewHeavyHitterTracker("shard-a", limits)
	mustAdd(t, tracker, "page-a", 5)
	mustAdd(t, tracker, "page-b", 1)
	mustAdd(t, tracker, "page-c", 1)
	if tracker.Distinct() != 2 {
		t.Fatalf("want 2 distinct keys, got %d", tracker.Distinct())
	}
	if tracker.Evictions() != 1 {
		t.Fatalf("want 1 eviction, got %d", tracker.Evictions())
	}
	if tracker.Total() != 7 {
		t.Fatalf("want total 7, got %d", tracker.Total())
	}
	top, err := tracker.TopK(2)
	if err != nil {
		t.Fatalf("top k: %v", err)
	}
	if topKeys(top) != "page-a,page-c" {
		t.Fatalf("want page-a,page-c, got %s", topKeys(top))
	}
	if count, _ := tracker.Estimate("page-b"); count != 0 {
		t.Fatalf("evicted key must not be reported, got %d", count)
	}
}

func TestTopKRejectsInvalidK(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-a", 1)
	if _, err := tracker.TopK(0); !errors.Is(err, impl.ErrInvalidK) {
		t.Fatalf("want ErrInvalidK, got %v", err)
	}
}

func TestTopKSortedByEstimateDescending(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-a", 3)
	mustAdd(t, tracker, "page-b", 7)
	mustAdd(t, tracker, "page-c", 5)
	top, err := tracker.TopK(3)
	if err != nil {
		t.Fatalf("top k: %v", err)
	}
	if topKeys(top) != "page-b,page-c,page-a" {
		t.Fatalf("want page-b,page-c,page-a, got %s", topKeys(top))
	}
	if top[0].Count != 7 || top[1].Count != 5 || top[2].Count != 3 {
		t.Fatalf("counts mismatch: %+v", top)
	}
}

func TestTopKTruncatesToRequestedSize(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-a", 3)
	mustAdd(t, tracker, "page-b", 7)
	mustAdd(t, tracker, "page-c", 5)
	top, err := tracker.TopK(2)
	if err != nil {
		t.Fatalf("top k: %v", err)
	}
	if len(top) != 2 || topKeys(top) != "page-b,page-c" {
		t.Fatalf("want page-b,page-c, got %s", topKeys(top))
	}
}

func TestMergeSumsCounts(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	other := impl.NewHeavyHitterTracker("shard-b", trackerLimits())
	mustAdd(t, tracker, "page-a", 2)
	mustAdd(t, tracker, "page-b", 1)
	mustAdd(t, other, "page-a", 3)
	if err := tracker.Merge(other); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if count, _ := tracker.Estimate("page-a"); count != 5 {
		t.Fatalf("want merged count 5, got %d", count)
	}
	if tracker.Total() != 6 {
		t.Fatalf("want total 6, got %d", tracker.Total())
	}
	if tracker.MergeCount() != 1 {
		t.Fatalf("want merge count 1, got %d", tracker.MergeCount())
	}
}

func TestMergeIsIdempotentPerShard(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	other := impl.NewHeavyHitterTracker("shard-b", trackerLimits())
	mustAdd(t, tracker, "page-a", 2)
	mustAdd(t, other, "page-a", 3)
	if err := tracker.Merge(other); err != nil {
		t.Fatalf("first merge: %v", err)
	}
	if err := tracker.Merge(other); err != nil {
		t.Fatalf("second merge: %v", err)
	}
	if count, _ := tracker.Estimate("page-a"); count != 5 {
		t.Fatalf("want count 5 after repeat merge, got %d", count)
	}
	if tracker.Total() != 5 {
		t.Fatalf("want total 5 after repeat merge, got %d", tracker.Total())
	}
	if tracker.MergeCount() != 1 {
		t.Fatalf("want merge count 1, got %d", tracker.MergeCount())
	}
}

func TestMergeLimitEnforced(t *testing.T) {
	limits := trackerLimits()
	limits.MaxMerges = 1
	tracker := impl.NewHeavyHitterTracker("shard-a", limits)
	first := impl.NewHeavyHitterTracker("shard-b", limits)
	second := impl.NewHeavyHitterTracker("shard-c", limits)
	mustAdd(t, tracker, "page-a", 1)
	mustAdd(t, first, "page-a", 1)
	mustAdd(t, second, "page-b", 1)
	if err := tracker.Merge(first); err != nil {
		t.Fatalf("first merge: %v", err)
	}
	if err := tracker.Merge(second); !errors.Is(err, impl.ErrMergeLimit) {
		t.Fatalf("want ErrMergeLimit, got %v", err)
	}
	if count, _ := tracker.Estimate("page-b"); count != 0 {
		t.Fatalf("rejected merge must not add keys, got %d", count)
	}
}

func TestDecayHalvesCounts(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	mustAdd(t, tracker, "page-a", 5)
	mustAdd(t, tracker, "page-b", 1)
	if err := tracker.Decay(2); err != nil {
		t.Fatalf("decay: %v", err)
	}
	if count, _ := tracker.Estimate("page-a"); count != 2 {
		t.Fatalf("want decayed count 2, got %d", count)
	}
	if count, _ := tracker.Estimate("page-b"); count != 0 {
		t.Fatalf("zeroed key must be dropped, got %d", count)
	}
	if tracker.Distinct() != 1 {
		t.Fatalf("want 1 distinct key after decay, got %d", tracker.Distinct())
	}
	if tracker.Total() != 2 {
		t.Fatalf("want total 2 after decay, got %d", tracker.Total())
	}
}

func TestSnapshotRestoreKeepsCounts(t *testing.T) {
	limits := trackerLimits()
	limits.Capacity = 2
	tracker := impl.NewHeavyHitterTracker("shard-a", limits)
	mustAdd(t, tracker, "page-a", 4)
	mustAdd(t, tracker, "page-b", 1)
	mustAdd(t, tracker, "page-c", 1)
	data, err := tracker.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewHeavyHitterTracker("shard-a", limits)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if count, _ := restored.Estimate("page-a"); count != 4 {
		t.Fatalf("want restored count 4, got %d", count)
	}
	if restored.Total() != tracker.Total() {
		t.Fatalf("total mismatch: want %d, got %d", tracker.Total(), restored.Total())
	}
	if restored.Distinct() != 2 {
		t.Fatalf("want 2 distinct keys, got %d", restored.Distinct())
	}
	if restored.Evictions() != 1 {
		t.Fatalf("want eviction watermark 1, got %d", restored.Evictions())
	}
	top, err := restored.TopK(2)
	if err != nil {
		t.Fatalf("top k: %v", err)
	}
	if len(top) != 2 || top[0].Key != "page-a" {
		t.Fatalf("want page-a first, got %s", topKeys(top))
	}
	if top[0].Count != 4 {
		t.Fatalf("want top count 4, got %d", top[0].Count)
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	tracker := impl.NewHeavyHitterTracker("shard-a", trackerLimits())
	if err := tracker.Restore([]byte("broken tracker")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
}
