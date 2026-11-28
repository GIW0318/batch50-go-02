package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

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
	if cfg.GridMs <= 0 || !positiveFinite(cfg.TolerancePx) || !positiveFinite(cfg.BaseMsPerPixel) {
		return nil, ErrInvalidConfig
	}
	return &TimelineSnapResolver{
		cfg:         cfg,
		markers:     map[string]Marker{},
		gridMs:      cfg.GridMs,
		tolerancePx: cfg.TolerancePx,
		zoom:        1,
		seq:         1,
		groups:      map[string][]GroupMember{},
		clipGroup:   map[string]string{},
		positions:   map[string]int64{},
	}, nil
}

func (r *TimelineSnapResolver) SetGrid(gridMs int64) error {
	if gridMs <= 0 {
		return ErrInvalidGrid
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.gridMs = gridMs
	r.cfg.GridMs = gridMs
	return nil
}

func (r *TimelineSnapResolver) SetTolerance(tolerancePx float64) error {
	if !positiveFinite(tolerancePx) {
		return ErrInvalidTolerance
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.tolerancePx = tolerancePx
	r.cfg.TolerancePx = tolerancePx
	return nil
}

func (r *TimelineSnapResolver) SetZoom(zoom float64) error {
	if !positiveFinite(zoom) {
		return ErrInvalidZoom
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.zoom = zoom
	return nil
}

func (r *TimelineSnapResolver) AddMarker(id string, atMs int64, kind string, priority int) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalidMarker
	}
	if kind != KindMarker && kind != KindEdge {
		return ErrInvalidKind
	}
	if atMs < 0 {
		return ErrNegativeTime
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.markers[id]; exists {
		return ErrDuplicateMarker
	}

	r.markers[id] = Marker{
		ID:       id,
		AtMs:     atMs,
		Kind:     kind,
		Priority: priority,
		Seq:      r.seq,
	}
	r.order = append(r.order, id)
	r.seq++
	return nil
}

func (r *TimelineSnapResolver) RemoveMarker(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.markers[id]; !exists {
		return ErrMarkerNotFound
	}

	delete(r.markers, id)
	for i, markerID := range r.order {
		if markerID == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	return nil
}

func (r *TimelineSnapResolver) Snap(refMs int64) (SnapResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapLocked(refMs), nil
}

func (r *TimelineSnapResolver) Move(clipID string, toMs int64) (SnapResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := r.snapLocked(toMs)
	if groupID, grouped := r.clipGroup[clipID]; grouped {
		offset := int64(0)
		for _, member := range r.groups[groupID] {
			if member.ClipID == clipID {
				offset = member.OffsetMs
				break
			}
		}
		anchor := result.AtMs - offset
		for _, member := range r.groups[groupID] {
			r.positions[member.ClipID] = anchor + member.OffsetMs
		}
		return result, nil
	}

	r.positions[clipID] = result.AtMs
	return result, nil
}

func (r *TimelineSnapResolver) AddToGroup(groupID, clipID string, offsetMs int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.clipGroup[clipID]; exists {
		return ErrDuplicateMember
	}

	r.clipGroup[clipID] = groupID
	r.groups[groupID] = append(r.groups[groupID], GroupMember{
		ClipID:   clipID,
		OffsetMs: offsetMs,
	})
	return nil
}

func (r *TimelineSnapResolver) GroupClips(groupID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	members, exists := r.groups[groupID]
	if !exists {
		return nil
	}
	clips := make([]string, len(members))
	for i, member := range members {
		clips[i] = member.ClipID
	}
	return clips
}

func (r *TimelineSnapResolver) Position(clipID string) (int64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	position, exists := r.positions[clipID]
	return position, exists
}

func (r *TimelineSnapResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	state := timelineSnapshot{
		Version:        snapshotVersion,
		GridMs:         r.gridMs,
		TolerancePx:    r.tolerancePx,
		BaseMsPerPixel: r.cfg.BaseMsPerPixel,
		Zoom:           r.zoom,
		NextSeq:        r.seq,
		Markers:        make([]Marker, 0, len(r.markers)),
		Positions:      make(map[string]int64, len(r.positions)),
	}
	for _, id := range r.order {
		if marker, exists := r.markers[id]; exists {
			state.Markers = append(state.Markers, marker)
		}
	}
	groupIDs := make([]string, 0, len(r.groups))
	for groupID := range r.groups {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Strings(groupIDs)
	state.Groups = make([]snapshotGroup, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		members := r.groups[groupID]
		copied := make([]GroupMember, len(members))
		copy(copied, members)
		state.Groups = append(state.Groups, snapshotGroup{ID: groupID, Members: copied})
	}
	for clipID, position := range r.positions {
		state.Positions[clipID] = position
	}
	r.mu.Unlock()

	return json.Marshal(state)
}

func (r *TimelineSnapResolver) Restore(data []byte) error {
	var state timelineSnapshot
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Markers == nil || state.Groups == nil || state.Positions == nil {
		return ErrBadSnapshot
	}

	markers := make(map[string]Marker, len(state.Markers))
	order := make([]string, 0, len(state.Markers))
	sequences := make(map[int]struct{}, len(state.Markers))
	maxSeq := 0
	for _, marker := range state.Markers {
		if strings.TrimSpace(marker.ID) == "" || (marker.Kind != KindMarker && marker.Kind != KindEdge) || marker.AtMs < 0 || marker.Seq <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := markers[marker.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := sequences[marker.Seq]; exists {
			return ErrBadSnapshot
		}
		markers[marker.ID] = marker
		order = append(order, marker.ID)
		sequences[marker.Seq] = struct{}{}
		if marker.Seq > maxSeq {
			maxSeq = marker.Seq
		}
	}
	if state.Version != snapshotVersion || state.GridMs <= 0 || !positiveFinite(state.TolerancePx) || !positiveFinite(state.BaseMsPerPixel) || !positiveFinite(state.Zoom) {
		return ErrBadSnapshot
	}
	if state.NextSeq <= 0 || state.NextSeq <= maxSeq {
		return ErrBadSnapshot
	}

	groups := make(map[string][]GroupMember, len(state.Groups))
	clipGroup := make(map[string]string)
	for _, group := range state.Groups {
		if _, exists := groups[group.ID]; exists {
			return ErrBadSnapshot
		}
		members := make([]GroupMember, len(group.Members))
		for i, member := range group.Members {
			if _, exists := clipGroup[member.ClipID]; exists {
				return ErrBadSnapshot
			}
			clipGroup[member.ClipID] = group.ID
			members[i] = member
		}
		groups[group.ID] = members
	}

	positions := make(map[string]int64, len(state.Positions))
	for clipID, position := range state.Positions {
		positions[clipID] = position
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = SnapConfig{
		GridMs:         state.GridMs,
		TolerancePx:    state.TolerancePx,
		BaseMsPerPixel: state.BaseMsPerPixel,
	}
	r.gridMs = state.GridMs
	r.tolerancePx = state.TolerancePx
	r.zoom = state.Zoom
	r.seq = state.NextSeq
	r.markers = markers
	r.order = order
	r.groups = groups
	r.clipGroup = clipGroup
	r.positions = positions
	return nil
}

const snapshotVersion = 1

type timelineSnapshot struct {
	Version        int              `json:"version"`
	GridMs         int64            `json:"grid_ms"`
	TolerancePx    float64          `json:"tolerance_px"`
	BaseMsPerPixel float64          `json:"base_ms_per_pixel"`
	Zoom           float64          `json:"zoom"`
	NextSeq        int              `json:"next_seq"`
	Markers        []Marker         `json:"markers"`
	Groups         []snapshotGroup  `json:"groups"`
	Positions      map[string]int64 `json:"positions"`
}

type snapshotGroup struct {
	ID      string        `json:"id"`
	Members []GroupMember `json:"members"`
}

type snapCandidate struct {
	at       int64
	id       string
	kind     string
	priority int
	seq      int
	isGrid   bool
	distance uint64
}

func (r *TimelineSnapResolver) snapLocked(refMs int64) SnapResult {
	tolerance := r.tolerancePx * r.cfg.BaseMsPerPixel / r.zoom

	gridAt := nearestGrid(refMs, r.gridMs)
	var best *snapCandidate
	if withinTolerance(absDifference(refMs, gridAt), tolerance) {
		best = &snapCandidate{
			at:       gridAt,
			id:       "grid",
			kind:     KindGrid,
			priority: 0,
			isGrid:   true,
			distance: absDifference(refMs, gridAt),
		}
	}

	for _, marker := range r.markers {
		distance := absDifference(refMs, marker.AtMs)
		if !withinTolerance(distance, tolerance) {
			continue
		}
		candidate := &snapCandidate{
			at:       marker.AtMs,
			id:       marker.ID,
			kind:     marker.Kind,
			priority: marker.Priority,
			seq:      marker.Seq,
			distance: distance,
		}
		if best == nil || candidateWins(candidate, best) {
			best = candidate
		}
	}

	if best == nil {
		return SnapResult{AtMs: refMs}
	}
	return SnapResult{
		Snapped:  true,
		AtMs:     best.at,
		TargetID: best.id,
		Kind:     best.kind,
		Priority: best.priority,
		DeltaMs:  best.at - refMs,
	}
}

func candidateWins(candidate, current *snapCandidate) bool {
	if candidate.isGrid != current.isGrid {
		return !candidate.isGrid
	}
	if candidate.priority != current.priority {
		return candidate.priority > current.priority
	}
	if candidate.distance != current.distance {
		return candidate.distance < current.distance
	}
	return candidate.seq < current.seq
}

func nearestGrid(refMs, gridMs int64) int64 {
	quotient := refMs / gridMs
	remainder := refMs % gridMs
	if remainder == 0 {
		return refMs
	}

	base := quotient * gridMs
	var adjacent int64
	if remainder < 0 {
		const minInt64 = -1 << 63
		if base < minInt64+gridMs {
			return base
		}
		adjacent = base - gridMs
	} else {
		const maxInt64 = 1<<63 - 1
		if base > maxInt64-gridMs {
			return base
		}
		adjacent = base + gridMs
	}

	baseDistance := absDifference(refMs, base)
	adjacentDistance := absDifference(refMs, adjacent)
	if adjacentDistance < baseDistance || (adjacentDistance == baseDistance && adjacent < base) {
		return adjacent
	}
	return base
}

func withinTolerance(distance uint64, tolerance float64) bool {
	return float64(distance) <= tolerance
}

func absDifference(a, b int64) uint64 {
	if a >= b {
		return magnitudeDifference(a, b)
	}
	return magnitudeDifference(b, a)
}

func magnitudeDifference(high, low int64) uint64 {
	if high < 0 || low >= 0 {
		return uint64(high - low)
	}
	return uint64(high) + uint64(-(low + 1)) + 1
}

func positiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}
