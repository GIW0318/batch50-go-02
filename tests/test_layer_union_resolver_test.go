package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt-01"
)

func unionLimits() impl.Limits {
	return impl.Limits{MaxLayers: 3, MaxEntriesPerLayer: 4, MaxPathDepth: 4}
}

func unionFile(path string, size int64) impl.Entry {
	return impl.Entry{Path: path, Kind: impl.KindFile, Size: size, Mode: 0o644}
}

func unionDir(path string) impl.Entry {
	return impl.Entry{Path: path, Kind: impl.KindDir, Mode: 0o755}
}

func unionFixture(t *testing.T) *impl.LayerUnionResolver {
	t.Helper()
	r := impl.NewLayerUnionResolver(unionLimits())
	if err := r.AddLayer("lower", []impl.Entry{
		unionDir("/etc"),
		unionFile("/etc/app.conf", 10),
		unionDir("/var"),
		unionDir("/var/log"),
		unionFile("/var/log/old.log", 5),
	}); err != nil {
		t.Fatalf("AddLayer lower failed: %v", err)
	}
	if err := r.AddLayer("upper", []impl.Entry{
		unionDir("/etc"),
		unionFile("/etc/app.conf", 40),
	}); err != nil {
		t.Fatalf("AddLayer upper failed: %v", err)
	}
	if err := r.SetUpper("upper"); err != nil {
		t.Fatalf("SetUpper failed: %v", err)
	}
	return r
}

func TestAddLayerRejectsBlankAndDuplicateID(t *testing.T) {
	r := impl.NewLayerUnionResolver(unionLimits())

	if err := r.AddLayer("  ", []impl.Entry{unionDir("/a")}); !errors.Is(err, impl.ErrBlankLayer) {
		t.Fatalf("blank layer id error = %v, want ErrBlankLayer", err)
	}
	if err := r.AddLayer("base", nil); err != nil {
		t.Fatalf("first AddLayer failed: %v", err)
	}
	if err := r.AddLayer("base", nil); !errors.Is(err, impl.ErrLayerExists) {
		t.Fatalf("duplicate layer error = %v, want ErrLayerExists", err)
	}
}

func TestAddLayerEnforcesLimits(t *testing.T) {
	capped := impl.NewLayerUnionResolver(impl.Limits{MaxLayers: 2, MaxEntriesPerLayer: 2, MaxPathDepth: 3})
	err := capped.AddLayer("wide", []impl.Entry{
		unionFile("/a", 1),
		unionFile("/b", 2),
		unionFile("/c", 3),
	})
	if !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("entry limit error = %v, want ErrEntryLimit", err)
	}
	if got := len(capped.Layers()); got != 0 {
		t.Fatalf("rejected layer left %d layers behind, want 0", got)
	}

	if err := capped.AddLayer("first", nil); err != nil {
		t.Fatalf("AddLayer first failed: %v", err)
	}
	if err := capped.AddLayer("second", nil); err != nil {
		t.Fatalf("AddLayer second failed: %v", err)
	}
	if err := capped.AddLayer("third", nil); !errors.Is(err, impl.ErrLayerLimit) {
		t.Fatalf("layer limit error = %v, want ErrLayerLimit", err)
	}

	deep := impl.NewLayerUnionResolver(impl.Limits{MaxLayers: 3, MaxEntriesPerLayer: 4, MaxPathDepth: 2})
	if err := deep.AddLayer("deep", []impl.Entry{unionFile("/a/b/c", 1)}); !errors.Is(err, impl.ErrPathTooDeep) {
		t.Fatalf("deep path error = %v, want ErrPathTooDeep", err)
	}
}

func TestAddLayerRejectsInvalidEntryKind(t *testing.T) {
	r := impl.NewLayerUnionResolver(unionLimits())
	err := r.AddLayer("weird", []impl.Entry{{Path: "/run/sock", Kind: "socket", Mode: 0o600}})
	if !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidKind", err)
	}
	if len(r.Layers()) != 0 {
		t.Fatalf("layer count = %d after rejected kind, want 0", len(r.Layers()))
	}
}

func TestSetUpperRequiresExistingLayer(t *testing.T) {
	r := impl.NewLayerUnionResolver(unionLimits())
	if err := r.SetUpper("missing"); !errors.Is(err, impl.ErrLayerNotFound) {
		t.Fatalf("SetUpper on missing layer error = %v, want ErrLayerNotFound", err)
	}
	if err := r.AddLayer("base", []impl.Entry{unionDir("/")}); err != nil {
		t.Fatalf("AddLayer base failed: %v", err)
	}
	if err := r.SetUpper("base"); err != nil {
		t.Fatalf("SetUpper on existing layer failed: %v", err)
	}
	infos := r.Layers()
	if len(infos) != 1 || infos[0].ID != "base" || !infos[0].Upper {
		t.Fatalf("layers after SetUpper = %+v, want single upper base", infos)
	}
}

func TestLookupPrefersTopmostLayer(t *testing.T) {
	r := unionFixture(t)

	entry, ok, err := r.Lookup("/etc/app.conf")
	if err != nil {
		t.Fatalf("Lookup existing path failed: %v", err)
	}
	if !ok || entry.Size != 40 || entry.Kind != impl.KindFile {
		t.Fatalf("topmost entry = %+v ok=%v, want upper copy with size 40", entry, ok)
	}
	dir, ok, err := r.Lookup("/etc")
	if err != nil || !ok || dir.Kind != impl.KindDir {
		t.Fatalf("Lookup directory = %+v ok=%v err=%v, want directory", dir, ok, err)
	}
	if _, ok, err := r.Lookup("/etc/missing.conf"); err != nil || ok {
		t.Fatalf("Lookup missing = ok=%v err=%v, want not found and nil error", ok, err)
	}
}

func TestLookupRejectsMalformedPath(t *testing.T) {
	r := unionFixture(t)

	for _, bad := range []string{"etc/app.conf", "", "/etc/../app.conf", "  "} {
		if _, _, err := r.Lookup(bad); !errors.Is(err, impl.ErrInvalidPath) {
			t.Fatalf("Lookup(%q) error = %v, want ErrInvalidPath", bad, err)
		}
	}
}

func TestListMergesLayersInSortedOrder(t *testing.T) {
	r := impl.NewLayerUnionResolver(unionLimits())
	if err := r.AddLayer("lower", []impl.Entry{
		unionDir("/data"),
		unionFile("/data/b", 1),
		unionFile("/data/a", 2),
	}); err != nil {
		t.Fatalf("AddLayer lower failed: %v", err)
	}
	if err := r.AddLayer("upper", []impl.Entry{
		unionDir("/data"),
		unionFile("/data/c", 3),
	}); err != nil {
		t.Fatalf("AddLayer upper failed: %v", err)
	}
	if err := r.SetUpper("upper"); err != nil {
		t.Fatalf("SetUpper failed: %v", err)
	}

	children, err := r.List("/data")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(children) != 3 {
		t.Fatalf("List returned %d children, want 3: %+v", len(children), children)
	}
	want := []string{"/data/a", "/data/b", "/data/c"}
	for i, path := range want {
		if children[i].Path != path {
			t.Fatalf("child %d = %q, want %q (full %+v)", i, children[i].Path, path, children)
		}
	}
}

func TestListOnFileReturnsTypeConflict(t *testing.T) {
	r := unionFixture(t)

	if _, err := r.List("/etc/app.conf"); !errors.Is(err, impl.ErrTypeConflict) {
		t.Fatalf("List on file error = %v, want ErrTypeConflict", err)
	}
	if _, err := r.List("/no/such/dir"); !errors.Is(err, impl.ErrNotVisible) {
		t.Fatalf("List on missing dir error = %v, want ErrNotVisible", err)
	}
}

func TestWhiteoutHidesLowerEntry(t *testing.T) {
	r := unionFixture(t)
	if _, ok, _ := r.Lookup("/var/log/old.log"); !ok {
		t.Fatal("precondition failed: lower log file should be visible")
	}

	if err := r.Whiteout("/var/log/old.log"); err != nil {
		t.Fatalf("Whiteout failed: %v", err)
	}
	entry, ok, err := r.Lookup("/var/log/old.log")
	if err != nil {
		t.Fatalf("Lookup after whiteout failed: %v", err)
	}
	if ok {
		t.Fatalf("whiteout target still visible as %+v", entry)
	}
}

func TestWhiteoutRequiresVisiblePathAndUpper(t *testing.T) {
	noUpper := impl.NewLayerUnionResolver(unionLimits())
	if err := noUpper.AddLayer("lower", []impl.Entry{unionFile("/x", 1)}); err != nil {
		t.Fatalf("AddLayer failed: %v", err)
	}
	if err := noUpper.Whiteout("/x"); !errors.Is(err, impl.ErrNoUpper) {
		t.Fatalf("Whiteout without upper error = %v, want ErrNoUpper", err)
	}

	r := unionFixture(t)
	if err := r.Whiteout("/var/log/missing.log"); !errors.Is(err, impl.ErrNotVisible) {
		t.Fatalf("Whiteout on missing path error = %v, want ErrNotVisible", err)
	}
}

func TestOpaqueDirectoryHidesLowerContent(t *testing.T) {
	r := unionFixture(t)

	if err := r.SetOpaque("/var/log"); err != nil {
		t.Fatalf("SetOpaque failed: %v", err)
	}
	if _, ok, err := r.Lookup("/var/log/old.log"); err != nil || ok {
		t.Fatalf("lower log after opaque = ok=%v err=%v, want hidden", ok, err)
	}
	children, err := r.List("/var/log")
	if err != nil {
		t.Fatalf("List opaque directory failed: %v", err)
	}
	if len(children) != 0 {
		t.Fatalf("opaque directory still lists lower children: %+v", children)
	}
}

func TestCreateWritesToUpperAndRejectsTypeConflict(t *testing.T) {
	r := unionFixture(t)

	if err := r.Create("/etc/app.conf", unionFile("", 99)); err != nil {
		t.Fatalf("Create over existing file failed: %v", err)
	}
	entry, ok, err := r.Lookup("/etc/app.conf")
	if err != nil || !ok || entry.Size != 99 {
		t.Fatalf("created entry = %+v ok=%v err=%v, want size 99", entry, ok, err)
	}
	if err := r.Create("/etc", unionFile("", 1)); !errors.Is(err, impl.ErrTypeConflict) {
		t.Fatalf("file over directory error = %v, want ErrTypeConflict", err)
	}
	if err := r.Create("/etc/new.conf", unionFile("", 7)); err != nil {
		t.Fatalf("Create new file failed: %v", err)
	}
	if created, ok, err := r.Lookup("/etc/new.conf"); err != nil || !ok || created.Size != 7 {
		t.Fatalf("new file = %+v ok=%v err=%v, want size 7", created, ok, err)
	}
}

func TestRenameFilePreservesSizeAndRejectsMissingSource(t *testing.T) {
	r := unionFixture(t)

	if err := r.Create("/etc/app.conf", unionFile("", 21)); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := r.Rename("/etc/app.conf", "/etc/service.conf"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	entry, ok, err := r.Lookup("/etc/service.conf")
	if err != nil || !ok || entry.Size != 21 || entry.Kind != impl.KindFile {
		t.Fatalf("renamed entry = %+v ok=%v err=%v, want file size 21", entry, ok, err)
	}
	if err := r.Rename("/etc/missing.conf", "/etc/other.conf"); !errors.Is(err, impl.ErrNotVisible) {
		t.Fatalf("Rename missing source error = %v, want ErrNotVisible", err)
	}
}

func TestExplainReportsWinnerAndShadowed(t *testing.T) {
	r := unionFixture(t)

	trace, err := r.Explain("/etc/app.conf")
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if !trace.Visible || trace.Winner != "upper" || trace.Kind != impl.KindFile || trace.Whiteout {
		t.Fatalf("trace = %+v, want visible upper file without whiteout", trace)
	}
	if len(trace.Shadowed) != 1 || trace.Shadowed[0] != "lower" {
		t.Fatalf("shadowed = %v, want [lower]", trace.Shadowed)
	}
	hidden, err := r.Explain("/etc/absent.conf")
	if err != nil {
		t.Fatalf("Explain missing path failed: %v", err)
	}
	if hidden.Visible {
		t.Fatalf("trace for missing path = %+v, want invisible", hidden)
	}
}

func TestSnapshotRestoreKeepsUnion(t *testing.T) {
	r := unionFixture(t)
	if err := r.Create("/etc/app.conf", unionFile("", 55)); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewLayerUnionResolver(unionLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	entry, ok, err := restored.Lookup("/etc/app.conf")
	if err != nil || !ok || entry.Size != 55 {
		t.Fatalf("restored entry = %+v ok=%v err=%v, want size 55", entry, ok, err)
	}

	if err := restored.Restore([]byte(`{"layers":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	kept, ok, err := restored.Lookup("/etc/app.conf")
	if err != nil || !ok || kept.Size != 55 {
		t.Fatalf("corrupt Restore damaged state: %+v ok=%v err=%v", kept, ok, err)
	}
}
