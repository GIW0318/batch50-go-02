package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-cloud2-02"
)

func newPlacer() *impl.TaintTolerationPlacer {
	return impl.NewTaintTolerationPlacer(impl.PlacerLimits{MaxNodes: 16, MaxWorkloads: 16})
}

func TestAddNodeRejectsDuplicate(t *testing.T) {
	p := newPlacer()
	node := impl.Node{Name: "node-a", Capacity: 10}
	if err := p.AddNode(node); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddNode(node); !errors.Is(err, impl.ErrDuplicateObject) {
		t.Fatalf("want ErrDuplicateObject, got %v", err)
	}
}

func TestAddNodeRejectsZeroCapacity(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{Name: "node-a", Capacity: 0}); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("want ErrInvalidAmount, got %v", err)
	}
	if err := p.AddNode(impl.Node{Name: "  ", Capacity: 4}); !errors.Is(err, impl.ErrBlankName) {
		t.Fatalf("want ErrBlankName, got %v", err)
	}
}

func TestAddWorkloadRejectsNonPositiveDemand(t *testing.T) {
	p := newPlacer()
	if err := p.AddWorkload(impl.Workload{ID: "w0", Demand: -1}); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("want ErrInvalidAmount, got %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "w1", Demand: 2}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "w1", Demand: 2}); !errors.Is(err, impl.ErrDuplicateObject) {
		t.Fatalf("want ErrDuplicateObject, got %v", err)
	}
}

func TestNoScheduleTaintExcludesNode(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{
		Name:     "gpu-node",
		Capacity: 8,
		Taints:   []impl.Taint{{Key: "dedicated", Value: "gpu", Effect: impl.TaintNoSchedule}},
	}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 1}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	nodes, err := p.Feasible("web")
	if err != nil {
		t.Fatalf("feasible: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("tainted node must be excluded, got %v", nodes)
	}
}

func TestToleratedTaintAllowsNode(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{
		Name:     "gpu-node",
		Capacity: 8,
		Taints:   []impl.Taint{{Key: "dedicated", Value: "gpu", Effect: impl.TaintNoSchedule}},
	}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{
		ID:        "trainer",
		Demand:    2,
		Tolerates: []impl.Toleration{{Key: "dedicated", Effect: impl.TaintNoSchedule}},
	}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	nodes, err := p.Feasible("trainer")
	if err != nil {
		t.Fatalf("feasible: %v", err)
	}
	if len(nodes) != 1 || nodes[0] != "gpu-node" {
		t.Fatalf("want [gpu-node], got %v", nodes)
	}
}

func TestNoExecuteTaintExcludesWithoutToleration(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{
		Name:     "drained",
		Capacity: 4,
		Taints:   []impl.Taint{{Key: "maintenance", Effect: impl.TaintNoExecute}},
	}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 1}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	nodes, err := p.Feasible("web")
	if err != nil {
		t.Fatalf("feasible: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("node under eviction taint must be excluded, got %v", nodes)
	}
}

func TestScorePrefersMoreFreeCapacity(t *testing.T) {
	p := newPlacer()
	for _, name := range []string{"node-a", "node-b"} {
		if err := p.AddNode(impl.Node{Name: name, Capacity: 10}); err != nil {
			t.Fatalf("add node %s: %v", name, err)
		}
	}
	if err := p.AddWorkload(impl.Workload{ID: "busy", Demand: 5}); err != nil {
		t.Fatalf("add busy: %v", err)
	}
	placedOn, err := p.Place("busy")
	if err != nil {
		t.Fatalf("place busy: %v", err)
	}
	if placedOn != "node-a" {
		t.Fatalf("equal scores must fall back to node name order, got %s", placedOn)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 1}); err != nil {
		t.Fatalf("add web: %v", err)
	}
	a, err := p.Score("web", "node-a")
	if err != nil {
		t.Fatalf("score node-a: %v", err)
	}
	b, err := p.Score("web", "node-b")
	if err != nil {
		t.Fatalf("score node-b: %v", err)
	}
	if a != 50 || b != 100 {
		t.Fatalf("want scores 50 and 100, got %d and %d", a, b)
	}
}

func TestScoreRejectsUnknownNode(t *testing.T) {
	p := newPlacer()
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 1}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if _, err := p.Score("web", "ghost"); !errors.Is(err, impl.ErrUnknownNode) {
		t.Fatalf("want ErrUnknownNode, got %v", err)
	}
}

func TestPlaceReservesCapacity(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{Name: "node-a", Capacity: 8}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 3}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	node, err := p.Place("web")
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	usage, err := p.NodeUsage(node)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Capacity != 8 || usage.Reserved != 3 || usage.Available != 5 {
		t.Fatalf("unexpected usage %+v", usage)
	}
}

func TestPlaceRejectsOverCapacity(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{Name: "small", Capacity: 4}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "huge", Demand: 5}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if _, err := p.Place("huge"); !errors.Is(err, impl.ErrNoFeasibleNode) {
		t.Fatalf("want ErrNoFeasibleNode, got %v", err)
	}
	usage, err := p.NodeUsage("small")
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Reserved != 0 {
		t.Fatalf("rejected placement must not reserve, got %d", usage.Reserved)
	}
}

func TestPlaceBatchIsAtomic(t *testing.T) {
	p := newPlacer()
	for _, name := range []string{"node-a", "node-b"} {
		if err := p.AddNode(impl.Node{Name: name, Capacity: 5}); err != nil {
			t.Fatalf("add node %s: %v", name, err)
		}
	}
	if err := p.AddWorkload(impl.Workload{ID: "small", Demand: 2}); err != nil {
		t.Fatalf("add small: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "huge", Demand: 9}); err != nil {
		t.Fatalf("add huge: %v", err)
	}
	placed, err := p.PlaceBatch([]string{"small", "huge"})
	if !errors.Is(err, impl.ErrNoFeasibleNode) {
		t.Fatalf("want ErrNoFeasibleNode, got %v placed=%v", err, placed)
	}
	if len(p.Placed()) != 0 {
		t.Fatalf("batch must roll back, got %v", p.Placed())
	}
	for _, name := range []string{"node-a", "node-b"} {
		usage, err := p.NodeUsage(name)
		if err != nil {
			t.Fatalf("usage %s: %v", name, err)
		}
		if usage.Reserved != 0 {
			t.Fatalf("node %s kept reservation %d after rollback", name, usage.Reserved)
		}
	}
}

func TestReleaseFreesCapacity(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{Name: "node-a", Capacity: 6}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 4}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if _, err := p.Place("web"); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := p.Release("web"); err != nil {
		t.Fatalf("release: %v", err)
	}
	usage, err := p.NodeUsage("node-a")
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Reserved != 0 || usage.Available != 6 {
		t.Fatalf("release must free capacity, got %+v", usage)
	}
	if len(p.Placed()) != 0 {
		t.Fatalf("released workload must leave placement table, got %v", p.Placed())
	}
}

func TestReleaseUnknownPlacement(t *testing.T) {
	p := newPlacer()
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 1}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if err := p.Release("web"); !errors.Is(err, impl.ErrUnknownWorkload) {
		t.Fatalf("want ErrUnknownWorkload, got %v", err)
	}
}

func TestPreferenceBreaksTie(t *testing.T) {
	p := newPlacer()
	if err := p.SetPreference("zone", 10); err != nil {
		t.Fatalf("set preference: %v", err)
	}
	if err := p.AddNode(impl.Node{Name: "node-a", Capacity: 5, Labels: map[string]string{"zone": "east"}}); err != nil {
		t.Fatalf("add node-a: %v", err)
	}
	if err := p.AddNode(impl.Node{Name: "node-b", Capacity: 5, Labels: map[string]string{"zone": "west"}}); err != nil {
		t.Fatalf("add node-b: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{
		ID:     "web",
		Demand: 1,
		Prefer: map[string]string{"zone": "east"},
	}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	east, err := p.Score("web", "node-a")
	if err != nil {
		t.Fatalf("score node-a: %v", err)
	}
	west, err := p.Score("web", "node-b")
	if err != nil {
		t.Fatalf("score node-b: %v", err)
	}
	if east != 110 || west != 100 {
		t.Fatalf("want 110 and 100, got %d and %d", east, west)
	}
	node, err := p.Place("web")
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if node != "node-a" {
		t.Fatalf("want node-a by preference, got %s", node)
	}
}

func TestSnapshotRestoreKeepsReservations(t *testing.T) {
	p := newPlacer()
	if err := p.AddNode(impl.Node{Name: "node-a", Capacity: 6}); err != nil {
		t.Fatalf("add node: %v", err)
	}
	if err := p.AddWorkload(impl.Workload{ID: "web", Demand: 2}); err != nil {
		t.Fatalf("add workload: %v", err)
	}
	if _, err := p.Place("web"); err != nil {
		t.Fatalf("place: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newPlacer()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	usage, err := restored.NodeUsage("node-a")
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Reserved != 2 || usage.Available != 4 {
		t.Fatalf("want reservation 2 of 6, got %+v", usage)
	}
	if got := restored.Placed()["web"]; got != "node-a" {
		t.Fatalf("want web on node-a, got %q", got)
	}
}
