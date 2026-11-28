package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server-03"
)

var freshnessBase = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

func freshnessEntry(body string, storedAt time.Time) impl.Entry {
	return impl.Entry{
		Status:   200,
		StoredAt: storedAt,
		MaxAge:   300 * time.Second,
		ETag:     "\"" + body + "\"",
		Body:     []byte(body),
	}
}

func mustStoreEntry(t *testing.T, p *impl.CacheFreshnessPlanner, key string, e impl.Entry) {
	t.Helper()
	if err := p.Store(key, e); err != nil {
		t.Fatalf("Store(%q): %v", key, err)
	}
}

func TestStoreRejectsBlankKey(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	if err := p.Store("   ", freshnessEntry("payload", freshnessBase)); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("blank key error = %v, want ErrInvalidKey", err)
	}
}

func TestStoreRejectsNoStoreEntry(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("payload", freshnessBase)
	e.NoStore = true
	if err := p.Store("product/1", e); !errors.Is(err, impl.ErrNoStore) {
		t.Fatalf("no-store error = %v, want ErrNoStore", err)
	}
	if _, ok := p.Entry("product/1"); ok {
		t.Fatal("no-store entry was persisted")
	}
	if _, err := p.Lookup("product/1", freshnessBase); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("lookup after rejected no-store = %v, want ErrKeyNotFound", err)
	}
}

func TestStoreRejectsPrivateInSharedRole(t *testing.T) {
	e := freshnessEntry("payload", freshnessBase)
	e.Private = true
	shared := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{Shared: true, MaxEntries: 16})
	if err := shared.Store("account/1", e); !errors.Is(err, impl.ErrPrivateShared) {
		t.Fatalf("shared planner private error = %v, want ErrPrivateShared", err)
	}
	private := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{Shared: false, MaxEntries: 16})
	if err := private.Store("account/1", e); err != nil {
		t.Fatalf("private planner rejected private entry: %v", err)
	}
}

func TestStoreRejectsDuplicateKey(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	mustStoreEntry(t, p, "product/1", freshnessEntry("first", freshnessBase))
	err := p.Store("product/1", freshnessEntry("second", freshnessBase))
	if !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("duplicate store error = %v, want ErrKeyExists", err)
	}
	got, ok := p.Entry("product/1")
	if !ok || string(got.Body) != "first" {
		t.Fatalf("duplicate store replaced entry: %+v ok=%v", got, ok)
	}
}

func TestLookupMissingKeyReportsMiss(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	verdict, err := p.Lookup("product/absent", freshnessBase)
	if !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("missing lookup = %v, want ErrKeyNotFound", err)
	}
	if verdict.Action != impl.ActionMiss {
		t.Fatalf("missing action = %q, want %q", verdict.Action, impl.ActionMiss)
	}
}

func TestLookupFreshEntryTakesLargestAge(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("payload", freshnessBase.Add(-10*time.Second))
	e.InitialAge = 30 * time.Second
	e.MaxAge = 300 * time.Second
	mustStoreEntry(t, p, "product/1", e)
	verdict, err := p.Lookup("product/1", freshnessBase)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if verdict.Action != impl.ActionFresh {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionFresh)
	}
	if verdict.Age != 30*time.Second {
		t.Fatalf("age = %v, want the larger upstream age 30s", verdict.Age)
	}
	if verdict.FreshFor != 270*time.Second {
		t.Fatalf("fresh remaining = %v, want 270s", verdict.FreshFor)
	}
	if verdict.Source != impl.SourceCache {
		t.Fatalf("source = %q, want %q", verdict.Source, impl.SourceCache)
	}
}

func TestLookupMustRevalidateDemandsRevalidation(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("payload", freshnessBase.Add(-120*time.Second))
	e.MaxAge = 60 * time.Second
	e.MustRevalidate = true
	mustStoreEntry(t, p, "stock/1", e)
	verdict, err := p.Lookup("stock/1", freshnessBase)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if verdict.Action != impl.ActionRevalidate {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionRevalidate)
	}
}

func TestSharedRolePrefersSMaxAge(t *testing.T) {
	e := freshnessEntry("payload", freshnessBase.Add(-120*time.Second))
	e.MaxAge = 600 * time.Second
	e.SMaxAge = 60 * time.Second
	shared := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{Shared: true, MaxEntries: 16})
	mustStoreEntry(t, shared, "product/1", e)
	verdict, err := shared.Lookup("product/1", freshnessBase)
	if err != nil {
		t.Fatalf("shared Lookup: %v", err)
	}
	if verdict.Action != impl.ActionRevalidate {
		t.Fatalf("shared action = %q, want revalidation on the sixty second shared lifetime", verdict.Action)
	}
	private := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{Shared: false, MaxEntries: 16})
	mustStoreEntry(t, private, "product/1", e)
	verdict, err = private.Lookup("product/1", freshnessBase)
	if err != nil {
		t.Fatalf("private Lookup: %v", err)
	}
	if verdict.Action != impl.ActionFresh {
		t.Fatalf("private action = %q, want fresh on the ten minute browser lifetime", verdict.Action)
	}
}

func TestLookupServesStaleWithinWindow(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("payload", freshnessBase.Add(-120*time.Second))
	e.MaxAge = 60 * time.Second
	e.StaleWhileRevalidate = 120 * time.Second
	mustStoreEntry(t, p, "product/1", e)
	verdict, err := p.Lookup("product/1", freshnessBase)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if verdict.Action != impl.ActionStale {
		t.Fatalf("action = %q, want %q inside the stale window", verdict.Action, impl.ActionStale)
	}
	if !verdict.Degraded {
		t.Fatal("stale reuse must be marked degraded")
	}
}

func TestRevalidateNotModifiedKeepsEntry(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("cached", freshnessBase.Add(-90*time.Second))
	e.MaxAge = 600 * time.Second
	e.ETag = "\"v1\""
	mustStoreEntry(t, p, "product/1", e)
	verdict, err := p.Revalidate("product/1", freshnessBase, true)
	if err != nil {
		t.Fatalf("Revalidate not modified: %v", err)
	}
	if verdict.Action != impl.ActionFresh || verdict.Source != impl.SourceRevalidated {
		t.Fatalf("revalidated verdict = %+v, want fresh from revalidation", verdict)
	}
	got, ok := p.Entry("product/1")
	if !ok || string(got.Body) != "cached" || got.ETag != "\"v1\"" {
		t.Fatalf("entry after 304 = %+v ok=%v, want cached body kept", got, ok)
	}
	if p.Stats().Revalidations != 1 {
		t.Fatalf("revalidations = %d, want 1", p.Stats().Revalidations)
	}
}

func TestRevalidateModifiedReplacesEntry(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("stale", freshnessBase.Add(-120*time.Second))
	e.MaxAge = 60 * time.Second
	mustStoreEntry(t, p, "product/1", e)
	verdict, err := p.Revalidate("product/1", freshnessBase, false)
	if err != nil {
		t.Fatalf("Revalidate modified: %v", err)
	}
	if verdict.Action != impl.ActionOrigin || verdict.Source != impl.SourceOrigin {
		t.Fatalf("modified verdict = %+v, want an origin fetch", verdict)
	}
	if _, ok := p.Entry("product/1"); ok {
		t.Fatal("stale entry survived a modified revalidation")
	}
	if _, err := p.Lookup("product/1", freshnessBase); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("lookup after invalidation = %v, want ErrKeyNotFound", err)
	}
	if p.Stats().OriginFetches != 1 {
		t.Fatalf("origin fetches = %d, want 1", p.Stats().OriginFetches)
	}
}

func TestKeySeparatesVaryValues(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16, MaxVary: 4})
	if err := p.SetVary("docs/1", []string{"Accept", "Accept-Language"}); err != nil {
		t.Fatalf("SetVary: %v", err)
	}
	if err := p.SetVary("docs/1", nil); !errors.Is(err, impl.ErrBadVary) {
		t.Fatalf("empty vary error = %v, want ErrBadVary", err)
	}
	req := impl.Request{
		Method: "GET",
		Path:   "/docs/1",
		Headers: map[string]string{
			"Accept":          "application/json",
			"Accept-Language": "en",
		},
	}
	first, err := p.Key(req)
	if err != nil || first == "" {
		t.Fatalf("Key = %q err=%v, want a non-empty key", first, err)
	}
	second, err := p.Key(req)
	if err != nil || second != first {
		t.Fatalf("repeated Key = %q err=%v, want %q", second, err, first)
	}
	req.Headers["Accept"] = "text/html"
	third, err := p.Key(req)
	if err != nil {
		t.Fatalf("Key with other accept: %v", err)
	}
	if third == first {
		t.Fatalf("Key ignored the vary header value: %q", third)
	}
}

func TestConcurrentLookupSingleOriginFiller(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	e := freshnessEntry("payload", freshnessBase.Add(-120*time.Second))
	e.MaxAge = 60 * time.Second
	mustStoreEntry(t, p, "hot/1", e)
	const callers = 8
	type result struct {
		verdict impl.Verdict
		err     error
	}
	results := make([]result, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			verdict, err := p.Lookup("hot/1", freshnessBase)
			results[i] = result{verdict: verdict, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	origins, waits := 0, 0
	for _, r := range results {
		if r.err != nil {
			t.Fatalf("concurrent Lookup failed: %v", r.err)
		}
		switch r.verdict.Action {
		case impl.ActionOrigin:
			origins++
		case impl.ActionWait:
			waits++
		default:
			t.Fatalf("unexpected concurrent action %q", r.verdict.Action)
		}
	}
	if origins != 1 || waits != callers-1 {
		t.Fatalf("origins = %d waits = %d, want 1 and %d", origins, waits, callers-1)
	}
}

func TestPurgeRemovesEntry(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	mustStoreEntry(t, p, "product/1", freshnessEntry("payload", freshnessBase))
	if err := p.Purge("product/1"); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if _, err := p.Lookup("product/1", freshnessBase); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("lookup after purge = %v, want ErrKeyNotFound", err)
	}
	if err := p.Purge("product/1"); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("second purge = %v, want ErrKeyNotFound", err)
	}
	if p.Stats().Purges != 1 {
		t.Fatalf("purges = %d, want 1", p.Stats().Purges)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16, MaxVary: 4})
	mustStoreEntry(t, p, "product/1", freshnessEntry("one", freshnessBase.Add(-10*time.Second)))
	mustStoreEntry(t, p, "product/2", freshnessEntry("two", freshnessBase.Add(-10*time.Second)))
	if err := p.SetVary("product/1", []string{"Accept"}); err != nil {
		t.Fatalf("SetVary: %v", err)
	}
	blob, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewCacheFreshnessPlanner(impl.PlannerOptions{MaxEntries: 16})
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got, ok := restored.Entry("product/1")
	if !ok || string(got.Body) != "one" {
		t.Fatalf("restored entry = %+v ok=%v, want body one", got, ok)
	}
	verdict, err := restored.Lookup("product/2", freshnessBase)
	if err != nil || verdict.Action != impl.ActionFresh {
		t.Fatalf("restored lookup = %+v err=%v, want a fresh verdict", verdict, err)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Entry("product/1"); !ok {
		t.Fatal("failed restore discarded the live entry table")
	}
}
