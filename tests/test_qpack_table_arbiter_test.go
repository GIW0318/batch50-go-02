package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-net2-02"
)

func newArbiter(capacity, maxEntries, maxBlocked int) *impl.QpackTableArbiter {
	return impl.NewQpackTableArbiter(impl.ArbiterConfig{
		InitialCapacity:   capacity,
		MaxEntries:        maxEntries,
		MaxBlockedStreams: maxBlocked,
	})
}

func TestNewArbiterStartsWithConfiguredCapacity(t *testing.T) {
	arbiter := newArbiter(4096, 16, 2)
	if got := arbiter.Capacity(); got != 4096 {
		t.Fatalf("initial capacity = %d, want 4096", got)
	}
	if got := arbiter.Len(); got != 0 {
		t.Fatalf("initial entry count = %d, want 0", got)
	}
	if stats := arbiter.Stats(); stats.Capacity != 4096 || stats.Entries != 0 {
		t.Fatalf("initial stats = %+v, want capacity 4096 with no entries", stats)
	}
}

func TestSetCapacityAllowedOnlyAtBlockHead(t *testing.T) {
	arbiter := newArbiter(128, 16, 2)
	if err := arbiter.SetCapacity(1024); !errors.Is(err, impl.ErrCapacityNotAtBlockStart) {
		t.Fatalf("capacity update outside block error = %v, want ErrCapacityNotAtBlockStart", err)
	}
	if err := arbiter.BeginBlock(4); err != nil {
		t.Fatalf("BeginBlock failed: %v", err)
	}
	if err := arbiter.SetCapacity(256); err != nil {
		t.Fatalf("capacity update at block head failed: %v", err)
	}
	if got := arbiter.Capacity(); got != 256 {
		t.Fatalf("capacity after update = %d, want 256", got)
	}
}

func TestSetCapacityRejectsNegative(t *testing.T) {
	arbiter := newArbiter(128, 16, 2)
	if err := arbiter.BeginBlock(1); err != nil {
		t.Fatalf("BeginBlock failed: %v", err)
	}
	if err := arbiter.SetCapacity(-1); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("negative capacity error = %v, want ErrInvalidCapacity", err)
	}
	if got := arbiter.Capacity(); got != 128 {
		t.Fatalf("capacity after rejected update = %d, want 128", got)
	}
}

func TestInsertChargesEntrySize(t *testing.T) {
	arbiter := newArbiter(1024, 16, 2)
	ref, err := arbiter.Insert("accept", "text/html")
	if err != nil {
		t.Fatalf("Insert failed: %v", err)
	}
	if ref.ID == 0 {
		t.Fatal("Insert returned zero reference id")
	}
	if ref.Name != "accept" {
		t.Fatalf("reference name = %q, want accept", ref.Name)
	}
	stats := arbiter.Stats()
	wantBytes := 32 + len("accept") + len("text/html")
	if stats.BytesUsed != wantBytes {
		t.Fatalf("bytes used = %d, want %d", stats.BytesUsed, wantBytes)
	}
	if stats.Entries != 1 {
		t.Fatalf("entry count = %d, want 1", stats.Entries)
	}
}

func TestInsertRejectsOversizeEntry(t *testing.T) {
	arbiter := newArbiter(64, 16, 2)
	_, err := arbiter.Insert("a-very-long-header-name", "a-very-long-header-value")
	if !errors.Is(err, impl.ErrEntryTooLarge) {
		t.Fatalf("oversize insert error = %v, want ErrEntryTooLarge", err)
	}
	if got := arbiter.Len(); got != 0 {
		t.Fatalf("entry count after rejected insert = %d, want 0", got)
	}
	if got := arbiter.Stats().BytesUsed; got != 0 {
		t.Fatalf("bytes used after rejected insert = %d, want 0", got)
	}
}

func TestInsertEvictsOldestEntry(t *testing.T) {
	arbiter := newArbiter(128, 16, 2)
	first, err := arbiter.Insert("h1", "v1")
	if err != nil {
		t.Fatalf("first Insert failed: %v", err)
	}
	second, err := arbiter.Insert("h2", "v2")
	if err != nil {
		t.Fatalf("second Insert failed: %v", err)
	}
	if _, err := arbiter.Insert("h3", "v3"); err != nil {
		t.Fatalf("third Insert failed: %v", err)
	}
	fourth, err := arbiter.Insert("h4", "v4")
	if err != nil {
		t.Fatalf("fourth Insert failed: %v", err)
	}
	if fourth.ID == 0 {
		t.Fatal("fourth Insert returned zero reference id")
	}
	if _, err := arbiter.Lookup(first); !errors.Is(err, impl.ErrEntryEvicted) {
		t.Fatalf("lookup evicted entry error = %v, want ErrEntryEvicted", err)
	}
	if value, err := arbiter.Lookup(second); err != nil || value != "v2" {
		t.Fatalf("lookup surviving entry = %q err=%v, want v2", value, err)
	}
	if got := arbiter.Len(); got != 3 {
		t.Fatalf("entry count = %d, want 3", got)
	}
	if got := arbiter.Stats().Evictions; got != 1 {
		t.Fatalf("eviction count = %d, want 1", got)
	}
}

func TestLookupReturnsValueAndEntry(t *testing.T) {
	arbiter := newArbiter(512, 16, 2)
	ref, err := arbiter.Insert("content-type", "application/json")
	if err != nil {
		t.Fatalf("Insert failed: %v", err)
	}
	value, err := arbiter.Lookup(ref)
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if value != "application/json" {
		t.Fatalf("lookup value = %q, want application/json", value)
	}
	entry, err := arbiter.Resolve(ref)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if entry.Name != "content-type" || entry.Value != "application/json" {
		t.Fatalf("resolved entry = %+v, want content-type/application/json", entry)
	}
	if entry.Size != 32+len("content-type")+len("application/json") {
		t.Fatalf("entry size = %d, want %d", entry.Size, 32+len("content-type")+len("application/json"))
	}
}

func TestLookupUnknownRef(t *testing.T) {
	arbiter := newArbiter(512, 16, 2)
	if _, err := arbiter.Lookup(impl.Ref{ID: 99}); !errors.Is(err, impl.ErrRefNotFound) {
		t.Fatalf("unknown reference error = %v, want ErrRefNotFound", err)
	}
	if _, err := arbiter.Lookup(impl.Ref{}); !errors.Is(err, impl.ErrRefNotFound) {
		t.Fatalf("zero reference error = %v, want ErrRefNotFound", err)
	}
}

func TestBeginBlockRejectsDuplicateAndBadStream(t *testing.T) {
	arbiter := newArbiter(512, 16, 2)
	if err := arbiter.BeginBlock(2); err != nil {
		t.Fatalf("first BeginBlock failed: %v", err)
	}
	if err := arbiter.BeginBlock(2); !errors.Is(err, impl.ErrBlockOpen) {
		t.Fatalf("duplicate BeginBlock error = %v, want ErrBlockOpen", err)
	}
	if err := arbiter.BeginBlock(-1); !errors.Is(err, impl.ErrInvalidStream) {
		t.Fatalf("negative stream error = %v, want ErrInvalidStream", err)
	}
}

func TestBlockedTracksSectionLifecycle(t *testing.T) {
	arbiter := newArbiter(512, 16, 2)
	if arbiter.Blocked(5) {
		t.Fatal("stream 5 should not be blocked before opening a section")
	}
	if err := arbiter.BeginBlock(5); err != nil {
		t.Fatalf("BeginBlock failed: %v", err)
	}
	if !arbiter.Blocked(5) {
		t.Fatal("stream 5 should be blocked after opening an unacknowledged section")
	}
	if err := arbiter.EndBlock(5); err != nil {
		t.Fatalf("EndBlock failed: %v", err)
	}
	if err := arbiter.AckSection(5); err != nil {
		t.Fatalf("AckSection failed: %v", err)
	}
	if arbiter.Blocked(5) {
		t.Fatal("stream 5 should clear once the section is acknowledged")
	}
	if err := arbiter.EndBlock(5); !errors.Is(err, impl.ErrNoOpenBlock) {
		t.Fatalf("EndBlock without section error = %v, want ErrNoOpenBlock", err)
	}
}

func TestBlockedStreamLimit(t *testing.T) {
	arbiter := newArbiter(4096, 16, 2)
	if err := arbiter.BeginBlock(1); err != nil {
		t.Fatalf("BeginBlock stream 1 failed: %v", err)
	}
	if err := arbiter.BeginBlock(2); err != nil {
		t.Fatalf("BeginBlock stream 2 failed: %v", err)
	}
	if err := arbiter.BeginBlock(3); !errors.Is(err, impl.ErrBlockedStreamLimit) {
		t.Fatalf("third blocked stream error = %v, want ErrBlockedStreamLimit", err)
	}
	if err := arbiter.AckSection(1); err != nil {
		t.Fatalf("AckSection stream 1 failed: %v", err)
	}
	if err := arbiter.BeginBlock(3); err != nil {
		t.Fatalf("BeginBlock after releasing a slot failed: %v", err)
	}
}

func TestAckSectionReleasesPins(t *testing.T) {
	arbiter := newArbiter(128, 16, 2)
	if err := arbiter.BeginBlock(9); err != nil {
		t.Fatalf("BeginBlock failed: %v", err)
	}
	first, err := arbiter.Insert("x1", "y1")
	if err != nil {
		t.Fatalf("Insert x1 failed: %v", err)
	}
	if err := arbiter.EndBlock(9); err != nil {
		t.Fatalf("EndBlock failed: %v", err)
	}
	if err := arbiter.AckSection(9); err != nil {
		t.Fatalf("AckSection failed: %v", err)
	}
	for _, name := range []string{"x2", "x3", "x4"} {
		if _, err := arbiter.Insert(name, "y"); err != nil {
			t.Fatalf("Insert %s failed: %v", name, err)
		}
	}
	if _, err := arbiter.Lookup(first); !errors.Is(err, impl.ErrEntryEvicted) {
		t.Fatalf("lookup released entry error = %v, want ErrEntryEvicted", err)
	}
}

func TestInsertEnforcesEntryLimit(t *testing.T) {
	arbiter := newArbiter(4096, 2, 2)
	if _, err := arbiter.Insert("h1", "v1"); err != nil {
		t.Fatalf("first Insert failed: %v", err)
	}
	if _, err := arbiter.Insert("h2", "v2"); err != nil {
		t.Fatalf("second Insert failed: %v", err)
	}
	if _, err := arbiter.Insert("h3", "v3"); !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("third Insert error = %v, want ErrEntryLimit", err)
	}
	if got := arbiter.Len(); got != 2 {
		t.Fatalf("entry count after limit = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTripAndCorrupt(t *testing.T) {
	arbiter := newArbiter(4096, 16, 2)
	ref, err := arbiter.Insert("x-frame-options", "deny")
	if err != nil {
		t.Fatalf("Insert failed: %v", err)
	}
	data, err := arbiter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newArbiter(4096, 16, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	value, err := restored.Lookup(ref)
	if err != nil || value != "deny" {
		t.Fatalf("restored lookup = %q err=%v, want deny", value, err)
	}
	if restored.Capacity() != 4096 || restored.Len() != 1 {
		t.Fatalf("restored table capacity=%d len=%d, want 4096/1", restored.Capacity(), restored.Len())
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Len(); got != 1 {
		t.Fatalf("corrupt Restore changed entry count to %d, want 1", got)
	}
}

func TestConcurrentInsertKeepsAccounting(t *testing.T) {
	arbiter := newArbiter(1<<20, 64, 4)
	const workers = 16

	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = arbiter.Insert(fmt.Sprintf("h%02d", i), "v")
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Insert error = %v", i, errs[i])
		}
	}
	if got := arbiter.Len(); got != workers {
		t.Fatalf("entry count = %d, want %d", got, workers)
	}
	wantBytes := workers * (32 + len("h00") + len("v"))
	if got := arbiter.Stats().BytesUsed; got != wantBytes {
		t.Fatalf("bytes used = %d, want %d", got, wantBytes)
	}
}
