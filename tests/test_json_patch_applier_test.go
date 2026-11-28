package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-app-server-04"
)

func newPatchApplier() *impl.JsonPatchApplier {
	return impl.NewJsonPatchApplier(impl.Limits{MaxOps: 16, MaxDepth: 8, MaxNodes: 128})
}

func mustParseDoc(t *testing.T, a *impl.JsonPatchApplier, raw string) impl.Document {
	t.Helper()
	doc, err := a.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse(%s): %v", raw, err)
	}
	return doc
}

func mustResolve(t *testing.T, a *impl.JsonPatchApplier, doc impl.Document, pointer string) impl.Value {
	t.Helper()
	v, err := a.Resolve(doc, pointer)
	if err != nil {
		t.Fatalf("Resolve(%q): %v", pointer, err)
	}
	return v
}

func TestParseRejectsInvalidJSON(t *testing.T) {
	a := newPatchApplier()
	if _, err := a.Parse([]byte(`{"a":`)); !errors.Is(err, impl.ErrBadDocument) {
		t.Fatalf("truncated document error = %v, want ErrBadDocument", err)
	}
	if _, err := a.Parse([]byte(`{} {}`)); !errors.Is(err, impl.ErrBadDocument) {
		t.Fatalf("trailing content error = %v, want ErrBadDocument", err)
	}
}

func TestParsePatchRejectsUnknownOp(t *testing.T) {
	a := newPatchApplier()
	if _, err := a.ParsePatch([]byte(`[{"op":"merge","path":"/a","value":1}]`)); !errors.Is(err, impl.ErrBadPatch) {
		t.Fatalf("unknown op error = %v, want ErrBadPatch", err)
	}
	if _, err := a.ParseOne([]byte(`{"op":"frobnicate","path":"/a"}`)); !errors.Is(err, impl.ErrBadPatch) {
		t.Fatalf("unknown single op error = %v, want ErrBadPatch", err)
	}
}

func TestParsePatchRejectsMissingPath(t *testing.T) {
	a := newPatchApplier()
	if _, err := a.ParsePatch([]byte(`[{"op":"add","value":1}]`)); !errors.Is(err, impl.ErrBadPatch) {
		t.Fatalf("missing path error = %v, want ErrBadPatch", err)
	}
	if _, err := a.ParsePatch([]byte(`{"op":"add","path":"/a"}`)); !errors.Is(err, impl.ErrBadPatch) {
		t.Fatalf("non-array patch error = %v, want ErrBadPatch", err)
	}
}

func TestResolveWholeDocumentAndNested(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":{"b":7},"arr":[1,2,3]}`)
	root := mustResolve(t, a, doc, "")
	if root.Kind != impl.ValueObject {
		t.Fatalf("root kind = %q, want %q", root.Kind, impl.ValueObject)
	}
	nested := mustResolve(t, a, doc, "/a/b")
	if nested.Kind != impl.ValueNumber || nested.Num != 7 {
		t.Fatalf("nested value = %+v, want number 7", nested)
	}
	second := mustResolve(t, a, doc, "/arr/1")
	if second.Kind != impl.ValueNumber || second.Num != 2 {
		t.Fatalf("array value = %+v, want number 2", second)
	}
}

func TestResolveUnescapesPointerTilde(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a/b":1,"c~d":2}`)
	slash := mustResolve(t, a, doc, "/a~1b")
	if slash.Num != 1 {
		t.Fatalf("escaped slash value = %+v, want 1", slash)
	}
	tilde := mustResolve(t, a, doc, "/c~0d")
	if tilde.Num != 2 {
		t.Fatalf("escaped tilde value = %+v, want 2", tilde)
	}
}

func TestResolveRejectsNonCanonicalArrayIndex(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"arr":[10,20]}`)
	if _, err := a.Resolve(doc, "/arr/01"); !errors.Is(err, impl.ErrBadPointer) {
		t.Fatalf("leading zero index = %v, want ErrBadPointer", err)
	}
	if _, err := a.Resolve(doc, "/arr/-"); !errors.Is(err, impl.ErrBadPointer) {
		t.Fatalf("dash index outside add = %v, want ErrBadPointer", err)
	}
	value := mustResolve(t, a, doc, "/arr/1")
	if value.Num != 20 {
		t.Fatalf("canonical index value = %+v, want 20", value)
	}
}

func TestResolveMissingPathReturnsNotFound(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"arr":[10,20],"obj":{"k":1}}`)
	if _, err := a.Resolve(doc, "/nope"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing member = %v, want ErrPathNotFound", err)
	}
	if _, err := a.Resolve(doc, "/arr/9"); !errors.Is(err, impl.ErrIndexOutOfRange) {
		t.Fatalf("index past the end = %v, want ErrIndexOutOfRange", err)
	}
}

func TestApplyAddsNewMember(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":1}`)
	updated, err := a.ApplyOne(doc, impl.Op{Op: impl.OpAdd, Path: "/b", Value: 2})
	if err != nil {
		t.Fatalf("ApplyOne add: %v", err)
	}
	added := mustResolve(t, a, updated, "/b")
	if added.Num != 2 {
		t.Fatalf("added member = %+v, want 2", added)
	}
	if _, err := a.Resolve(doc, "/b"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("apply mutated the input document: %v", err)
	}
}

func TestApplyRemoveMissingMemberReturnsNotFound(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":1}`)
	if _, err := a.ApplyOne(doc, impl.Op{Op: impl.OpRemove, Path: "/zzz"}); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("remove missing member = %v, want ErrPathNotFound", err)
	}
}

func TestApplyTestFailureLeavesDocumentUnchanged(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":1,"b":2}`)
	ops := []impl.Op{
		{Op: impl.OpReplace, Path: "/a", Value: 9},
		{Op: impl.OpTest, Path: "/b", Value: 3},
	}
	if _, err := a.Apply(doc, ops); !errors.Is(err, impl.ErrTestFailed) {
		t.Fatalf("failed test operation = %v, want ErrTestFailed", err)
	}
	kept := mustResolve(t, a, doc, "/a")
	if kept.Num != 1 {
		t.Fatalf("document changed after failed patch: /a = %+v, want 1", kept)
	}
}

func TestApplyMoveRejectsDescendantTarget(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":{"b":1}}`)
	_, err := a.ApplyOne(doc, impl.Op{Op: impl.OpMove, From: "/a", Path: "/a/b"})
	if !errors.Is(err, impl.ErrBadMove) {
		t.Fatalf("move into own subtree = %v, want ErrBadMove", err)
	}
}

func TestApplyCopyIsolatesSubtree(t *testing.T) {
	a := newPatchApplier()
	doc := mustParseDoc(t, a, `{"a":{"b":1}}`)
	copied, err := a.ApplyOne(doc, impl.Op{Op: impl.OpCopy, From: "/a", Path: "/c"})
	if err != nil {
		t.Fatalf("ApplyOne copy: %v", err)
	}
	pruned, err := a.ApplyOne(copied, impl.Op{Op: impl.OpRemove, Path: "/c/b"})
	if err != nil {
		t.Fatalf("ApplyOne remove under copy: %v", err)
	}
	if _, err := a.Resolve(pruned, "/c/b"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("removed copy member still resolves: %v", err)
	}
	source := mustResolve(t, a, pruned, "/a/b")
	if source.Num != 1 {
		t.Fatalf("editing the copy changed the source: /a/b = %+v, want 1", source)
	}
}

func TestValidateRejectsIncompleteOp(t *testing.T) {
	a := newPatchApplier()
	if err := a.Validate([]impl.Op{{Op: impl.OpMove, Path: "/x"}}); !errors.Is(err, impl.ErrInvalidOp) {
		t.Fatalf("move without from = %v, want ErrInvalidOp", err)
	}
	if err := a.Validate([]impl.Op{{Op: "frobnicate", Path: "/x"}}); !errors.Is(err, impl.ErrInvalidOp) {
		t.Fatalf("unknown op in validate = %v, want ErrInvalidOp", err)
	}
	valid := []impl.Op{
		{Op: impl.OpAdd, Path: "/x", Value: 1},
		{Op: impl.OpTest, Path: "/x", Value: 1},
	}
	if err := a.Validate(valid); err != nil {
		t.Fatalf("Validate on well formed ops: %v", err)
	}
}

func TestLimitsRejectOversizedPatch(t *testing.T) {
	a := impl.NewJsonPatchApplier(impl.Limits{MaxOps: 2, MaxDepth: 8, MaxNodes: 32})
	doc := mustParseDoc(t, a, `{"a":1}`)
	tooMany := []impl.Op{
		{Op: impl.OpAdd, Path: "/b", Value: 2},
		{Op: impl.OpAdd, Path: "/c", Value: 3},
		{Op: impl.OpAdd, Path: "/d", Value: 4},
	}
	if _, err := a.Apply(doc, tooMany); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("three operations under a two operation cap = %v, want ErrLimitExceeded", err)
	}
	out, err := a.Apply(doc, tooMany[:2])
	if err != nil {
		t.Fatalf("two operations at the cap: %v", err)
	}
	if mustResolve(t, a, out, "/c").Num != 3 {
		t.Fatal("patch within the cap was not applied")
	}
}

func TestDiffRoundTripAppliesCleanly(t *testing.T) {
	a := newPatchApplier()
	before := mustParseDoc(t, a, `{"a":1,"b":2}`)
	after := mustParseDoc(t, a, `{"a":1,"b":3,"c":4}`)
	ops, err := a.Diff(before, after)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if len(ops) == 0 {
		t.Fatal("Diff returned no operations for a changed document")
	}
	out, err := a.Apply(before, ops)
	if err != nil {
		t.Fatalf("Apply(diff): %v", err)
	}
	if got := mustResolve(t, a, out, "/b"); got.Num != 3 {
		t.Fatalf("diff result /b = %+v, want 3", got)
	}
	if got := mustResolve(t, a, out, "/c"); got.Num != 4 {
		t.Fatalf("diff result /c = %+v, want 4", got)
	}
	if got := mustResolve(t, a, out, "/a"); got.Num != 1 {
		t.Fatalf("diff result /a = %+v, want 1", got)
	}
}
