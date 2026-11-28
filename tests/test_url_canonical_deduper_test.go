package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl-02"
)

func deduperConfig() impl.Config {
	return impl.Config{
		Rules:        impl.Rules{TrackingParams: []string{"utm_source", "gclid"}, MaxAliasDepth: 4},
		MaxQueue:     16,
		DefaultQuota: 4,
	}
}

func newDeduper() *impl.UrlCanonicalDeduper {
	return impl.NewUrlCanonicalDeduper(deduperConfig())
}

func TestCanonicalRejectsEmptyURL(t *testing.T) {
	d := newDeduper()
	if _, err := d.Canonical("   "); !errors.Is(err, impl.ErrEmptyURL) {
		t.Fatalf("blank url error = %v, want ErrEmptyURL", err)
	}
	if _, err := d.Canonical(""); !errors.Is(err, impl.ErrEmptyURL) {
		t.Fatalf("empty url error = %v, want ErrEmptyURL", err)
	}
}

func TestCanonicalRejectsUnsupportedScheme(t *testing.T) {
	d := newDeduper()
	if _, err := d.Canonical("ftp://crawl.example/pub/file.zip"); !errors.Is(err, impl.ErrUnsupportedScheme) {
		t.Fatalf("ftp scheme error = %v, want ErrUnsupportedScheme", err)
	}
}

func TestCanonicalRequiresHost(t *testing.T) {
	d := newDeduper()
	if _, err := d.Canonical("http:///nothing"); !errors.Is(err, impl.ErrMissingHost) {
		t.Fatalf("hostless url error = %v, want ErrMissingHost", err)
	}
}

func TestCanonicalNormalizesHostAndPort(t *testing.T) {
	d := newDeduper()
	got, err := d.Canonical("HTTP://Crawl.Example.:80/Index")
	if err != nil {
		t.Fatalf("Canonical failed: %v", err)
	}
	if got.Scheme != "http" || got.Host != "crawl.example" || got.Path != "/Index" {
		t.Fatalf("canonical = %+v, want scheme http host crawl.example path /Index", got)
	}
	if got.Text != "http://crawl.example/Index" {
		t.Fatalf("canonical text = %q, want http://crawl.example/Index", got.Text)
	}
}

func TestCanonicalFoldsDotSegments(t *testing.T) {
	d := newDeduper()
	got, err := d.Canonical("https://crawl.example:443/a/./b/../c/")
	if err != nil {
		t.Fatalf("Canonical failed: %v", err)
	}
	if got.Path != "/a/c/" {
		t.Fatalf("canonical path = %q, want /a/c/", got.Path)
	}
	if got.Text != "https://crawl.example/a/c/" {
		t.Fatalf("canonical text = %q, want https://crawl.example/a/c/", got.Text)
	}
}

func TestCanonicalDecodesOnlyUnreservedEscapes(t *testing.T) {
	d := newDeduper()
	got, err := d.Canonical("http://crawl.example/%7Euser/a%2Fb")
	if err != nil {
		t.Fatalf("Canonical failed: %v", err)
	}
	if got.Path != "/~user/a%2Fb" {
		t.Fatalf("canonical path = %q, want /~user/a%%2Fb", got.Path)
	}
}

func TestCanonicalSortsQueryAndDropsTracking(t *testing.T) {
	d := newDeduper()
	got, err := d.Canonical("http://crawl.example/list?b=2&a=1&utm_source=feed&gclid=xyz")
	if err != nil {
		t.Fatalf("Canonical failed: %v", err)
	}
	if got.Query != "a=1&b=2" {
		t.Fatalf("canonical query = %q, want a=1&b=2", got.Query)
	}
	if got.Text != "http://crawl.example/list?a=1&b=2" {
		t.Fatalf("canonical text = %q", got.Text)
	}
}

func TestCanonicalDropsFragment(t *testing.T) {
	d := newDeduper()
	got, err := d.Canonical("http://crawl.example/p#section-2")
	if err != nil {
		t.Fatalf("Canonical failed: %v", err)
	}
	if got.Fragment != "" || got.Text != "http://crawl.example/p" {
		t.Fatalf("canonical = %+v, want the fragment removed", got)
	}
}

func TestFingerprintStableForEquivalentURLs(t *testing.T) {
	d := newDeduper()
	first, err := d.Fingerprint("HTTP://Crawl.Example:80/a?b=2&a=1")
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	second, err := d.Fingerprint("http://crawl.example/a?a=1&b=2")
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	if first == "" || first != second {
		t.Fatalf("fingerprints differ: %q vs %q", first, second)
	}
	other, err := d.Fingerprint("http://crawl.example/b")
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	if other == first {
		t.Fatalf("distinct urls share fingerprint %q", first)
	}
}

func TestAddKeepsHighestPriority(t *testing.T) {
	d := newDeduper()
	added, err := d.Add("http://crawl.example/a", 5)
	if err != nil || !added {
		t.Fatalf("first Add = %v,%v want true,nil", added, err)
	}
	added, err = d.Add("HTTP://CRAWL.EXAMPLE:80/a", 5)
	if err != nil || added {
		t.Fatalf("duplicate Add = %v,%v want false,nil", added, err)
	}
	added, err = d.Add("http://crawl.example/a", 3)
	if err != nil || added {
		t.Fatalf("lower priority Add = %v,%v want false,nil", added, err)
	}
	added, err = d.Add("http://crawl.example/a", 8)
	if err != nil || !added {
		t.Fatalf("higher priority Add = %v,%v want true,nil", added, err)
	}
	next := d.Next(10)
	if len(next) != 1 || next[0] != "http://crawl.example/a" {
		t.Fatalf("Next = %v, want exactly one canonical url", next)
	}
}

func TestAddEnforcesHostQuota(t *testing.T) {
	d := impl.NewUrlCanonicalDeduper(impl.Config{
		Rules:        impl.Rules{TrackingParams: []string{"utm_source"}, MaxAliasDepth: 3},
		MaxQueue:     32,
		DefaultQuota: 2,
	})
	if _, err := d.Add("http://crawl.example/a", 1); err != nil {
		t.Fatalf("first Add failed: %v", err)
	}
	if _, err := d.Add("http://crawl.example/b", 1); err != nil {
		t.Fatalf("second Add failed: %v", err)
	}
	if _, err := d.Add("http://crawl.example/c", 1); !errors.Is(err, impl.ErrHostQuota) {
		t.Fatalf("third Add error = %v, want ErrHostQuota", err)
	}
	if _, err := d.Add("http://other.example/a", 1); err != nil {
		t.Fatalf("Add for another host failed: %v", err)
	}
}

func TestAliasRejectsCycle(t *testing.T) {
	d := newDeduper()
	if err := d.Alias("http://crawl.example/a", "http://crawl.example/b"); err != nil {
		t.Fatalf("first Alias failed: %v", err)
	}
	if err := d.Alias("http://crawl.example/b", "http://crawl.example/a"); !errors.Is(err, impl.ErrAliasCycle) {
		t.Fatalf("cycle Alias error = %v, want ErrAliasCycle", err)
	}
}

func TestResolveFollowsAliasChain(t *testing.T) {
	d := newDeduper()
	if err := d.Alias("http://crawl.example/a", "http://crawl.example/b"); err != nil {
		t.Fatalf("Alias a->b failed: %v", err)
	}
	if err := d.Alias("http://crawl.example/b", "http://crawl.example/c"); err != nil {
		t.Fatalf("Alias b->c failed: %v", err)
	}
	got, err := d.Resolve("http://crawl.example/a")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if got != "http://crawl.example/c" {
		t.Fatalf("Resolve = %q, want http://crawl.example/c", got)
	}
	plain, err := d.Resolve("HTTP://Crawl.Example:80/d")
	if err != nil {
		t.Fatalf("Resolve without alias failed: %v", err)
	}
	if plain != "http://crawl.example/d" {
		t.Fatalf("Resolve without alias = %q, want the canonical form", plain)
	}
}

func TestNextOrdersByPriority(t *testing.T) {
	d := newDeduper()
	for _, item := range []struct {
		raw  string
		prio int
	}{
		{"http://crawl.example/low", 1},
		{"http://crawl.example/high", 9},
		{"http://crawl.example/mid", 5},
	} {
		if _, err := d.Add(item.raw, item.prio); err != nil {
			t.Fatalf("Add(%s) failed: %v", item.raw, err)
		}
	}

	next := d.Next(3)
	want := []string{
		"http://crawl.example/high",
		"http://crawl.example/mid",
		"http://crawl.example/low",
	}
	if len(next) != len(want) {
		t.Fatalf("Next = %v, want %v", next, want)
	}
	for i := range want {
		if next[i] != want[i] {
			t.Fatalf("Next = %v, want %v", next, want)
		}
	}
}

func TestSnapshotRestoreRejectsCorrupt(t *testing.T) {
	d := newDeduper()
	if _, err := d.Add("http://crawl.example/a", 4); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := d.Add("http://crawl.example/b", 2); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if err := d.Alias("http://crawl.example/a", "http://crawl.example/b"); err != nil {
		t.Fatalf("Alias failed: %v", err)
	}
	before := d.Stats()
	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newDeduper()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := restored.Stats()
	if after.Queued != before.Queued || after.Distinct != before.Distinct || after.Aliases != before.Aliases {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	target, err := restored.Resolve("http://crawl.example/a")
	if err != nil {
		t.Fatalf("Resolve after Restore failed: %v", err)
	}
	if target != "http://crawl.example/b" {
		t.Fatalf("restored alias target = %q, want http://crawl.example/b", target)
	}

	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Stats(); got.Queued != before.Queued {
		t.Fatalf("corrupt Restore changed state: %+v", got)
	}
}
