package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyClipID      = errors.New("clip id is required")
	ErrDuplicateClip    = errors.New("clip already registered")
	ErrRootBoneRequired = errors.New("root bone name is required")
	ErrFrameLimit       = errors.New("frame count exceeds the limit")
	ErrInvalidRange     = errors.New("frame range is invalid")
	ErrInvalidStep      = errors.New("step must be positive")
	ErrUnknownClip      = errors.New("clip not found")
	ErrNotExtracted     = errors.New("clip is not extracted")
	ErrBadSnapshot      = errors.New("invalid snapshot payload")
)

// Vec3 is a three component vector.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// BoneFrame is one sampled pose of a bone.
type BoneFrame struct {
	Time     float64 `json:"time"`
	Position Vec3    `json:"position"`
	Rotation Vec3    `json:"rotation"`
	Scale    Vec3    `json:"scale"`
}

// BoneTrack holds the sampled frames of one bone.
type BoneTrack struct {
	Name   string      `json:"name"`
	Frames []BoneFrame `json:"frames"`
}

// ClipSpec is one animation clip handed to the extractor.
type ClipSpec struct {
	ID       string      `json:"id"`
	Loop     bool        `json:"loop"`
	RootBone string      `json:"root_bone"`
	Tracks   []BoneTrack `json:"tracks"`
}

// SegmentDelta is the root motion produced by one step range.
type SegmentDelta struct {
	From        int     `json:"from"`
	To          int     `json:"to"`
	Translation Vec3    `json:"translation"`
	YawDeg      float64 `json:"yaw_deg"`
}

// ExtractResult is the in-place track plus the per segment deltas.
type ExtractResult struct {
	ClipID   string         `json:"clip_id"`
	Segments []SegmentDelta `json:"segments"`
	Total    Vec3           `json:"total"`
	InPlace  []BoneFrame    `json:"in_place"`
}

// RootMotionStats summarises one extraction.
type RootMotionStats struct {
	ClipID      string `json:"clip_id"`
	Frames      int    `json:"frames"`
	Segments    int    `json:"segments"`
	MissingRoot bool   `json:"missing_root"`
	Reason      string `json:"reason"`
	Total       Vec3   `json:"total"`
	LoopCount   int    `json:"loop_count"`
}

// ExtractorConfig carries the hard limits and the step size.
type ExtractorConfig struct {
	MaxFrames  int
	StepFrames int
	YawEpsilon float64
}

// RootMotionExtractor pulls root motion out of skeletal clips.
type RootMotionExtractor struct {
	cfg ExtractorConfig
}

// NewRootMotionExtractor validates the configuration and builds an extractor.
func NewRootMotionExtractor(cfg ExtractorConfig) (*RootMotionExtractor, error) {
	return &RootMotionExtractor{cfg: cfg}, nil
}

// AddClip registers a clip.
func (r *RootMotionExtractor) AddClip(spec ClipSpec) error {
	return errNotImplemented
}

// SetStepFrames changes how many frames one delta segment spans.
func (r *RootMotionExtractor) SetStepFrames(n int) error {
	return errNotImplemented
}

// Extract computes the in-place track and the per segment deltas.
func (r *RootMotionExtractor) Extract(clipID string) (ExtractResult, error) {
	return ExtractResult{}, errNotImplemented
}

// StepDelta reports the root delta between two frame indices.
func (r *RootMotionExtractor) StepDelta(clipID string, from, to int) (SegmentDelta, error) {
	return SegmentDelta{}, errNotImplemented
}

// InPlace returns the root track with the accumulated motion removed.
func (r *RootMotionExtractor) InPlace(clipID string) ([]BoneFrame, error) {
	return nil, errNotImplemented
}

// Rebase moves the accumulated origin so a resume point starts from zero.
func (r *RootMotionExtractor) Rebase(clipID string, at int) error {
	return errNotImplemented
}

// LoopDelta returns the seam delta that closes a looping clip.
func (r *RootMotionExtractor) LoopDelta(clipID string) (SegmentDelta, error) {
	return SegmentDelta{}, errNotImplemented
}

// MissingRoot reports whether the clip has no usable root track.
func (r *RootMotionExtractor) MissingRoot(clipID string) (bool, string) {
	return false, ""
}

// Stats returns the statistics of the last extraction.
func (r *RootMotionExtractor) Stats(clipID string) (RootMotionStats, error) {
	return RootMotionStats{}, errNotImplemented
}

// Clips lists registered clip identifiers in registration order.
func (r *RootMotionExtractor) Clips() []string {
	return nil
}

// Snapshot serialises the current extractor state.
func (r *RootMotionExtractor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the current state with a serialised one.
func (r *RootMotionExtractor) Restore(data []byte) error {
	return errNotImplemented
}
