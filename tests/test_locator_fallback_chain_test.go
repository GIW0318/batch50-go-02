package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl-05"
)

func chainBudget() impl.Budget {
	return impl.Budget{MaxNodes: 100, MaxCandidates: 10, MaxDepth: 5, MaxStrategies: 8}
}

func pageTree() impl.Node {
	return impl.Node{
		ID:  "root",
		Tag: "html",
		Children: []impl.Node{
			{
				ID:  "form-login",
				Tag: "form",
				Attrs: map[string]string{
					"id": "login",
				},
				Children: []impl.Node{
					{ID: "input-user", Tag: "input", Attrs: map[string]string{"name": "user"}},
					{ID: "input-pass", Tag: "input", Attrs: map[string]string{"name": "pass"}},
				},
			},
			{ID: "btn-submit", Tag: "button", Text: "提交", Attrs: map[string]string{"id": "submit"}},
			{ID: "row-1", Tag: "tr", Attrs: map[string]string{"class": "row"}},
			{ID: "row-2", Tag: "tr", Attrs: map[string]string{"class": "row"}},
		},
	}
}

func loadedChain(t *testing.T) *impl.LocatorFallbackChain {
	t.Helper()
	c := impl.NewLocatorFallbackChain(chainBudget())
	if err := c.LoadTree(pageTree()); err != nil {
		t.Fatalf("LoadTree failed: %v", err)
	}
	return c
}

func addStrategy(t *testing.T, c *impl.LocatorFallbackChain, name, kind, value string, priority int) {
	t.Helper()
	if err := c.AddStrategy(name, impl.Selector{Kind: kind, Value: value}, priority); err != nil {
		t.Fatalf("AddStrategy(%q) failed: %v", name, err)
	}
}

func TestLoadTreeRejectsEmptyTree(t *testing.T) {
	c := impl.NewLocatorFallbackChain(chainBudget())
	if err := c.LoadTree(impl.Node{}); !errors.Is(err, impl.ErrEmptyTree) {
		t.Fatalf("empty tree error = %v, want ErrEmptyTree", err)
	}
}

func TestLoadTreeRejectsDuplicateNodeID(t *testing.T) {
	c := impl.NewLocatorFallbackChain(chainBudget())
	tree := impl.Node{ID: "root", Tag: "html", Children: []impl.Node{
		{ID: "dup", Tag: "div"},
		{ID: "dup", Tag: "span"},
	}}
	if err := c.LoadTree(tree); !errors.Is(err, impl.ErrDuplicateNode) {
		t.Fatalf("duplicate node error = %v, want ErrDuplicateNode", err)
	}
}

func TestLoadTreeEnforcesDepthLimit(t *testing.T) {
	c := impl.NewLocatorFallbackChain(impl.Budget{MaxNodes: 100, MaxCandidates: 10, MaxDepth: 2, MaxStrategies: 8})
	tree := impl.Node{ID: "root", Tag: "html", Children: []impl.Node{
		{ID: "level1", Tag: "body", Children: []impl.Node{
			{ID: "level2", Tag: "div", Children: []impl.Node{
				{ID: "level3", Tag: "span"},
			}},
		}},
	}}
	if err := c.LoadTree(tree); !errors.Is(err, impl.ErrTreeTooDeep) {
		t.Fatalf("deep tree error = %v, want ErrTreeTooDeep", err)
	}
}

func TestAddStrategyRejectsInvalidName(t *testing.T) {
	c := loadedChain(t)
	if err := c.AddStrategy("  ", impl.Selector{Kind: "id", Value: "submit"}, 1); !errors.Is(err, impl.ErrBlankStrategy) {
		t.Fatalf("blank strategy error = %v, want ErrBlankStrategy", err)
	}
	addStrategy(t, c, "submit", "id", "submit", 1)
	if err := c.AddStrategy("submit", impl.Selector{Kind: "id", Value: "login"}, 2); !errors.Is(err, impl.ErrStrategyExists) {
		t.Fatalf("duplicate strategy error = %v, want ErrStrategyExists", err)
	}
}

func TestAddStrategyRejectsUnsupportedSelector(t *testing.T) {
	c := loadedChain(t)
	err := c.AddStrategy("xpath", impl.Selector{Kind: "xpath", Value: "//button"}, 1)
	if !errors.Is(err, impl.ErrUnsupportedSelector) {
		t.Fatalf("unknown selector error = %v, want ErrUnsupportedSelector", err)
	}
}

func TestAddStrategyEnforcesLimit(t *testing.T) {
	c := impl.NewLocatorFallbackChain(impl.Budget{MaxNodes: 100, MaxCandidates: 10, MaxDepth: 5, MaxStrategies: 2})
	if err := c.LoadTree(pageTree()); err != nil {
		t.Fatalf("LoadTree failed: %v", err)
	}
	addStrategy(t, c, "first", "id", "login", 1)
	addStrategy(t, c, "second", "id", "submit", 2)
	if err := c.AddStrategy("third", impl.Selector{Kind: "tag", Value: "tr"}, 3); !errors.Is(err, impl.ErrStrategyLimit) {
		t.Fatalf("third strategy error = %v, want ErrStrategyLimit", err)
	}
}

func TestResolveUsesPriorityOrder(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "slow-id", "id", "login", 1)
	addStrategy(t, c, "fast-id", "id", "submit", 9)

	handle, err := c.Resolve("checkout")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if handle.Strategy != "fast-id" || handle.NodeID != "btn-submit" || handle.Scope != "checkout" {
		t.Fatalf("handle = %+v, want fast-id on btn-submit", handle)
	}
	if handle.ID == "" || handle.Generation != 1 {
		t.Fatalf("handle = %+v, want a non-empty id at generation 1", handle)
	}
	if err := c.Validate(handle); err != nil {
		t.Fatalf("Validate for a fresh handle failed: %v", err)
	}
}

func TestResolveFallsThroughToLaterStrategy(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "missing-id", "id", "does-not-exist", 9)
	addStrategy(t, c, "tag-fallback", "tag", "button", 2)

	handle, err := c.Resolve("checkout")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if handle.Strategy != "tag-fallback" || handle.NodeID != "btn-submit" {
		t.Fatalf("handle = %+v, want the tag fallback on btn-submit", handle)
	}
}

func TestResolveAllReturnsEveryCandidate(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "rows", "attr", "class=row", 1)

	handles, err := c.ResolveAll("table")
	if err != nil {
		t.Fatalf("ResolveAll failed: %v", err)
	}
	if len(handles) != 2 {
		t.Fatalf("ResolveAll returned %d handles, want 2", len(handles))
	}
	if handles[0].NodeID != "row-1" || handles[1].NodeID != "row-2" {
		t.Fatalf("ResolveAll order = %q,%q, want document order", handles[0].NodeID, handles[1].NodeID)
	}
}

func TestResolveRejectsAmbiguousUnderUnique(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "inputs", "tag", "input", 1)
	if err := c.SetUnique(true); err != nil {
		t.Fatalf("SetUnique failed: %v", err)
	}
	if _, err := c.Resolve("login-form"); !errors.Is(err, impl.ErrNotUnique) {
		t.Fatalf("ambiguous resolve error = %v, want ErrNotUnique", err)
	}
}

func TestValidateRejectsUnknownHandle(t *testing.T) {
	c := loadedChain(t)
	forged := impl.Handle{ID: "handle-forged", Scope: "checkout", Strategy: "submit", NodeID: "btn-submit", Generation: 1}
	if err := c.Validate(forged); !errors.Is(err, impl.ErrUnknownHandle) {
		t.Fatalf("forged handle error = %v, want ErrUnknownHandle", err)
	}
}

func TestRefreshBumpsGeneration(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "submit", "id", "submit", 1)
	handle, err := c.Resolve("checkout")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}

	fresh, err := c.Refresh(handle)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if fresh.Generation != handle.Generation+1 || fresh.NodeID != "btn-submit" || fresh.Strategy != "submit" {
		t.Fatalf("refreshed handle = %+v, want generation %d on btn-submit", fresh, handle.Generation+1)
	}
	if err := c.Validate(fresh); err != nil {
		t.Fatalf("refreshed handle rejected: %v", err)
	}
	if err := c.Validate(handle); !errors.Is(err, impl.ErrStaleHandle) {
		t.Fatalf("old handle after Refresh error = %v, want ErrStaleHandle", err)
	}
}

func TestExplainReportsStrategyAndCandidates(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "submit", "id", "submit", 1)
	trace, err := c.Explain("checkout")
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if trace.Strategy != "submit" || trace.NodeID != "btn-submit" || trace.Candidates != 1 {
		t.Fatalf("trace = %+v, want submit on btn-submit with one candidate", trace)
	}

	empty := loadedChain(t)
	addStrategy(t, empty, "missing", "id", "does-not-exist", 1)
	if _, err := empty.Explain("checkout"); !errors.Is(err, impl.ErrNoElement) {
		t.Fatalf("Explain without match error = %v, want ErrNoElement", err)
	}
}

func TestSetBudgetRejectsNonPositive(t *testing.T) {
	c := loadedChain(t)
	if err := c.SetBudget(impl.Budget{MaxNodes: 0, MaxCandidates: 5, MaxDepth: 5, MaxStrategies: 5}); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("zero node budget error = %v, want ErrInvalidBudget", err)
	}
	if err := c.SetBudget(impl.Budget{MaxNodes: 10, MaxCandidates: -2, MaxDepth: 5, MaxStrategies: 5}); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("negative candidate budget error = %v, want ErrInvalidBudget", err)
	}
	if err := c.SetBudget(impl.Budget{MaxNodes: 10, MaxCandidates: 5, MaxDepth: 5, MaxStrategies: 5}); err != nil {
		t.Fatalf("valid SetBudget failed: %v", err)
	}
}

func TestSnapshotRestoreRejectsCorrupt(t *testing.T) {
	c := loadedChain(t)
	addStrategy(t, c, "submit", "id", "submit", 1)
	handle, err := c.Resolve("checkout")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewLocatorFallbackChain(chainBudget())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	again, err := restored.Resolve("checkout")
	if err != nil {
		t.Fatalf("Resolve after Restore failed: %v", err)
	}
	if again.NodeID != handle.NodeID || again.Strategy != handle.Strategy {
		t.Fatalf("restored handle = %+v, want node %q via %q", again, handle.NodeID, handle.Strategy)
	}

	if err := restored.Restore([]byte("bad-locator-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, err := restored.Resolve("checkout"); err != nil {
		t.Fatalf("corrupt Restore destroyed the element tree: %v", err)
	}
}
