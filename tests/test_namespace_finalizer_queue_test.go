package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-cloud2-04"
)

func newQueue() *impl.NamespaceFinalizerQueue {
	return impl.NewNamespaceFinalizerQueue(impl.QueueLimits{MaxNamespaces: 16, MaxFinalizers: 8, MaxChildren: 8})
}

func TestRegisterRejectsDuplicateName(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.Register("team-a"); !errors.Is(err, impl.ErrDuplicateName) {
		t.Fatalf("want ErrDuplicateName, got %v", err)
	}
	if err := q.Register("  "); !errors.Is(err, impl.ErrBlankName) {
		t.Fatalf("want ErrBlankName, got %v", err)
	}
}

func TestNamespaceLimitEnforced(t *testing.T) {
	q := impl.NewNamespaceFinalizerQueue(impl.QueueLimits{MaxNamespaces: 1, MaxFinalizers: 4, MaxChildren: 4})
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register team-a: %v", err)
	}
	if err := q.Register("team-b"); !errors.Is(err, impl.ErrNamespaceLimit) {
		t.Fatalf("want ErrNamespaceLimit, got %v", err)
	}
	if _, err := q.Status("team-b"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("rejected namespace must not be registered, got %v", err)
	}
}

func TestMarkDeletedIsIdempotent(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	first, err := q.MarkDeleted("team-a")
	if err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	if !first {
		t.Fatalf("first mark must report a state change")
	}
	second, err := q.MarkDeleted("team-a")
	if err != nil {
		t.Fatalf("second mark: %v", err)
	}
	if second {
		t.Fatalf("repeated mark must not report a state change")
	}
	pending := q.Pending()
	if len(pending) != 1 || pending[0] != "team-a" {
		t.Fatalf("want [team-a] pending, got %v", pending)
	}
}

func TestMarkDeletedUnknownNamespace(t *testing.T) {
	q := newQueue()
	if _, err := q.MarkDeleted("ghost"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("want ErrNamespaceNotFound, got %v", err)
	}
}

func TestAddFinalizerRequiresExistingNamespace(t *testing.T) {
	q := newQueue()
	if err := q.AddFinalizer("ghost", "hold-ns"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("want ErrNamespaceNotFound, got %v", err)
	}
}

func TestDuplicateFinalizerRejected(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); !errors.Is(err, impl.ErrDuplicateName) {
		t.Fatalf("want ErrDuplicateName, got %v", err)
	}
	state, err := q.Status("team-a")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(state.Finalizers) != 1 {
		t.Fatalf("duplicate must not be stored, got %v", state.Finalizers)
	}
}

func TestFinalizerLimitEnforced(t *testing.T) {
	q := impl.NewNamespaceFinalizerQueue(impl.QueueLimits{MaxNamespaces: 4, MaxFinalizers: 2, MaxChildren: 4})
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-1"); err != nil {
		t.Fatalf("add hold-1: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-2"); err != nil {
		t.Fatalf("add hold-2: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-3"); !errors.Is(err, impl.ErrFinalizerLimit) {
		t.Fatalf("want ErrFinalizerLimit, got %v", err)
	}
	state, err := q.Status("team-a")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(state.Finalizers) != 2 {
		t.Fatalf("want 2 finalizers, got %v", state.Finalizers)
	}
}

func TestFinalizerBeforeDeleteShowsInPending(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if len(q.Pending()) != 0 {
		t.Fatalf("namespace without delete mark must not be pending, got %v", q.Pending())
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	pending := q.Pending()
	if len(pending) != 1 || pending[0] != "team-a" {
		t.Fatalf("want [team-a] pending, got %v", pending)
	}
}

func TestRemoveFinalizerClearsPending(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	if err := q.RemoveFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("remove finalizer: %v", err)
	}
	if len(q.Pending()) != 0 {
		t.Fatalf("want empty pending, got %v", q.Pending())
	}
	state, err := q.Status("team-a")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Phase != impl.PhaseGone {
		t.Fatalf("want phase Gone, got %s", state.Phase)
	}
	if err := q.RemoveFinalizer("team-a", "hold-ns"); !errors.Is(err, impl.ErrUnknownFinalizer) {
		t.Fatalf("want ErrUnknownFinalizer, got %v", err)
	}
}

func TestChildrenReturnsAttached(t *testing.T) {
	q := newQueue()
	for _, name := range []string{"team-a", "team-b", "team-c"} {
		if err := q.Register(name); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	if err := q.AttachChild("team-a", "team-c"); err != nil {
		t.Fatalf("attach team-c: %v", err)
	}
	if err := q.AttachChild("team-a", "team-b"); err != nil {
		t.Fatalf("attach team-b: %v", err)
	}
	children, err := q.Children("team-a")
	if err != nil {
		t.Fatalf("children: %v", err)
	}
	if len(children) != 2 || children[0] != "team-b" || children[1] != "team-c" {
		t.Fatalf("want [team-b team-c], got %v", children)
	}
}

func TestBlockReasonNamesFinalizer(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	reason, err := q.BlockReason("team-a")
	if err != nil {
		t.Fatalf("block reason: %v", err)
	}
	if reason != "finalizer:hold-ns" {
		t.Fatalf("want finalizer:hold-ns, got %q", reason)
	}
}

func TestDrainRemovesAllFinalizers(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, name := range []string{"hold-1", "hold-2"} {
		if err := q.AddFinalizer("team-a", name); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	removed, err := q.Drain("team-a")
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if removed != 2 {
		t.Fatalf("want 2 removed finalizers, got %d", removed)
	}
	if len(q.Pending()) != 0 {
		t.Fatalf("drained namespace must leave pending, got %v", q.Pending())
	}
}

func TestForceDeletesLeafNamespace(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	removed, err := q.Force("team-a")
	if err != nil {
		t.Fatalf("force: %v", err)
	}
	if removed != 1 {
		t.Fatalf("want 1 removed finalizer, got %d", removed)
	}
	state, err := q.Status("team-a")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Phase != impl.PhaseGone {
		t.Fatalf("want phase Gone, got %s", state.Phase)
	}
}

func TestSnapshotRestoreKeepsPending(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.AddFinalizer("team-a", "hold-ns"); err != nil {
		t.Fatalf("add finalizer: %v", err)
	}
	if _, err := q.MarkDeleted("team-a"); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	data, err := q.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newQueue()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	state, err := restored.Status("team-a")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Phase != impl.PhaseTerminating {
		t.Fatalf("want phase Terminating, got %s", state.Phase)
	}
	if len(state.Finalizers) != 1 || state.Finalizers[0] != "hold-ns" {
		t.Fatalf("want [hold-ns], got %v", state.Finalizers)
	}
	if len(restored.Pending()) != 1 {
		t.Fatalf("want 1 pending, got %v", restored.Pending())
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	q := newQueue()
	if err := q.Register("team-a"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if _, err := q.Status("team-a"); err != nil {
		t.Fatalf("failed restore must keep state: %v", err)
	}
}
