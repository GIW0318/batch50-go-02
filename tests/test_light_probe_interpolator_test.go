package task

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-render-04"
)

func tetPositions() []impl.Vec3 {
	return []impl.Vec3{
		{X: 0, Y: 0, Z: 0},
		{X: 1, Y: 0, Z: 0},
		{X: 0, Y: 1, Z: 0},
		{X: 0, Y: 0, Z: 1},
	}
}

func tetSH(index int) []float64 {
	return []float64{float64(index + 1), 0, 0, 0}
}

func tetFixture(t *testing.T) *impl.LightProbeInterpolator {
	t.Helper()
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	for i, pos := range tetPositions() {
		if err := l.AddProbe(fmt.Sprintf("p%d", i), pos, tetSH(i)); err != nil {
			t.Fatalf("AddProbe(p%d) failed: %v", i, err)
		}
	}
	if err := l.SetCell("cell-1", [4]string{"p0", "p1", "p2", "p3"}); err != nil {
		t.Fatalf("SetCell failed: %v", err)
	}
	return l
}

func centroid() impl.Vec3 {
	return impl.Vec3{X: 0.25, Y: 0.25, Z: 0.25}
}

func TestAddProbeRejectsBlankAndDuplicate(t *testing.T) {
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	pos := impl.Vec3{X: 0, Y: 0, Z: 0}
	if err := l.AddProbe("  ", pos, tetSH(0)); !errors.Is(err, impl.ErrBlankProbeID) {
		t.Fatalf("blank id error = %v, want ErrBlankProbeID", err)
	}
	if err := l.AddProbe("p0", pos, tetSH(0)); err != nil {
		t.Fatalf("AddProbe(p0) failed: %v", err)
	}
	if err := l.AddProbe("p0", pos, tetSH(1)); !errors.Is(err, impl.ErrDuplicateProbe) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateProbe", err)
	}
	if got := l.ProbeCount(); got != 1 {
		t.Fatalf("probe count = %d, want 1", got)
	}
}

func TestAddProbeRejectsInvalidSHLength(t *testing.T) {
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	pos := impl.Vec3{X: 0, Y: 0, Z: 0}
	if err := l.AddProbe("p0", pos, nil); !errors.Is(err, impl.ErrInvalidSH) {
		t.Fatalf("nil sh error = %v, want ErrInvalidSH", err)
	}
	if err := l.AddProbe("p0", pos, []float64{1, 0, 0}); !errors.Is(err, impl.ErrInvalidSH) {
		t.Fatalf("short sh error = %v, want ErrInvalidSH", err)
	}
	if err := l.AddProbe("p0", pos, tetSH(0)); err != nil {
		t.Fatalf("valid AddProbe failed: %v", err)
	}
}

func TestAddProbeRejectsNonFinitePosition(t *testing.T) {
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	nan := impl.Vec3{X: math.NaN(), Y: 0, Z: 0}
	if err := l.AddProbe("p0", nan, tetSH(0)); !errors.Is(err, impl.ErrInvalidPosition) {
		t.Fatalf("nan position error = %v, want ErrInvalidPosition", err)
	}
	inf := impl.Vec3{X: 0, Y: math.Inf(1), Z: 0}
	if err := l.AddProbe("p0", inf, tetSH(0)); !errors.Is(err, impl.ErrInvalidPosition) {
		t.Fatalf("inf position error = %v, want ErrInvalidPosition", err)
	}
	if got := l.ProbeCount(); got != 0 {
		t.Fatalf("probe count after rejected positions = %d, want 0", got)
	}
}

func TestAddProbeLimit(t *testing.T) {
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 2, MaxCells: 4})
	if err := l.AddProbe("p0", impl.Vec3{X: 0, Y: 0, Z: 0}, tetSH(0)); err != nil {
		t.Fatalf("AddProbe(p0) failed: %v", err)
	}
	if err := l.AddProbe("p1", impl.Vec3{X: 1, Y: 0, Z: 0}, tetSH(1)); err != nil {
		t.Fatalf("AddProbe(p1) failed: %v", err)
	}
	if err := l.AddProbe("p2", impl.Vec3{X: 0, Y: 1, Z: 0}, tetSH(2)); !errors.Is(err, impl.ErrProbeLimit) {
		t.Fatalf("over limit error = %v, want ErrProbeLimit", err)
	}
	if got := l.ProbeCount(); got != 2 {
		t.Fatalf("probe count = %d, want 2", got)
	}
}

func TestSetCellRejectsBadMembers(t *testing.T) {
	l := tetFixture(t)
	if err := l.SetCell("", [4]string{"p0", "p1", "p2", "p3"}); !errors.Is(err, impl.ErrBlankCellID) {
		t.Fatalf("blank cell id error = %v, want ErrBlankCellID", err)
	}
	if err := l.SetCell("cell-2", [4]string{"p0", "p0", "p1", "p2"}); !errors.Is(err, impl.ErrDuplicateCellMember) {
		t.Fatalf("repeated member error = %v, want ErrDuplicateCellMember", err)
	}
	if err := l.SetCell("cell-2", [4]string{"p0", "p1", "p2", "p9"}); !errors.Is(err, impl.ErrUnknownProbe) {
		t.Fatalf("unknown member error = %v, want ErrUnknownProbe", err)
	}
	if got := l.CellCount(); got != 1 {
		t.Fatalf("cell count after rejected cells = %d, want 1", got)
	}
}

func TestSetCellLimit(t *testing.T) {
	l := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 1})
	for i, pos := range tetPositions() {
		if err := l.AddProbe(fmt.Sprintf("p%d", i), pos, tetSH(i)); err != nil {
			t.Fatalf("AddProbe(p%d) failed: %v", i, err)
		}
	}
	if err := l.SetCell("cell-1", [4]string{"p0", "p1", "p2", "p3"}); err != nil {
		t.Fatalf("SetCell(cell-1) failed: %v", err)
	}
	if err := l.SetCell("cell-2", [4]string{"p0", "p1", "p2", "p3"}); !errors.Is(err, impl.ErrCellLimit) {
		t.Fatalf("over cell limit error = %v, want ErrCellLimit", err)
	}
	if got := l.CellCount(); got != 1 {
		t.Fatalf("cell count = %d, want 1", got)
	}
}

func TestWeightsSumToOneForInteriorPoint(t *testing.T) {
	l := tetFixture(t)
	weights, err := l.Weights(centroid())
	if err != nil {
		t.Fatalf("Weights failed: %v", err)
	}
	sum := 0.0
	for i, w := range weights {
		if w < 0 {
			t.Fatalf("weight[%d] = %v, want non-negative", i, w)
		}
		sum += w
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("weight sum = %v, want 1", sum)
	}
	for i, w := range weights {
		if math.Abs(w-0.25) > 1e-9 {
			t.Fatalf("weight[%d] = %v, want 0.25 at the centroid", i, w)
		}
	}
}

func TestWeightsOutsideCellsReturnsError(t *testing.T) {
	l := tetFixture(t)
	if _, err := l.Weights(impl.Vec3{X: 10, Y: 10, Z: 10}); !errors.Is(err, impl.ErrOutsideCells) {
		t.Fatalf("outside weights error = %v, want ErrOutsideCells", err)
	}
	if _, err := l.CellAt(impl.Vec3{X: 10, Y: 10, Z: 10}); !errors.Is(err, impl.ErrOutsideCells) {
		t.Fatalf("outside cell error = %v, want ErrOutsideCells", err)
	}
	cell, err := l.CellAt(centroid())
	if err != nil {
		t.Fatalf("CellAt centroid failed: %v", err)
	}
	if cell != "cell-1" {
		t.Fatalf("cell at centroid = %q, want cell-1", cell)
	}
}

func TestSampleInterpolatesSHLinearly(t *testing.T) {
	l := tetFixture(t)
	sample, err := l.Sample(centroid())
	if err != nil {
		t.Fatalf("Sample failed: %v", err)
	}
	if sample.CellID != "cell-1" {
		t.Fatalf("sample cell = %q, want cell-1", sample.CellID)
	}
	if len(sample.SH) != 4 {
		t.Fatalf("sample sh length = %d, want 4", len(sample.SH))
	}
	if math.Abs(sample.SH[0]-2.5) > 1e-9 {
		t.Fatalf("sample sh[0] = %v, want 2.5", sample.SH[0])
	}
	for i, w := range sample.Weights {
		if math.Abs(w-0.25) > 1e-9 {
			t.Fatalf("sample weight[%d] = %v, want 0.25", i, w)
		}
	}
}

func TestSampleFallsBackToNearestProbe(t *testing.T) {
	l := tetFixture(t)
	sample, err := l.Sample(impl.Vec3{X: 10, Y: 0, Z: 0})
	if err != nil {
		t.Fatalf("Sample outside cells failed: %v", err)
	}
	if !sample.Fallback {
		t.Fatal("sample outside every cell must be marked as a fallback")
	}
	if len(sample.SH) != 4 || math.Abs(sample.SH[0]-2) > 1e-9 {
		t.Fatalf("fallback sh = %+v, want nearest probe p1 sh", sample.SH)
	}
}

func TestMarkInvalidIsIdempotentAndClears(t *testing.T) {
	l := tetFixture(t)
	if err := l.MarkInvalid("p0"); err != nil {
		t.Fatalf("MarkInvalid(p0) failed: %v", err)
	}
	if !l.IsInvalid("p0") {
		t.Fatal("probe p0 not marked invalid")
	}
	if err := l.MarkInvalid("p0"); err != nil {
		t.Fatalf("repeated MarkInvalid must be idempotent, got %v", err)
	}
	if err := l.ClearInvalid("p0"); err != nil {
		t.Fatalf("ClearInvalid(p0) failed: %v", err)
	}
	if l.IsInvalid("p0") {
		t.Fatal("probe p0 still invalid after ClearInvalid")
	}
	if err := l.MarkInvalid("ghost"); !errors.Is(err, impl.ErrUnknownProbe) {
		t.Fatalf("unknown MarkInvalid error = %v, want ErrUnknownProbe", err)
	}
	if err := l.ClearInvalid("ghost"); !errors.Is(err, impl.ErrUnknownProbe) {
		t.Fatalf("unknown ClearInvalid error = %v, want ErrUnknownProbe", err)
	}
}

func TestSampleSurvivesInvalidProbe(t *testing.T) {
	l := tetFixture(t)
	if err := l.MarkInvalid("p2"); err != nil {
		t.Fatalf("MarkInvalid(p2) failed: %v", err)
	}
	sample, err := l.Sample(centroid())
	if err != nil {
		t.Fatalf("Sample with invalid probe failed: %v", err)
	}
	if len(sample.SH) != 4 {
		t.Fatalf("sample sh length = %d, want 4", len(sample.SH))
	}
	for i, value := range sample.SH {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("sample sh[%d] is not finite: %v", i, value)
		}
	}
	if sample.SH[0] <= 0 {
		t.Fatalf("sample sh[0] = %v, want positive result from remaining probes", sample.SH[0])
	}
}

func TestRebuildRequiresCells(t *testing.T) {
	empty := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	if err := empty.Rebuild(); !errors.Is(err, impl.ErrNoCells) {
		t.Fatalf("empty Rebuild error = %v, want ErrNoCells", err)
	}
	l := tetFixture(t)
	if err := l.Rebuild(); err != nil {
		t.Fatalf("Rebuild with cell failed: %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := tetFixture(t)
	if err := l.MarkInvalid("p2"); err != nil {
		t.Fatalf("MarkInvalid failed: %v", err)
	}
	before, err := l.Sample(centroid())
	if err != nil {
		t.Fatalf("Sample failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewLightProbeInterpolator(impl.ProbeConfig{SHSize: 4, MaxProbes: 8, MaxCells: 4})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.ProbeCount(); got != 4 {
		t.Fatalf("restored probe count = %d, want 4", got)
	}
	if got := restored.CellCount(); got != 1 {
		t.Fatalf("restored cell count = %d, want 1", got)
	}
	if !restored.IsInvalid("p2") {
		t.Fatal("invalid flag lost after restore")
	}
	after, err := restored.Sample(centroid())
	if err != nil {
		t.Fatalf("restored Sample failed: %v", err)
	}
	if math.Abs(after.SH[0]-before.SH[0]) > 1e-9 {
		t.Fatalf("restored sh[0] = %v, want %v", after.SH[0], before.SH[0])
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.ProbeCount(); got != 4 {
		t.Fatalf("probe count after corrupt Restore = %d, want 4", got)
	}
}

func TestConcurrentSampleStable(t *testing.T) {
	l := tetFixture(t)
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	bad := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 100; n++ {
				sample, err := l.Sample(centroid())
				weights, weightErr := l.Weights(centroid())
				mu.Lock()
				if err != nil || weightErr != nil {
					bad++
				} else if math.Abs(sample.SH[0]-2.5) > 1e-9 || math.Abs(weights[0]-0.25) > 1e-9 {
					bad++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if bad != 0 {
		t.Fatalf("concurrent sampling diverged %d times", bad)
	}
}
