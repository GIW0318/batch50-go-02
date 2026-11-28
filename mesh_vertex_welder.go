package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyMesh       = errors.New("mesh has no vertices")
	ErrVertexLimit     = errors.New("vertex count exceeds the limit")
	ErrBucketLimit     = errors.New("quantisation bucket limit exceeded")
	ErrFaceIndex       = errors.New("face references a missing vertex")
	ErrInvalidEpsilon  = errors.New("epsilon must not be negative")
	ErrNotWelded       = errors.New("mesh is not welded")
	ErrIndexOutOfRange = errors.New("vertex index out of range")
	ErrBadSnapshot     = errors.New("invalid snapshot payload")
)

// Vec2 is a texture coordinate.
type Vec2 struct {
	U float64 `json:"u"`
	V float64 `json:"v"`
}

// Vec3 is a three component vector.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// RGBA is a vertex colour.
type RGBA struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
	A uint8 `json:"a"`
}

// Vertex carries every attribute compared during welding.
type Vertex struct {
	Position Vec3 `json:"position"`
	Normal   Vec3 `json:"normal"`
	UV       Vec2 `json:"uv"`
	Color    RGBA `json:"color"`
}

// Face is a triangle with a material slot.
type Face struct {
	A        int `json:"a"`
	B        int `json:"b"`
	C        int `json:"c"`
	Material int `json:"material"`
}

// MeshSpec is the imported mesh handed to the welder.
type MeshSpec struct {
	Vertices []Vertex `json:"vertices"`
	Faces    []Face   `json:"faces"`
}

// WelderConfig carries the attribute tolerances and the hard limits.
type WelderConfig struct {
	PositionEpsilon float64
	NormalEpsilon   float64
	UVEpsilon       float64
	ColorEpsilon    int
	MaxVertices     int
	MaxBuckets      int
}

// WeldStats reports the effect of one weld pass.
type WeldStats struct {
	InputVertices  int `json:"input_vertices"`
	OutputVertices int `json:"output_vertices"`
	Merged         int `json:"merged"`
	Faces          int `json:"faces"`
	Dropped        int `json:"dropped"`
	Groups         int `json:"groups"`
}

// MaterialGroup lists the surviving faces of one material slot.
type MaterialGroup struct {
	Material int   `json:"material"`
	Faces    []int `json:"faces"`
}

// MeshVertexWelder merges equivalent vertices of an imported mesh.
type MeshVertexWelder struct {
	cfg WelderConfig
}

// NewMeshVertexWelder validates the configuration and builds a welder.
func NewMeshVertexWelder(cfg WelderConfig) (*MeshVertexWelder, error) {
	return &MeshVertexWelder{cfg: cfg}, nil
}

// Load replaces the working mesh.
func (w *MeshVertexWelder) Load(spec MeshSpec) error {
	return errNotImplemented
}

// SetEpsilon replaces the position, normal and UV tolerances.
func (w *MeshVertexWelder) SetEpsilon(position, normal, uv float64) error {
	return errNotImplemented
}

// Weld merges vertices whose position and attributes are equivalent.
func (w *MeshVertexWelder) Weld() (WeldStats, error) {
	return WeldStats{}, errNotImplemented
}

// Remap reports the surviving index of an input vertex.
func (w *MeshVertexWelder) Remap(index int) (int, error) {
	return 0, errNotImplemented
}

// Compact drops unreferenced vertices and renumbers the survivors.
func (w *MeshVertexWelder) Compact() (int, error) {
	return 0, errNotImplemented
}

// DropDegenerate removes zero area faces in original face order.
func (w *MeshVertexWelder) DropDegenerate() (int, error) {
	return 0, errNotImplemented
}

// MaterialGroups groups surviving faces by material slot.
func (w *MeshVertexWelder) MaterialGroups() ([]MaterialGroup, error) {
	return nil, errNotImplemented
}

// Stats returns the statistics of the last weld pass.
func (w *MeshVertexWelder) Stats() (WeldStats, error) {
	return WeldStats{}, errNotImplemented
}

// Vertices returns the current vertex list.
func (w *MeshVertexWelder) Vertices() ([]Vertex, error) {
	return nil, errNotImplemented
}

// Faces returns the current face list.
func (w *MeshVertexWelder) Faces() ([]Face, error) {
	return nil, errNotImplemented
}

// Snapshot serialises the current welder state.
func (w *MeshVertexWelder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the current state with a serialised one.
func (w *MeshVertexWelder) Restore(data []byte) error {
	return errNotImplemented
}
