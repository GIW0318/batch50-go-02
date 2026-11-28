package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server2-01"
)

var ledgerNow = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func ledgerConfig() impl.LedgerConfig {
	return impl.LedgerConfig{
		MaxKeysPerTenant: 3,
		Retention:        10 * time.Minute,
		InFlightTimeout:  2 * time.Minute,
	}
}

func ledgerRequest(body string) impl.Request {
	return impl.Request{Method: "POST", Path: "/orders", Body: []byte(body)}
}

func TestBeginRejectsBlankTenantOrKey(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("  ", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	if _, err := ledger.Begin("tenant-a", "", ledgerRequest(`{"order":"a"}`), ledgerNow); !errors.Is(err, impl.ErrBlankKey) {
		t.Fatalf("blank key error = %v, want ErrBlankKey", err)
	}
	if got := ledger.Count("tenant-a"); got != 0 {
		t.Fatalf("Count after rejected Begin = %d, want 0", got)
	}
}

func TestBeginRegistersInFlightEntry(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	entry, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow)
	if err != nil {
		t.Fatalf("Begin first request failed: %v", err)
	}
	if entry.State != impl.KeyStateInFlight {
		t.Fatalf("state = %q, want %q", entry.State, impl.KeyStateInFlight)
	}
	if entry.Fingerprint == "" {
		t.Fatal("fingerprint is empty")
	}
	if entry.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", entry.Attempts)
	}
	if !entry.StartedAt.Equal(ledgerNow) {
		t.Fatalf("started at = %v, want %v", entry.StartedAt, ledgerNow)
	}
	if got := ledger.Count("tenant-a"); got != 1 {
		t.Fatalf("Count = %d, want 1", got)
	}
	if got := ledger.Pending("tenant-a"); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
}

func TestBeginSameFingerprintJoinsInFlight(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	first, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow)
	if err != nil {
		t.Fatalf("first Begin failed: %v", err)
	}
	second, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow.Add(time.Second))
	if err != nil {
		t.Fatalf("retry Begin with same request failed: %v", err)
	}
	if second.Fingerprint != first.Fingerprint {
		t.Fatalf("retry fingerprint = %q, want %q", second.Fingerprint, first.Fingerprint)
	}
	if second.Attempts != 2 {
		t.Fatalf("retry attempts = %d, want 2", second.Attempts)
	}
	if got := ledger.Count("tenant-a"); got != 1 {
		t.Fatalf("Count after retry = %d, want 1", got)
	}
}

func TestBeginDifferentFingerprintConflicts(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	first, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow)
	if err != nil {
		t.Fatalf("first Begin failed: %v", err)
	}
	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"b"}`), ledgerNow); !errors.Is(err, impl.ErrFingerprintConflict) {
		t.Fatalf("conflicting Begin error = %v, want ErrFingerprintConflict", err)
	}
	stored, ok := ledger.Get("tenant-a", "order-key")
	if !ok {
		t.Fatal("entry disappeared after fingerprint conflict")
	}
	if stored.Fingerprint != first.Fingerprint {
		t.Fatalf("stored fingerprint = %q, want original %q", stored.Fingerprint, first.Fingerprint)
	}
	if stored.Attempts != 1 {
		t.Fatalf("stored attempts = %d, want 1", stored.Attempts)
	}
}

func TestCommitStoresResultAndReplays(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	completedAt := ledgerNow.Add(2 * time.Second)
	entry, err := ledger.Commit("tenant-a", "order-key", 201, []byte(`{"id":"order-1"}`), completedAt)
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if entry.State != impl.KeyStateCompleted {
		t.Fatalf("state after Commit = %q, want %q", entry.State, impl.KeyStateCompleted)
	}
	if entry.StatusCode != 201 {
		t.Fatalf("status = %d, want 201", entry.StatusCode)
	}
	if string(entry.Response) != `{"id":"order-1"}` {
		t.Fatalf("response = %q, want stored payload", entry.Response)
	}
	if !entry.CompletedAt.Equal(completedAt) {
		t.Fatalf("completed at = %v, want %v", entry.CompletedAt, completedAt)
	}
	replay, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), completedAt.Add(time.Second))
	if err != nil {
		t.Fatalf("replay Begin failed: %v", err)
	}
	if replay.State != impl.KeyStateCompleted || replay.StatusCode != 201 {
		t.Fatalf("replay entry = %+v, want completed with status 201", replay)
	}
	if string(replay.Response) != `{"id":"order-1"}` {
		t.Fatalf("replay response = %q, want stored payload", replay.Response)
	}
	if got := ledger.Pending("tenant-a"); got != 0 {
		t.Fatalf("Pending after Commit = %d, want 0", got)
	}
}

func TestCommitDuplicateSameResultIsIdempotent(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	firstAt := ledgerNow.Add(time.Second)
	first, err := ledger.Commit("tenant-a", "order-key", 200, []byte(`{"ok":true}`), firstAt)
	if err != nil {
		t.Fatalf("first Commit failed: %v", err)
	}
	second, err := ledger.Commit("tenant-a", "order-key", 200, []byte(`{"ok":true}`), firstAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("duplicate Commit with same result failed: %v", err)
	}
	if second.StatusCode != 200 || string(second.Response) != `{"ok":true}` {
		t.Fatalf("duplicate Commit entry = %+v, want original result", second)
	}
	if !second.CompletedAt.Equal(first.CompletedAt) {
		t.Fatalf("duplicate Commit moved completion time: %v -> %v", first.CompletedAt, second.CompletedAt)
	}
	if got := ledger.Count("tenant-a"); got != 1 {
		t.Fatalf("Count after duplicate Commit = %d, want 1", got)
	}
}

func TestCommitDifferentResultConflicts(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "order-key", 201, []byte(`{"id":"order-1"}`), ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("first Commit failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "order-key", 500, []byte(`{"error":"boom"}`), ledgerNow.Add(2*time.Second)); !errors.Is(err, impl.ErrResultConflict) {
		t.Fatalf("conflicting Commit error = %v, want ErrResultConflict", err)
	}
	stored, ok := ledger.Get("tenant-a", "order-key")
	if !ok {
		t.Fatal("entry disappeared after result conflict")
	}
	if stored.StatusCode != 201 || string(stored.Response) != `{"id":"order-1"}` {
		t.Fatalf("stored result = %d %q, want original 201 payload", stored.StatusCode, stored.Response)
	}
}

func TestAbortReleasesKeyForRetry(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := ledger.Abort("tenant-a", "order-key", ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Abort in-flight entry failed: %v", err)
	}
	if _, ok := ledger.Get("tenant-a", "order-key"); ok {
		t.Fatal("aborted entry is still readable")
	}
	if got := ledger.Count("tenant-a"); got != 0 {
		t.Fatalf("Count after Abort = %d, want 0", got)
	}
	retry, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow.Add(2*time.Second))
	if err != nil {
		t.Fatalf("Begin after Abort failed: %v", err)
	}
	if retry.State != impl.KeyStateInFlight || retry.Attempts != 1 {
		t.Fatalf("retry entry = %+v, want fresh in-flight attempt", retry)
	}
}

func TestAbortCompletedKeyRejected(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "order-key", 204, nil, ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := ledger.Abort("tenant-a", "order-key", ledgerNow.Add(2*time.Second)); !errors.Is(err, impl.ErrNotInFlight) {
		t.Fatalf("Abort completed entry error = %v, want ErrNotInFlight", err)
	}
	stored, ok := ledger.Get("tenant-a", "order-key")
	if !ok || stored.State != impl.KeyStateCompleted {
		t.Fatalf("completed entry after rejected Abort = %+v ok=%v", stored, ok)
	}
}

func TestGetReturnsIsolatedCompletedSnapshot(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "order-key", 200, []byte(`{"ok":true}`), ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	first, ok := ledger.Get("tenant-a", "order-key")
	if !ok {
		t.Fatal("Get returned not found for completed key")
	}
	if first.Tenant != "tenant-a" || first.Key != "order-key" {
		t.Fatalf("Get returned %q/%q, want tenant-a/order-key", first.Tenant, first.Key)
	}
	if len(first.Response) == 0 {
		t.Fatal("Get returned empty response")
	}
	first.Response[0] = 'X'
	second, ok := ledger.Get("tenant-a", "order-key")
	if !ok {
		t.Fatal("Get returned not found on second read")
	}
	if string(second.Response) != `{"ok":true}` {
		t.Fatalf("stored response was mutated through Get: %q", second.Response)
	}
}

func TestKeyLimitPerTenant(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxKeysPerTenant = 2
	ledger := impl.NewIdempotencyKeyLedger(cfg)

	if _, err := ledger.Begin("tenant-a", "key-1", ledgerRequest(`{"order":"1"}`), ledgerNow); err != nil {
		t.Fatalf("Begin key-1 failed: %v", err)
	}
	if _, err := ledger.Begin("tenant-a", "key-2", ledgerRequest(`{"order":"2"}`), ledgerNow); err != nil {
		t.Fatalf("Begin key-2 failed: %v", err)
	}
	if _, err := ledger.Begin("tenant-a", "key-3", ledgerRequest(`{"order":"3"}`), ledgerNow); !errors.Is(err, impl.ErrKeyLimit) {
		t.Fatalf("third key error = %v, want ErrKeyLimit", err)
	}
	if got := ledger.Count("tenant-a"); got != 2 {
		t.Fatalf("Count after rejected key = %d, want 2", got)
	}
	if _, ok := ledger.Get("tenant-a", "key-1"); !ok {
		t.Fatal("existing key was evicted by rejected Begin")
	}
}

func TestReapDropsExpiredCompletedEntry(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "order-key", 200, []byte(`{"ok":true}`), ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if got := ledger.Reap(ledgerNow.Add(11 * time.Minute)); got != 1 {
		t.Fatalf("Reap result = %d, want 1", got)
	}
	if _, ok := ledger.Get("tenant-a", "order-key"); ok {
		t.Fatal("expired completed entry is still readable")
	}
	if got := ledger.Count("tenant-a"); got != 0 {
		t.Fatalf("Count after Reap = %d, want 0", got)
	}
}

func TestPendingCountsOnlyInFlight(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "key-1", ledgerRequest(`{"order":"1"}`), ledgerNow); err != nil {
		t.Fatalf("Begin key-1 failed: %v", err)
	}
	if _, err := ledger.Begin("tenant-a", "key-2", ledgerRequest(`{"order":"2"}`), ledgerNow); err != nil {
		t.Fatalf("Begin key-2 failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "key-1", 200, []byte(`{"ok":1}`), ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Commit key-1 failed: %v", err)
	}
	if got := ledger.Pending("tenant-a"); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
	if got := ledger.Count("tenant-a"); got != 2 {
		t.Fatalf("Count = %d, want 2", got)
	}
	if _, err := ledger.Commit("tenant-a", "key-2", 200, []byte(`{"ok":2}`), ledgerNow.Add(2*time.Second)); err != nil {
		t.Fatalf("Commit key-2 failed: %v", err)
	}
	if got := ledger.Pending("tenant-a"); got != 0 {
		t.Fatalf("Pending after all commits = %d, want 0", got)
	}
}

func TestConcurrentBeginRegistersSingleEntry(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	const workers = 12
	var wg sync.WaitGroup
	errs := make([]error, workers)
	entries := make([]impl.LedgerEntry, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			entries[idx], errs[idx] = ledger.Begin("tenant-a", "order-key", ledgerRequest(`{"order":"a"}`), ledgerNow)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d Begin failed: %v", i, err)
		}
	}
	if got := ledger.Count("tenant-a"); got != 1 {
		t.Fatalf("Count after concurrent Begin = %d, want 1", got)
	}
	for i := 1; i < workers; i++ {
		if entries[i].Fingerprint != entries[0].Fingerprint {
			t.Fatalf("worker %d fingerprint = %q, want %q", i, entries[i].Fingerprint, entries[0].Fingerprint)
		}
	}
}

func TestSnapshotRestoreKeepsKeysAndState(t *testing.T) {
	ledger := impl.NewIdempotencyKeyLedger(ledgerConfig())

	if _, err := ledger.Begin("tenant-a", "key-1", ledgerRequest(`{"order":"1"}`), ledgerNow); err != nil {
		t.Fatalf("Begin key-1 failed: %v", err)
	}
	if _, err := ledger.Commit("tenant-a", "key-1", 201, []byte(`{"id":"order-1"}`), ledgerNow.Add(time.Second)); err != nil {
		t.Fatalf("Commit key-1 failed: %v", err)
	}
	if _, err := ledger.Begin("tenant-a", "key-2", ledgerRequest(`{"order":"2"}`), ledgerNow.Add(2*time.Second)); err != nil {
		t.Fatalf("Begin key-2 failed: %v", err)
	}
	snapshot, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewIdempotencyKeyLedger(ledgerConfig())
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	completed, ok := restored.Get("tenant-a", "key-1")
	if !ok || completed.State != impl.KeyStateCompleted {
		t.Fatalf("restored completed entry = %+v ok=%v", completed, ok)
	}
	if completed.StatusCode != 201 || string(completed.Response) != `{"id":"order-1"}` {
		t.Fatalf("restored result = %d %q, want original payload", completed.StatusCode, completed.Response)
	}
	joined, err := restored.Begin("tenant-a", "key-2", ledgerRequest(`{"order":"2"}`), ledgerNow.Add(3*time.Second))
	if err != nil {
		t.Fatalf("Begin on restored in-flight key failed: %v", err)
	}
	if joined.State != impl.KeyStateInFlight || joined.Attempts != 2 {
		t.Fatalf("restored in-flight entry = %+v, want second attempt", joined)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("broken snapshot error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Get("tenant-a", "key-1"); !ok {
		t.Fatal("failed Restore wiped the existing ledger")
	}
}
