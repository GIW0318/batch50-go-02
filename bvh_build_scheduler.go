package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankTriangleID   = errors.New("triangle id is required")
	ErrInvalidGeometry   = errors.New("triangle geometry is not finite")
	ErrDuplicateTriangle = errors.New("triangle already exists")
	ErrUnknownTriangle   = errors.New("triangle not found")
	ErrTriangleLimit     = errors.New("triangle limit reached")
	ErrEmptyScene        = errors.New("scene has no triangles")
	ErrInvalidLeafSize   = errors.New("leaf size out of range")
	ErrNotBuilt          = errors.New("tree is not built")
	ErrBadSnapshot       = errors.New("invalid snapshot payload")
)

type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type AABB struct {
	Min Vec3 `json:"min"`
	Max Vec3 `json:"max"`
}

type Hit struct {
	ID string  `json:"id"`
	T  float64 `json:"t"`
}

type Stats struct {
	Triangles        int `json:"triangles"`
	Invalidated      int `json:"invalidated"`
	Nodes            int `json:"nodes"`
	Leaves           int `json:"leaves"`
	MaxDepth         int `json:"max_depth"`
	MaxLeafTriangles int `json:"max_leaf_triangles"`
	LeafCapacity     int `json:"leaf_capacity"`
}

type SchedulerConfig struct {
	LeafSize     int
	NodeBudget   int
	MaxTriangles int
}

type BvhBuildScheduler struct {
	cfg SchedulerConfig
}

func NewBvhBuildScheduler(cfg SchedulerConfig) *BvhBuildScheduler {
	return &BvhBuildScheduler{cfg: cfg}
}

func (b *BvhBuildScheduler) AddTriangle(id string, v0, v1, v2 Vec3) error {
	return errNotImplemented
}

func (b *BvhBuildScheduler) UpdateTriangle(id string, v0, v1, v2 Vec3) error {
	return errNotImplemented
}

func (b *BvhBuildScheduler) SetLeafSize(n int) error {
	return errNotImplemented
}

func (b *BvhBuildScheduler) Build() (Stats, error) {
	return Stats{}, errNotImplemented
}

func (b *BvhBuildScheduler) QueryRay(origin, dir Vec3, maxT float64) []Hit {
	return nil
}

func (b *BvhBuildScheduler) QueryBox(box AABB) []string {
	return nil
}

func (b *BvhBuildScheduler) Invalidate(id string) error {
	return errNotImplemented
}

func (b *BvhBuildScheduler) Refit(ids []string) error {
	return errNotImplemented
}

func (b *BvhBuildScheduler) Stats() Stats {
	return Stats{}
}

func (b *BvhBuildScheduler) NodeOrder() []string {
	return nil
}

func (b *BvhBuildScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (b *BvhBuildScheduler) Restore(data []byte) error {
	return errNotImplemented
}
