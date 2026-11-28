package task

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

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
	mu sync.RWMutex

	cfg WelderConfig

	vertices []Vertex
	faces    []Face

	// remap maps every vertex in the mesh supplied to Load to its current
	// index. A negative entry means that Compact removed the vertex because no
	// face referenced it.
	remap         []int
	inputVertices int

	weldInput int
	merged    int
	dropped   int
	welded    bool
}

// NewMeshVertexWelder validates the configuration and builds a welder.
func NewMeshVertexWelder(cfg WelderConfig) (*MeshVertexWelder, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	return &MeshVertexWelder{cfg: cfg}, nil
}

// Load replaces the working mesh.
func (w *MeshVertexWelder) Load(spec MeshSpec) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(spec.Vertices) > w.cfg.MaxVertices {
		return ErrVertexLimit
	}
	if err := validateFaces(spec.Vertices, spec.Faces); err != nil {
		return err
	}
	if len(spec.Vertices) == 0 {
		return ErrEmptyMesh
	}

	vertices := append([]Vertex(nil), spec.Vertices...)
	faces := append([]Face(nil), spec.Faces...)
	remap := make([]int, len(vertices))
	for i := range remap {
		remap[i] = i
	}

	w.vertices = vertices
	w.faces = faces
	w.remap = remap
	w.inputVertices = len(vertices)
	w.weldInput = 0
	w.merged = 0
	w.dropped = 0
	w.welded = false
	return nil
}

// SetEpsilon replaces the position, normal and UV tolerances.
func (w *MeshVertexWelder) SetEpsilon(position, normal, uv float64) error {
	if position < 0 || normal < 0 || uv < 0 {
		return ErrInvalidEpsilon
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.cfg.PositionEpsilon = position
	w.cfg.NormalEpsilon = normal
	w.cfg.UVEpsilon = uv
	return nil
}

// Weld merges vertices whose position and attributes are equivalent.
func (w *MeshVertexWelder) Weld() (WeldStats, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	inputCount := len(w.vertices)
	if inputCount == 0 {
		return WeldStats{}, ErrEmptyMesh
	}

	newVertices := make([]Vertex, 0, inputCount)
	passMap := make([]int, inputCount)
	buckets := make(map[positionBucket][]int)

	for i, vertex := range w.vertices {
		key := makePositionBucket(vertex.Position, w.cfg.PositionEpsilon)
		candidates, exists := buckets[key]
		if !exists {
			if len(buckets) >= w.cfg.MaxBuckets {
				return WeldStats{}, ErrBucketLimit
			}
			candidates = nil
		}

		canonical := -1
		for _, candidate := range candidates {
			if attributesEquivalent(newVertices[candidate], vertex, w.cfg) {
				canonical = candidate
				break
			}
		}
		if canonical == -1 {
			canonical = len(newVertices)
			newVertices = append(newVertices, vertex)
			candidates = append(candidates, canonical)
			buckets[key] = candidates
		}
		passMap[i] = canonical
	}

	newFaces := make([]Face, len(w.faces))
	for i, face := range w.faces {
		newFaces[i] = Face{
			A:        passMap[face.A],
			B:        passMap[face.B],
			C:        passMap[face.C],
			Material: face.Material,
		}
	}

	newRemap := make([]int, len(w.remap))
	for i, current := range w.remap {
		if current < 0 {
			newRemap[i] = -1
			continue
		}
		if current >= len(passMap) {
			return WeldStats{}, ErrIndexOutOfRange
		}
		newRemap[i] = passMap[current]
	}

	w.vertices = newVertices
	w.faces = newFaces
	w.remap = newRemap
	w.weldInput = inputCount
	w.merged = inputCount - len(newVertices)
	w.welded = true

	stats := w.statsLocked()
	return stats, nil
}

// Remap reports the surviving index of an input vertex.
func (w *MeshVertexWelder) Remap(index int) (int, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if index < 0 || index >= len(w.remap) {
		return 0, ErrIndexOutOfRange
	}
	mapped := w.remap[index]
	if mapped < 0 || mapped >= len(w.vertices) {
		return 0, ErrIndexOutOfRange
	}
	return mapped, nil
}

// Compact drops unreferenced vertices and renumbers the survivors.
func (w *MeshVertexWelder) Compact() (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := validateFaces(w.vertices, w.faces); err != nil {
		return 0, err
	}

	used := make([]bool, len(w.vertices))
	for _, face := range w.faces {
		used[face.A] = true
		used[face.B] = true
		used[face.C] = true
	}

	newVertices := make([]Vertex, 0, len(w.vertices))
	oldToNew := make([]int, len(w.vertices))
	for i := range oldToNew {
		oldToNew[i] = -1
	}
	for i, vertex := range w.vertices {
		if !used[i] {
			continue
		}
		oldToNew[i] = len(newVertices)
		newVertices = append(newVertices, vertex)
	}

	newFaces := make([]Face, len(w.faces))
	for i, face := range w.faces {
		newFaces[i] = Face{
			A:        oldToNew[face.A],
			B:        oldToNew[face.B],
			C:        oldToNew[face.C],
			Material: face.Material,
		}
	}

	newRemap := make([]int, len(w.remap))
	for i, current := range w.remap {
		if current < 0 {
			newRemap[i] = -1
			continue
		}
		newRemap[i] = oldToNew[current]
	}

	w.vertices = newVertices
	w.faces = newFaces
	w.remap = newRemap
	return len(newVertices), nil
}

// DropDegenerate removes zero area faces in original face order.
func (w *MeshVertexWelder) DropDegenerate() (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := validateFaces(w.vertices, w.faces); err != nil {
		return 0, err
	}

	kept := make([]Face, 0, len(w.faces))
	for _, face := range w.faces {
		if !degenerateFace(w.vertices, face) {
			kept = append(kept, face)
		}
	}

	dropped := len(w.faces) - len(kept)
	w.faces = kept
	w.dropped = dropped
	return dropped, nil
}

// MaterialGroups groups surviving faces by material slot.
func (w *MeshVertexWelder) MaterialGroups() ([]MaterialGroup, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return materialGroupsLocked(w.faces), nil
}

// Stats returns the statistics of the last weld pass.
func (w *MeshVertexWelder) Stats() (WeldStats, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if !w.welded {
		return WeldStats{}, ErrNotWelded
	}
	return w.statsLocked(), nil
}

// Vertices returns the current vertex list.
func (w *MeshVertexWelder) Vertices() ([]Vertex, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]Vertex(nil), w.vertices...), nil
}

// Faces returns the current face list.
func (w *MeshVertexWelder) Faces() ([]Face, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]Face(nil), w.faces...), nil
}

// Snapshot serialises the current welder state.
func (w *MeshVertexWelder) Snapshot() ([]byte, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	state := snapshotState{
		Version:       snapshotVersion,
		Config:        w.cfg,
		Vertices:      append([]Vertex(nil), w.vertices...),
		Faces:         append([]Face(nil), w.faces...),
		Remap:         append([]int(nil), w.remap...),
		InputVertices: w.inputVertices,
		WeldInput:     w.weldInput,
		Merged:        w.merged,
		Dropped:       w.dropped,
		Welded:        w.welded,
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256(payload)
	data := make([]byte, 0, len(snapshotMagic)+len(digest)+len(payload))
	data = append(data, snapshotMagic...)
	data = append(data, digest[:]...)
	data = append(data, payload...)
	return data, nil
}

// Restore replaces the current state with a serialised one.
func (w *MeshVertexWelder) Restore(data []byte) error {
	state, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.cfg = state.Config
	w.vertices = state.Vertices
	w.faces = state.Faces
	w.remap = state.Remap
	w.inputVertices = state.InputVertices
	w.weldInput = state.WeldInput
	w.merged = state.Merged
	w.dropped = state.Dropped
	w.welded = state.Welded
	return nil
}

const snapshotVersion = 1

var snapshotMagic = []byte("MVWSNAPSHOT\x01")

type snapshotState struct {
	Version       int          `json:"version"`
	Config        WelderConfig `json:"config"`
	Vertices      []Vertex     `json:"vertices"`
	Faces         []Face       `json:"faces"`
	Remap         []int        `json:"remap"`
	InputVertices int          `json:"input_vertices"`
	WeldInput     int          `json:"weld_input"`
	Merged        int          `json:"merged"`
	Dropped       int          `json:"dropped"`
	Welded        bool         `json:"welded"`
}

type positionBucket struct {
	X uint64
	Y uint64
	Z uint64
}

func validateConfig(cfg WelderConfig) error {
	if cfg.PositionEpsilon < 0 || cfg.NormalEpsilon < 0 || cfg.UVEpsilon < 0 || cfg.ColorEpsilon < 0 {
		return ErrInvalidEpsilon
	}
	if cfg.MaxVertices < 0 {
		return ErrVertexLimit
	}
	if cfg.MaxBuckets < 0 {
		return ErrBucketLimit
	}
	return nil
}

func validateFaces(vertices []Vertex, faces []Face) error {
	vertexCount := len(vertices)
	for _, face := range faces {
		if face.A < 0 || face.A >= vertexCount ||
			face.B < 0 || face.B >= vertexCount ||
			face.C < 0 || face.C >= vertexCount {
			return ErrFaceIndex
		}
	}
	return nil
}

func makePositionBucket(position Vec3, epsilon float64) positionBucket {
	return positionBucket{
		X: quantise(position.X, epsilon),
		Y: quantise(position.Y, epsilon),
		Z: quantise(position.Z, epsilon),
	}
}

func quantise(value, epsilon float64) uint64 {
	if epsilon == 0 {
		if value == 0 {
			value = 0
		}
		return math.Float64bits(value)
	}

	quantised := math.Floor(value / epsilon)
	if quantised == 0 {
		quantised = 0
	}
	return math.Float64bits(quantised)
}

func attributesEquivalent(a, b Vertex, cfg WelderConfig) bool {
	return scalarsEquivalent(a.Normal.X, b.Normal.X, cfg.NormalEpsilon) &&
		scalarsEquivalent(a.Normal.Y, b.Normal.Y, cfg.NormalEpsilon) &&
		scalarsEquivalent(a.Normal.Z, b.Normal.Z, cfg.NormalEpsilon) &&
		scalarsEquivalent(a.UV.U, b.UV.U, cfg.UVEpsilon) &&
		scalarsEquivalent(a.UV.V, b.UV.V, cfg.UVEpsilon) &&
		coloursEquivalent(a.Color, b.Color, cfg.ColorEpsilon)
}

func scalarsEquivalent(a, b, epsilon float64) bool {
	if a == b {
		return true
	}
	if math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	return math.Abs(a-b) <= epsilon
}

func coloursEquivalent(a, b RGBA, epsilon int) bool {
	return colourComponentWithin(a.R, b.R, epsilon) &&
		colourComponentWithin(a.G, b.G, epsilon) &&
		colourComponentWithin(a.B, b.B, epsilon) &&
		colourComponentWithin(a.A, b.A, epsilon)
}

func colourComponentWithin(a, b uint8, epsilon int) bool {
	difference := int(a) - int(b)
	if difference < 0 {
		difference = -difference
	}
	return difference <= epsilon
}

func degenerateFace(vertices []Vertex, face Face) bool {
	if face.A == face.B || face.B == face.C || face.A == face.C {
		return true
	}

	a := vertices[face.A].Position
	b := vertices[face.B].Position
	c := vertices[face.C].Position
	ab := Vec3{X: b.X - a.X, Y: b.Y - a.Y, Z: b.Z - a.Z}
	ac := Vec3{X: c.X - a.X, Y: c.Y - a.Y, Z: c.Z - a.Z}
	cross := Vec3{
		X: ab.Y*ac.Z - ab.Z*ac.Y,
		Y: ab.Z*ac.X - ab.X*ac.Z,
		Z: ab.X*ac.Y - ab.Y*ac.X,
	}
	return cross.X == 0 && cross.Y == 0 && cross.Z == 0
}

func materialGroupsLocked(faces []Face) []MaterialGroup {
	byMaterial := make(map[int]int)
	groups := make([]MaterialGroup, 0)
	for index, face := range faces {
		groupIndex, exists := byMaterial[face.Material]
		if !exists {
			groupIndex = len(groups)
			byMaterial[face.Material] = groupIndex
			groups = append(groups, MaterialGroup{Material: face.Material})
		}
		groups[groupIndex].Faces = append(groups[groupIndex].Faces, index)
	}

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Material < groups[j].Material
	})
	return groups
}

func (w *MeshVertexWelder) statsLocked() WeldStats {
	return WeldStats{
		InputVertices:  w.weldInput,
		OutputVertices: len(w.vertices),
		Merged:         w.merged,
		Faces:          len(w.faces),
		Dropped:        w.dropped,
		Groups:         len(materialGroupsLocked(w.faces)),
	}
}

func decodeSnapshot(data []byte) (snapshotState, error) {
	headerLength := len(snapshotMagic) + sha256.Size
	if len(data) < headerLength || !bytes.Equal(data[:len(snapshotMagic)], snapshotMagic) {
		return snapshotState{}, ErrBadSnapshot
	}

	expectedDigest := data[len(snapshotMagic):headerLength]
	payload := data[headerLength:]
	actualDigest := sha256.Sum256(payload)
	if subtle.ConstantTimeCompare(expectedDigest, actualDigest[:]) != 1 {
		return snapshotState{}, ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(payload, &state); err != nil {
		return snapshotState{}, ErrBadSnapshot
	}
	if err := validateSnapshot(state); err != nil {
		return snapshotState{}, ErrBadSnapshot
	}
	return state, nil
}

func validateSnapshot(state snapshotState) error {
	if state.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if validateConfig(state.Config) != nil {
		return ErrBadSnapshot
	}
	if state.InputVertices < 0 || len(state.Vertices) > state.Config.MaxVertices {
		return ErrBadSnapshot
	}
	if len(state.Remap) != state.InputVertices || state.WeldInput < 0 || state.Merged < 0 || state.Dropped < 0 {
		return ErrBadSnapshot
	}
	if validateFaces(state.Vertices, state.Faces) != nil {
		return ErrBadSnapshot
	}
	for _, mapped := range state.Remap {
		if mapped < -1 || mapped >= len(state.Vertices) {
			return ErrBadSnapshot
		}
	}
	return nil
}
