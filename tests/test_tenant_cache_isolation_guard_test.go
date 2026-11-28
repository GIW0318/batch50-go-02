package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other2-05"
)

func cacheLimits() impl.CacheLimits {
	return impl.CacheLimits{
		MaxTenants:          8,
		MaxEntriesPerTenant: 3,
		MaxBytesPerTenant:   64,
		MaxValueBytes:       16,
	}
}

func newCacheGuard() *impl.TenantCacheIsolationGuard {
	return impl.NewTenantCacheIsolationGuard(cacheLimits())
}

func TestPhysicalKeyRejectsBlankTenant(t *testing.T) {
	guard := newCacheGuard()
	if _, err := guard.PhysicalKey("  ", "user:1"); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	if _, ok := guard.Version("   ", "user:1"); ok {
		t.Fatal("blank tenant must not resolve a version")
	}
}

func TestPhysicalKeyRejectsBlankKey(t *testing.T) {
	guard := newCacheGuard()
	if _, err := guard.PhysicalKey("tenant-a", "   "); !errors.Is(err, impl.ErrBlankKey) {
		t.Fatalf("blank key error = %v, want ErrBlankKey", err)
	}
	if _, err := guard.PhysicalKey("tenant-a", "orders:1"); !errors.Is(err, impl.ErrBadKey) {
		t.Fatalf("separator key error = %v, want ErrBadKey", err)
	}
}

func TestPutRejectsBlankTenantOrKey(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("", "k", []byte("v"), 1); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant put error = %v, want ErrBlankTenant", err)
	}
	if err := guard.Put("tenant-a", "  ", []byte("v"), 1); !errors.Is(err, impl.ErrBlankKey) {
		t.Fatalf("blank key put error = %v, want ErrBlankKey", err)
	}
	if n := guard.Len("tenant-a"); n != 0 {
		t.Fatalf("entry count after rejected puts = %d, want 0", n)
	}
}

func TestPutRejectsOversizeValue(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", make([]byte, 17), 1); !errors.Is(err, impl.ErrOversizeValue) {
		t.Fatalf("oversize value error = %v, want ErrOversizeValue", err)
	}
	if err := guard.Put("tenant-a", "k", make([]byte, 16), 1); err != nil {
		t.Fatalf("value at the limit rejected: %v", err)
	}
}

func TestPutEnforcesEntryLimit(t *testing.T) {
	guard := newCacheGuard()
	for i := 0; i < 3; i++ {
		if err := guard.Put("tenant-a", fmt.Sprintf("k%d", i), []byte("v"), 1); err != nil {
			t.Fatalf("put k%d: %v", i, err)
		}
	}
	if err := guard.Put("tenant-a", "k3", []byte("v"), 1); !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("fourth entry error = %v, want ErrEntryLimit", err)
	}
	if n := guard.Len("tenant-a"); n != 3 {
		t.Fatalf("entry count after overflow = %d, want 3", n)
	}
}

func TestPutEnforcesByteLimit(t *testing.T) {
	limits := impl.CacheLimits{MaxTenants: 4, MaxEntriesPerTenant: 10, MaxBytesPerTenant: 40, MaxValueBytes: 16}
	guard := impl.NewTenantCacheIsolationGuard(limits)
	for i := 0; i < 2; i++ {
		if err := guard.Put("tenant-a", fmt.Sprintf("k%d", i), make([]byte, 16), 1); err != nil {
			t.Fatalf("put k%d: %v", i, err)
		}
	}
	if err := guard.Put("tenant-a", "k2", make([]byte, 16), 1); !errors.Is(err, impl.ErrByteLimit) {
		t.Fatalf("byte overflow error = %v, want ErrByteLimit", err)
	}
	if got := guard.Bytes("tenant-a"); got != 32 {
		t.Fatalf("tenant bytes after overflow = %d, want 32", got)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("abc"), 1); err != nil {
		t.Fatalf("put: %v", err)
	}
	value, ok := guard.Get("tenant-a", "k")
	if !ok || string(value) != "abc" {
		t.Fatalf("get = %q ok=%v, want abc", value, ok)
	}
	value[0] = 'z'
	again, ok := guard.Get("tenant-a", "k")
	if !ok || string(again) != "abc" {
		t.Fatalf("stored value changed to %q", again)
	}
}

func TestGetMissingKey(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("v"), 1); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok := guard.Get("tenant-a", "missing"); ok {
		t.Fatal("missing key must not resolve")
	}
	if n := guard.Len("tenant-a"); n != 1 {
		t.Fatalf("entry count = %d, want 1", n)
	}
}

func TestPutRejectsLowerVersion(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("two"), 2); err != nil {
		t.Fatalf("put version 2: %v", err)
	}
	if err := guard.Put("tenant-a", "k", []byte("one"), 1); !errors.Is(err, impl.ErrVersionRegressed) {
		t.Fatalf("older version error = %v, want ErrVersionRegressed", err)
	}
	value, ok := guard.Get("tenant-a", "k")
	if !ok || string(value) != "two" {
		t.Fatalf("stored value after rejected write = %q, want two", value)
	}
	if version, ok := guard.Version("tenant-a", "k"); !ok || version != 2 {
		t.Fatalf("stored version = %d ok=%v, want 2", version, ok)
	}
}

func TestPutHigherVersionOverwrites(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("one"), 1); err != nil {
		t.Fatalf("put version 1: %v", err)
	}
	if err := guard.Put("tenant-a", "k", []byte("three"), 3); err != nil {
		t.Fatalf("put version 3: %v", err)
	}
	value, ok := guard.Get("tenant-a", "k")
	if !ok || string(value) != "three" {
		t.Fatalf("stored value = %q, want three", value)
	}
	if version, ok := guard.Version("tenant-a", "k"); !ok || version != 3 {
		t.Fatalf("stored version = %d ok=%v, want 3", version, ok)
	}
}

func TestDeleteRemovesKey(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k1", []byte("one"), 1); err != nil {
		t.Fatalf("put k1: %v", err)
	}
	if err := guard.Put("tenant-a", "k2", []byte("two"), 1); err != nil {
		t.Fatalf("put k2: %v", err)
	}
	if err := guard.Delete("tenant-a", "k1"); err != nil {
		t.Fatalf("delete k1: %v", err)
	}
	if _, ok := guard.Get("tenant-a", "k1"); ok {
		t.Fatal("deleted key must not resolve")
	}
	if n := guard.Len("tenant-a"); n != 1 {
		t.Fatalf("entry count after delete = %d, want 1", n)
	}
	if err := guard.Delete("tenant-a", "k1"); err != nil {
		t.Fatalf("repeated delete must be idempotent: %v", err)
	}
}

func TestGetPhysicalRejectsForeignKey(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("v"), 1); err != nil {
		t.Fatalf("put: %v", err)
	}
	physical, err := guard.PhysicalKey("tenant-a", "k")
	if err != nil {
		t.Fatalf("physical key: %v", err)
	}
	value, ok, err := guard.GetPhysical("tenant-a", physical)
	if err != nil || !ok || string(value) != "v" {
		t.Fatalf("owner read = %q ok=%v err=%v, want v", value, ok, err)
	}
	if _, _, err := guard.GetPhysical("tenant-b", physical); !errors.Is(err, impl.ErrCrossTenant) {
		t.Fatalf("foreign read error = %v, want ErrCrossTenant", err)
	}
}

func TestEvictBlocksNewWrites(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("v"), 1); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := guard.Evict("tenant-a"); err != nil {
		t.Fatalf("evict: %v", err)
	}
	if state := guard.TenantState("tenant-a"); state != impl.TenantEvicted {
		t.Fatalf("tenant state = %q, want evicted", state)
	}
	if err := guard.Put("tenant-a", "k2", []byte("v"), 2); !errors.Is(err, impl.ErrTenantEvicted) {
		t.Fatalf("write after eviction error = %v, want ErrTenantEvicted", err)
	}
	if _, ok := guard.Get("tenant-a", "k"); ok {
		t.Fatal("evicted tenant must not serve entries")
	}
	if n := guard.Len("tenant-a"); n != 0 {
		t.Fatalf("entry count after eviction = %d, want 0", n)
	}
	if err := guard.Evict("tenant-a"); err != nil {
		t.Fatalf("repeated eviction must be idempotent: %v", err)
	}
}

func TestSnapshotRestoreKeepsVersions(t *testing.T) {
	guard := newCacheGuard()
	if err := guard.Put("tenant-a", "k", []byte("two"), 2); err != nil {
		t.Fatalf("put: %v", err)
	}
	data, err := guard.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot returned no bytes")
	}
	restored := newCacheGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	version, ok := restored.Version("tenant-a", "k")
	if !ok || version != 2 {
		t.Fatalf("restored version = %d ok=%v, want 2", version, ok)
	}
	value, ok := restored.Get("tenant-a", "k")
	if !ok || string(value) != "two" {
		t.Fatalf("restored value = %q ok=%v, want two", value, ok)
	}
	if err := restored.Put("tenant-a", "k", []byte("one"), 1); !errors.Is(err, impl.ErrVersionRegressed) {
		t.Fatalf("restored lower version error = %v, want ErrVersionRegressed", err)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if version, ok := restored.Version("tenant-a", "k"); !ok || version != 2 {
		t.Fatalf("version after failed restore = %d ok=%v, want 2", version, ok)
	}
}

func TestConcurrentPutKeepsHighestVersion(t *testing.T) {
	guard := newCacheGuard()
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			version := uint64(idx + 1)
			errs[idx] = guard.Put("tenant-a", "k", []byte(fmt.Sprintf("v%d", version)), version)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil && !errors.Is(err, impl.ErrVersionRegressed) {
			t.Fatalf("worker %d unexpected error: %v", i, err)
		}
	}
	version, ok := guard.Version("tenant-a", "k")
	if !ok || version != workers {
		t.Fatalf("final version = %d ok=%v, want %d", version, ok, workers)
	}
	value, ok := guard.Get("tenant-a", "k")
	if !ok || string(value) != fmt.Sprintf("v%d", workers) {
		t.Fatalf("final value = %q ok=%v, want v%d", value, ok, workers)
	}
}
