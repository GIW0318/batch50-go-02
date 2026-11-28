package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-cloud2-05"
)

func newMatcher() *impl.PlatformImageMatcher {
	return impl.NewPlatformImageMatcher(impl.MatcherLimits{MaxManifests: 8, MaxEntries: 32})
}

func linuxEntry(ref, digest, arch, variant string, kernel int) impl.Entry {
	return impl.Entry{
		Ref:      ref,
		Digest:   digest,
		Platform: impl.Platform{OS: "linux", Arch: arch, Variant: variant},
		Kernel:   kernel,
	}
}

func TestAddManifestRejectsEmptyRef(t *testing.T) {
	m := newMatcher()
	manifest := impl.Manifest{Ref: "  ", Entries: []impl.Entry{linuxEntry("", "sha256:aaa", "amd64", "", 5)}}
	if err := m.AddManifest(manifest); !errors.Is(err, impl.ErrBlankRef) {
		t.Fatalf("want ErrBlankRef, got %v", err)
	}
	if got := m.Count(); got != 0 {
		t.Fatalf("rejected manifest must not be stored, got %d entries", got)
	}
}

func TestAddManifestRejectsDuplicateRef(t *testing.T) {
	m := newMatcher()
	manifest := impl.Manifest{Ref: "app:1", Entries: []impl.Entry{linuxEntry("app:1", "sha256:aaa", "amd64", "", 5)}}
	if err := m.AddManifest(manifest); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if err := m.AddManifest(manifest); !errors.Is(err, impl.ErrDuplicateRef) {
		t.Fatalf("want ErrDuplicateRef, got %v", err)
	}
}

func TestAddManifestCapacityLimit(t *testing.T) {
	m := impl.NewPlatformImageMatcher(impl.MatcherLimits{MaxManifests: 4, MaxEntries: 1})
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{linuxEntry("app:1", "sha256:aaa", "amd64", "", 5)}}); err != nil {
		t.Fatalf("add first manifest: %v", err)
	}
	err := m.AddManifest(impl.Manifest{Ref: "app:2", Entries: []impl.Entry{linuxEntry("app:2", "sha256:bbb", "amd64", "", 5)}})
	if !errors.Is(err, impl.ErrMatcherLimit) {
		t.Fatalf("want ErrMatcherLimit, got %v", err)
	}
	if got := m.Count(); got != 1 {
		t.Fatalf("rejected manifest must not add entries, got %d", got)
	}
}

func TestMatchExactPlatform(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:amd", "amd64", "", 5),
		linuxEntry("app:1", "sha256:arm", "arm64", "v8", 5),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	entry, err := m.Match(impl.Platform{OS: "linux", Arch: "arm64", Variant: "v8"})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if entry.Digest != "sha256:arm" {
		t.Fatalf("want sha256:arm, got %s", entry.Digest)
	}
}

func TestMatchPrefersHighestKernel(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:old", "amd64", "", 4),
		linuxEntry("app:1", "sha256:new", "amd64", "", 7),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	entry, err := m.Match(impl.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if entry.Digest != "sha256:new" {
		t.Fatalf("want sha256:new, got %s", entry.Digest)
	}
}

func TestMatchTieBrokenByDigest(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:bbb", "amd64", "", 6),
		linuxEntry("app:1", "sha256:aaa", "amd64", "", 6),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	entry, err := m.Match(impl.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if entry.Digest != "sha256:aaa" {
		t.Fatalf("want sha256:aaa by digest order, got %s", entry.Digest)
	}
}

func TestMatchRejectsLowKernel(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:old", "amd64", "", 4),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if _, err := m.Match(impl.Platform{OS: "linux", Arch: "amd64", MinKernel: 5}); !errors.Is(err, impl.ErrNoMatch) {
		t.Fatalf("want ErrNoMatch, got %v", err)
	}
}

func TestMatchRejectsBlankPlatform(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:amd", "amd64", "", 5),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if _, err := m.Match(impl.Platform{OS: "", Arch: "amd64"}); !errors.Is(err, impl.ErrInvalidPlatform) {
		t.Fatalf("want ErrInvalidPlatform, got %v", err)
	}
}

func TestRankOrdersByKernelThenDigest(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:f", "amd64", "", 5),
		linuxEntry("app:1", "sha256:e", "amd64", "", 7),
		linuxEntry("app:1", "sha256:d", "amd64", "", 7),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	ranked, err := m.Rank(impl.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("rank: %v", err)
	}
	if len(ranked) != 3 {
		t.Fatalf("want 3 candidates, got %d", len(ranked))
	}
	if ranked[0].Digest != "sha256:d" || ranked[1].Digest != "sha256:e" || ranked[2].Digest != "sha256:f" {
		t.Fatalf("unexpected rank order %v", []string{ranked[0].Digest, ranked[1].Digest, ranked[2].Digest})
	}
}

func TestSetFallbackChainRejectsEmpty(t *testing.T) {
	m := newMatcher()
	if err := m.SetFallbackChain(nil); !errors.Is(err, impl.ErrInvalidPlatform) {
		t.Fatalf("want ErrInvalidPlatform, got %v", err)
	}
	if err := m.SetFallbackChain([]impl.Platform{{OS: "linux", Arch: "amd64", Variant: "v2"}}); err != nil {
		t.Fatalf("set chain: %v", err)
	}
}

func TestFallbackUsesDeclaredChain(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:amd", "amd64", "", 5),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if err := m.SetFallbackChain([]impl.Platform{{OS: "linux", Arch: "amd64"}}); err != nil {
		t.Fatalf("set chain: %v", err)
	}
	entry, err := m.Fallback(impl.Platform{OS: "linux", Arch: "riscv64"})
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if entry.Digest != "sha256:amd" {
		t.Fatalf("want sha256:amd from declared chain, got %s", entry.Digest)
	}
}

func TestPinOverridesRanking(t *testing.T) {
	m := newMatcher()
	pinned := impl.Platform{OS: "linux", Arch: "amd64"}
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:low", "amd64", "", 5),
		linuxEntry("app:1", "sha256:high", "amd64", "", 9),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if err := m.Pin("sha256:low", pinned); err != nil {
		t.Fatalf("pin: %v", err)
	}
	entry, err := m.Match(pinned)
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if entry.Digest != "sha256:low" {
		t.Fatalf("pinned digest must win, got %s", entry.Digest)
	}
	if err := m.Pin("sha256:missing", pinned); !errors.Is(err, impl.ErrUnknownDigest) {
		t.Fatalf("want ErrUnknownDigest, got %v", err)
	}
}

func TestResolveAndVerifyDigest(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:only", "amd64", "", 5),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	entry, err := m.Resolve("app:1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if entry.Digest != "sha256:only" {
		t.Fatalf("want sha256:only, got %s", entry.Digest)
	}
	if err := m.Verify("sha256:only"); err != nil {
		t.Fatalf("verify known digest: %v", err)
	}
	if err := m.Verify("sha256:absent"); !errors.Is(err, impl.ErrUnknownDigest) {
		t.Fatalf("want ErrUnknownDigest, got %v", err)
	}
}

func TestSnapshotRestoreKeepsEntries(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:amd", "amd64", "", 6),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newMatcher()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Count(); got != 1 {
		t.Fatalf("want 1 entry after restore, got %d", got)
	}
	entry, err := restored.Match(impl.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("match after restore: %v", err)
	}
	if entry.Digest != "sha256:amd" {
		t.Fatalf("want sha256:amd, got %s", entry.Digest)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	m := newMatcher()
	if err := m.AddManifest(impl.Manifest{Ref: "app:1", Entries: []impl.Entry{
		linuxEntry("app:1", "sha256:amd", "amd64", "", 6),
	}}); err != nil {
		t.Fatalf("add manifest: %v", err)
	}
	if err := m.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if got := m.Count(); got != 1 {
		t.Fatalf("failed restore must keep entries, got %d", got)
	}
}
