package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidConfig    = errors.New("invalid snap config")
	ErrInvalidGrid      = errors.New("invalid grid spacing")
	ErrInvalidTolerance = errors.New("invalid tolerance")
	ErrInvalidZoom      = errors.New("invalid zoom level")
	ErrInvalidMarker    = errors.New("invalid marker")
	ErrInvalidKind      = errors.New("invalid marker kind")
	ErrNegativeTime     = errors.New("negative timeline position")
	ErrDuplicateMarker  = errors.New("marker already exists")
	ErrMarkerNotFound   = errors.New("marker not found")
	ErrDuplicateMember  = errors.New("clip already in a group")
	ErrBadSnapshot      = errors.New("invalid timeline snapshot")
)

// Snap candidate kinds.
const (
	KindGrid   = "grid"
	KindMarker = "marker"
	KindEdge   = "edge"
)

// SnapConfig holds the timeline grid and the pixel based tolerance.
type SnapConfig struct {
	GridMs         int64
	TolerancePx    float64
	BaseMsPerPixel float64
}

// Marker is a snap target anchored on the timeline.
type Marker struct {
	ID       string
	AtMs     int64
	Kind     string
	Priority int
	Seq      int
}

// SnapResult describes the chosen snap target for one reference point.
type SnapResult struct {
	Snapped  bool
	AtMs     int64
	TargetID string
	Kind     string
	Priority int
	DeltaMs  int64
}

// GroupMember is one linked clip with its offset inside the group.
type GroupMember struct {
	ClipID   string
	OffsetMs int64
}

// TimelineSnapResolver resolves snap targets for timeline editing.
type TimelineSnapResolver struct {
	mu          sync.Mutex
	cfg         SnapConfig
	markers     map[string]Marker
	order       []string
	seq         int
	gridMs      int64
	tolerancePx float64
	zoom        float64
	groups      map[string][]GroupMember
	clipGroup   map[string]string
	positions   map[string]int64
}

func NewTimelineSnapResolver(cfg SnapConfig) (*TimelineSnapResolver, error) {
	return &TimelineSnapResolver{
		cfg:       cfg,
		markers:   map[string]Marker{},
		groups:    map[string][]GroupMember{},
		clipGroup: map[string]string{},
		positions: map[string]int64{},
	}, nil
}

func (r *TimelineSnapResolver) SetGrid(gridMs int64) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) SetTolerance(tolerancePx float64) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) SetZoom(zoom float64) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) AddMarker(id string, atMs int64, kind string, priority int) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) RemoveMarker(id string) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) Snap(refMs int64) (SnapResult, error) {
	return SnapResult{}, errNotImplemented
}

func (r *TimelineSnapResolver) Move(clipID string, toMs int64) (SnapResult, error) {
	return SnapResult{}, errNotImplemented
}

func (r *TimelineSnapResolver) AddToGroup(groupID, clipID string, offsetMs int64) error {
	return errNotImplemented
}

func (r *TimelineSnapResolver) GroupClips(groupID string) []string {
	return nil
}

func (r *TimelineSnapResolver) Position(clipID string) (int64, bool) {
	return 0, false
}

func (r *TimelineSnapResolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *TimelineSnapResolver) Restore(data []byte) error {
	return errNotImplemented
}
