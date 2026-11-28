package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-render2-03"
)

func vert(x, y, z float64) impl.Vertex {
	return impl.Vertex{
		Position: impl.Vec3{X: x, Y: y, Z: z},
		Normal:   impl.Vec3{Y: 1},
		UV:       impl.Vec2{U: x, V: z},
		Color:    impl.RGBA{R: 200, G: 100, B: 50, A: 255},
	}
}

func quadSpec() impl.MeshSpec {
	verts := []impl.Vertex{
		vert(0, 0, 0),
		vert(1, 0, 0),
		vert(0, 0, 1),
		vert(1, 0, 1),
	}
	faces := []impl.Face{
		{A: 0, B: 1, C: 2, Material: 0},
		{A: 1, B: 3, C: 2, Material: 0},
	}
	return impl.MeshSpec{Vertices: verts, Faces: faces}
}

func newWelder(t *testing.T, maxVertices int) *impl.MeshVertexWelder {
	t.Helper()
	w, err := impl.NewMeshVertexWelder(impl.WelderConfig{
		PositionEpsilon: 0.001,
		NormalEpsilon:   0.01,
		UVEpsilon:       0.01,
		ColorEpsilon:    1,
		MaxVertices:     maxVertices,
		MaxBuckets:      4096,
	})
	if err != nil {
		t.Fatalf("NewMeshVertexWelder: %v", err)
	}
	return w
}

func mustLoad(t *testing.T, w *impl.MeshVertexWelder, spec impl.MeshSpec) {
	t.Helper()
	if err := w.Load(spec); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoadRejectsVertexLimit(t *testing.T) {
	w := newWelder(t, 4)
	mustLoad(t, w, quadSpec())

	big := quadSpec()
	big.Vertices = append(big.Vertices, vert(2, 0, 2))
	if err := w.Load(big); !errors.Is(err, impl.ErrVertexLimit) {
		t.Fatalf("over limit Load = %v, want ErrVertexLimit", err)
	}
	verts, err := w.Vertices()
	if err != nil {
		t.Fatalf("Vertices: %v", err)
	}
	if len(verts) != 4 {
		t.Fatalf("vertices after rejected Load = %d, want the previous 4", len(verts))
	}
}

func TestLoadRejectsFaceIndexOutOfRange(t *testing.T) {
	w := newWelder(t, 64)
	bad := quadSpec()
	bad.Faces[0].C = 9
	if err := w.Load(bad); !errors.Is(err, impl.ErrFaceIndex) {
		t.Fatalf("bad face index Load = %v, want ErrFaceIndex", err)
	}
}

func TestSetEpsilonRejectsNegative(t *testing.T) {
	w := newWelder(t, 64)
	if err := w.SetEpsilon(-0.1, 0.01, 0.01); !errors.Is(err, impl.ErrInvalidEpsilon) {
		t.Fatalf("negative position epsilon = %v, want ErrInvalidEpsilon", err)
	}
	if err := w.SetEpsilon(0.01, 0.01, 0.01); err != nil {
		t.Fatalf("SetEpsilon valid = %v, want nil", err)
	}
}

func TestWeldMergesIdenticalVertices(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(0, 0, 0), vert(1, 0, 0)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	stats, err := w.Weld()
	if err != nil {
		t.Fatalf("Weld: %v", err)
	}
	if stats.OutputVertices != 2 || stats.Merged != 1 {
		t.Fatalf("weld stats = %+v, want output=2 merged=1", stats)
	}
	verts, err := w.Vertices()
	if err != nil {
		t.Fatalf("Vertices: %v", err)
	}
	if len(verts) != 2 {
		t.Fatalf("welded vertices = %d, want 2", len(verts))
	}
}

func TestWeldKeepsNormalMismatchSeparate(t *testing.T) {
	w := newWelder(t, 64)
	up := vert(0, 0, 0)
	down := vert(0, 0, 0)
	down.Normal = impl.Vec3{Y: -1}
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{up, down, vert(1, 0, 0)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	stats, err := w.Weld()
	if err != nil {
		t.Fatalf("Weld: %v", err)
	}
	if stats.OutputVertices != 3 || stats.Merged != 0 {
		t.Fatalf("weld stats = %+v, want output=3 merged=0", stats)
	}
}

func TestWeldIsIdempotent(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(0, 0, 0), vert(1, 0, 0)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	first, err := w.Weld()
	if err != nil {
		t.Fatalf("first Weld: %v", err)
	}
	second, err := w.Weld()
	if err != nil {
		t.Fatalf("second Weld: %v", err)
	}
	if second.OutputVertices != first.OutputVertices || second.Merged != 0 {
		t.Fatalf("second weld stats = %+v, want output=%d merged=0", second, first.OutputVertices)
	}
}

func TestRemapRejectsOutOfRange(t *testing.T) {
	w := newWelder(t, 64)
	mustLoad(t, w, quadSpec())
	if _, err := w.Remap(99); !errors.Is(err, impl.ErrIndexOutOfRange) {
		t.Fatalf("Remap(99) = %v, want ErrIndexOutOfRange", err)
	}
}

func TestRemapMapsDuplicateToCanonical(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(0, 0, 0), vert(1, 0, 0)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	if _, err := w.Weld(); err != nil {
		t.Fatalf("Weld: %v", err)
	}
	first, err := w.Remap(0)
	if err != nil {
		t.Fatalf("Remap(0): %v", err)
	}
	second, err := w.Remap(1)
	if err != nil {
		t.Fatalf("Remap(1): %v", err)
	}
	if first != 0 || second != 0 {
		t.Fatalf("Remap = (%d, %d), want (0, 0)", first, second)
	}
}

func TestCompactRenumbersDensely(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(1, 0, 0), vert(0, 0, 1), vert(2, 0, 2)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	if _, err := w.Weld(); err != nil {
		t.Fatalf("Weld: %v", err)
	}
	count, err := w.Compact()
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if count != 3 {
		t.Fatalf("Compact retained %d vertices, want 3", count)
	}
	verts, err := w.Vertices()
	if err != nil {
		t.Fatalf("Vertices: %v", err)
	}
	if len(verts) != count {
		t.Fatalf("vertex list = %d, want %d", len(verts), count)
	}
	faces, err := w.Faces()
	if err != nil {
		t.Fatalf("Faces: %v", err)
	}
	for _, f := range faces {
		if f.A >= count || f.B >= count || f.C >= count {
			t.Fatalf("face %+v still references an index above %d", f, count)
		}
	}
}

func TestDropDegenerateRemovesCollapsedFaces(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(0, 0, 0), vert(1, 0, 0), vert(0, 0, 1)},
		Faces: []impl.Face{
			{A: 0, B: 1, C: 2, Material: 0},
			{A: 1, B: 2, C: 3, Material: 0},
		},
	}
	mustLoad(t, w, spec)
	if _, err := w.Weld(); err != nil {
		t.Fatalf("Weld: %v", err)
	}
	dropped, err := w.DropDegenerate()
	if err != nil {
		t.Fatalf("DropDegenerate: %v", err)
	}
	if dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}
	faces, err := w.Faces()
	if err != nil {
		t.Fatalf("Faces: %v", err)
	}
	if len(faces) != 1 {
		t.Fatalf("faces after drop = %d, want 1", len(faces))
	}
}

func TestWeldRejectsBucketLimit(t *testing.T) {
	w, err := impl.NewMeshVertexWelder(impl.WelderConfig{
		PositionEpsilon: 0.001,
		NormalEpsilon:   0.01,
		UVEpsilon:       0.01,
		ColorEpsilon:    1,
		MaxVertices:     64,
		MaxBuckets:      1,
	})
	if err != nil {
		t.Fatalf("NewMeshVertexWelder: %v", err)
	}
	mustLoad(t, w, quadSpec())
	if _, err := w.Weld(); !errors.Is(err, impl.ErrBucketLimit) {
		t.Fatalf("Weld over bucket limit = %v, want ErrBucketLimit", err)
	}
	verts, err := w.Vertices()
	if err != nil {
		t.Fatalf("Vertices: %v", err)
	}
	if len(verts) != 4 {
		t.Fatalf("vertices after rejected Weld = %d, want 4", len(verts))
	}
}

func TestMaterialGroupsSplitByMaterial(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(1, 0, 0), vert(0, 0, 1), vert(1, 0, 1)},
		Faces: []impl.Face{
			{A: 0, B: 1, C: 2, Material: 0},
			{A: 1, B: 3, C: 2, Material: 1},
			{A: 0, B: 2, C: 3, Material: 0},
		},
	}
	mustLoad(t, w, spec)
	groups, err := w.MaterialGroups()
	if err != nil {
		t.Fatalf("MaterialGroups: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	byMaterial := map[int]int{}
	for _, g := range groups {
		byMaterial[g.Material] = len(g.Faces)
	}
	if byMaterial[0] != 2 || byMaterial[1] != 1 {
		t.Fatalf("group sizes = %v, want material 0 with 2 and material 1 with 1", byMaterial)
	}
}

func TestStatsReportsCounts(t *testing.T) {
	w := newWelder(t, 64)
	mustLoad(t, w, quadSpec())
	if _, err := w.Weld(); err != nil {
		t.Fatalf("Weld: %v", err)
	}
	stats, err := w.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.InputVertices != 4 || stats.OutputVertices != 4 || stats.Faces != 2 {
		t.Fatalf("stats = %+v, want input=4 output=4 faces=2", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	w := newWelder(t, 64)
	spec := impl.MeshSpec{
		Vertices: []impl.Vertex{vert(0, 0, 0), vert(0, 0, 0), vert(1, 0, 0)},
		Faces:    []impl.Face{{A: 0, B: 1, C: 2, Material: 0}},
	}
	mustLoad(t, w, spec)
	if _, err := w.Weld(); err != nil {
		t.Fatalf("Weld: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newWelder(t, 64)
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	verts, err := other.Vertices()
	if err != nil {
		t.Fatalf("Vertices after Restore: %v", err)
	}
	faces, err := other.Faces()
	if err != nil {
		t.Fatalf("Faces after Restore: %v", err)
	}
	if len(verts) != 2 || len(faces) != 1 {
		t.Fatalf("restored mesh = %d vertices %d faces, want 2 and 1", len(verts), len(faces))
	}
	mapped, err := other.Remap(1)
	if err != nil {
		t.Fatalf("Remap after Restore: %v", err)
	}
	if mapped != 0 {
		t.Fatalf("restored Remap(1) = %d, want 0", mapped)
	}
}

func TestRestoreRejectsBadPayload(t *testing.T) {
	w := newWelder(t, 64)
	if err := w.Restore([]byte("##bogus")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(bad payload) = %v, want ErrBadSnapshot", err)
	}
}
