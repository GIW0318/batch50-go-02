package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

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

const (
	snapshotMagic   = "root-motion-extractor"
	snapshotVersion = 1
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

type clipState struct {
	spec          ClipSpec
	rootIndex     int
	frameCount    int
	missingRoot   bool
	missingReason string
	extracted     bool
	result        ExtractResult
	rebaseSet     bool
	rebaseFrame   int
}

// RootMotionExtractor pulls root motion out of skeletal clips.
type RootMotionExtractor struct {
	cfg        ExtractorConfig
	stepFrames int
	clips      []*clipState
	byID       map[string]*clipState
}

// NewRootMotionExtractor validates the configuration and builds an extractor.
func NewRootMotionExtractor(cfg ExtractorConfig) (*RootMotionExtractor, error) {
	if cfg.MaxFrames < 0 {
		return nil, ErrFrameLimit
	}
	if cfg.MaxFrames == 0 {
		cfg.MaxFrames = int(^uint(0) >> 1)
	}
	if cfg.StepFrames < 0 {
		return nil, ErrInvalidStep
	}
	if cfg.StepFrames == 0 {
		cfg.StepFrames = 1
	}
	if math.IsNaN(cfg.YawEpsilon) || math.IsInf(cfg.YawEpsilon, 0) || cfg.YawEpsilon < 0 {
		cfg.YawEpsilon = 0
	}

	return &RootMotionExtractor{
		cfg:        cfg,
		stepFrames: cfg.StepFrames,
		byID:       make(map[string]*clipState),
	}, nil
}

// AddClip registers a clip.
func (r *RootMotionExtractor) AddClip(spec ClipSpec) error {
	if strings.TrimSpace(spec.ID) == "" {
		return ErrEmptyClipID
	}
	if _, exists := r.byID[spec.ID]; exists {
		return ErrDuplicateClip
	}
	if strings.TrimSpace(spec.RootBone) == "" {
		return ErrRootBoneRequired
	}
	for _, track := range spec.Tracks {
		if len(track.Frames) > r.cfg.MaxFrames {
			return fmt.Errorf("%w: track %q has %d frames, limit is %d", ErrFrameLimit, track.Name, len(track.Frames), r.cfg.MaxFrames)
		}
	}

	stored := cloneClipSpec(spec)
	state := &clipState{
		spec:      stored,
		rootIndex: -1,
	}
	for i := range stored.Tracks {
		if stored.Tracks[i].Name == stored.RootBone {
			state.rootIndex = i
			state.frameCount = len(stored.Tracks[i].Frames)
			break
		}
	}
	if state.rootIndex < 0 {
		state.missingRoot = true
		state.missingReason = fmt.Sprintf("root bone %q is missing", stored.RootBone)
	} else if state.frameCount == 0 {
		state.missingRoot = true
		state.missingReason = fmt.Sprintf("root bone %q has no frames", stored.RootBone)
	}

	r.clips = append(r.clips, state)
	r.byID[stored.ID] = state
	return nil
}

// SetStepFrames changes how many frames one delta segment spans.
func (r *RootMotionExtractor) SetStepFrames(n int) error {
	if n <= 0 {
		return ErrInvalidStep
	}
	if r.stepFrames == n {
		return nil
	}

	r.stepFrames = n
	r.cfg.StepFrames = n
	for _, clip := range r.clips {
		clip.extracted = false
		clip.result = ExtractResult{}
	}
	return nil
}

// Extract computes the in-place track and the per segment deltas.
func (r *RootMotionExtractor) Extract(clipID string) (ExtractResult, error) {
	clip, err := r.clip(clipID)
	if err != nil {
		return ExtractResult{}, err
	}
	r.extractClip(clip)
	return cloneExtractResult(clip.result), nil
}

// StepDelta reports the root delta between two frame indices.
func (r *RootMotionExtractor) StepDelta(clipID string, from, to int) (SegmentDelta, error) {
	clip, err := r.clip(clipID)
	if err != nil {
		return SegmentDelta{}, err
	}
	if clip.missingRoot {
		return SegmentDelta{}, ErrInvalidRange
	}
	if from < 0 || to < 0 || from >= clip.frameCount || to >= clip.frameCount || from > to {
		return SegmentDelta{}, ErrInvalidRange
	}
	return r.delta(clip, from, to), nil
}

// InPlace returns the root track with the accumulated motion removed.
func (r *RootMotionExtractor) InPlace(clipID string) ([]BoneFrame, error) {
	clip, err := r.clip(clipID)
	if err != nil {
		return nil, err
	}
	if !clip.extracted {
		return nil, ErrNotExtracted
	}
	return cloneBoneFrames(clip.result.InPlace), nil
}

// Rebase moves the accumulated origin so a resume point starts from zero.
func (r *RootMotionExtractor) Rebase(clipID string, at int) error {
	clip, err := r.clip(clipID)
	if err != nil {
		return err
	}
	if clip.missingRoot || at < 0 || at >= clip.frameCount {
		return ErrInvalidRange
	}

	// A rebase sets an absolute origin. Repeating it must not add another
	// displacement to the resume accumulator.
	clip.rebaseSet = true
	clip.rebaseFrame = at
	return nil
}

// LoopDelta returns the seam delta that closes a looping clip.
func (r *RootMotionExtractor) LoopDelta(clipID string) (SegmentDelta, error) {
	clip, err := r.clip(clipID)
	if err != nil {
		return SegmentDelta{}, err
	}
	if clip.missingRoot {
		return SegmentDelta{}, nil
	}
	if clip.frameCount == 0 {
		return SegmentDelta{}, nil
	}
	return r.delta(clip, 0, clip.frameCount-1), nil
}

// MissingRoot reports whether the clip has no usable root track.
func (r *RootMotionExtractor) MissingRoot(clipID string) (bool, string) {
	clip, ok := r.byID[clipID]
	if !ok {
		return false, ""
	}
	return clip.missingRoot, clip.missingReason
}

// Stats returns the statistics of the last extraction.
func (r *RootMotionExtractor) Stats(clipID string) (RootMotionStats, error) {
	clip, err := r.clip(clipID)
	if err != nil {
		return RootMotionStats{}, err
	}
	if !clip.extracted {
		return RootMotionStats{}, ErrNotExtracted
	}

	total := clip.result.Total
	if clip.rebaseSet && !clip.missingRoot {
		origin := r.delta(clip, 0, clip.rebaseFrame)
		total.X -= origin.Translation.X
		total.Z -= origin.Translation.Z
	}

	loopCount := 0
	if clip.spec.Loop && !clip.missingRoot && clip.frameCount > 1 {
		loopCount = 1
	}

	return RootMotionStats{
		ClipID:      clip.spec.ID,
		Frames:      clip.frameCount,
		Segments:    len(clip.result.Segments),
		MissingRoot: clip.missingRoot,
		Reason:      clip.missingReason,
		Total:       total,
		LoopCount:   loopCount,
	}, nil
}

// Clips lists registered clip identifiers in registration order.
func (r *RootMotionExtractor) Clips() []string {
	out := make([]string, len(r.clips))
	for i, clip := range r.clips {
		out[i] = clip.spec.ID
	}
	return out
}

type snapshotClip struct {
	Spec        ClipSpec      `json:"spec"`
	Extracted   bool          `json:"extracted"`
	Result      ExtractResult `json:"result"`
	RebaseSet   bool          `json:"rebase_set"`
	RebaseFrame int           `json:"rebase_frame"`
}

type snapshotPayload struct {
	Magic      string          `json:"magic"`
	Version    int             `json:"version"`
	Config     ExtractorConfig `json:"config"`
	StepFrames int             `json:"step_frames"`
	Clips      []snapshotClip  `json:"clips"`
}

// Snapshot serialises the current extractor state.
func (r *RootMotionExtractor) Snapshot() ([]byte, error) {
	payload := snapshotPayload{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		Config:     r.cfg,
		StepFrames: r.stepFrames,
		Clips:      make([]snapshotClip, 0, len(r.clips)),
	}
	for _, clip := range r.clips {
		payload.Clips = append(payload.Clips, snapshotClip{
			Spec:        cloneClipSpec(clip.spec),
			Extracted:   clip.extracted,
			Result:      cloneExtractResult(clip.result),
			RebaseSet:   clip.rebaseSet,
			RebaseFrame: clip.rebaseFrame,
		})
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the current state with a serialised one.
func (r *RootMotionExtractor) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Config.MaxFrames <= 0 || payload.Config.StepFrames <= 0 || payload.StepFrames <= 0 {
		return ErrBadSnapshot
	}
	if payload.Config.StepFrames != payload.StepFrames {
		return ErrBadSnapshot
	}
	if math.IsNaN(payload.Config.YawEpsilon) || math.IsInf(payload.Config.YawEpsilon, 0) || payload.Config.YawEpsilon < 0 {
		return ErrBadSnapshot
	}

	restored, err := NewRootMotionExtractor(payload.Config)
	if err != nil {
		return ErrBadSnapshot
	}
	restored.stepFrames = payload.StepFrames
	restored.cfg.StepFrames = payload.StepFrames

	for _, saved := range payload.Clips {
		if err := restored.AddClip(saved.Spec); err != nil {
			return ErrBadSnapshot
		}
		clip := restored.clips[len(restored.clips)-1]
		if !saved.Extracted && !emptyExtractResult(saved.Result) {
			return ErrBadSnapshot
		}
		if saved.Extracted {
			restored.extractClip(clip)
			if !sameExtractResult(clip.result, saved.Result) {
				return ErrBadSnapshot
			}
		}
		if saved.RebaseSet {
			if clip.missingRoot || saved.RebaseFrame < 0 || saved.RebaseFrame >= clip.frameCount {
				return ErrBadSnapshot
			}
			clip.rebaseSet = true
			clip.rebaseFrame = saved.RebaseFrame
		}
	}

	*r = *restored
	return nil
}

func (r *RootMotionExtractor) clip(clipID string) (*clipState, error) {
	clip, ok := r.byID[clipID]
	if !ok {
		return nil, ErrUnknownClip
	}
	return clip, nil
}

func (r *RootMotionExtractor) extractClip(clip *clipState) {
	clip.result = ExtractResult{ClipID: clip.spec.ID}
	clip.extracted = true
	if clip.missingRoot {
		return
	}

	frames := clip.spec.Tracks[clip.rootIndex].Frames
	if len(frames) == 0 {
		return
	}

	clip.result.InPlace = make([]BoneFrame, len(frames))
	first := normalizedPosition(frames[0])
	for i, frame := range frames {
		position := normalizedPosition(frame)
		inPlace := frame
		inPlace.Position = Vec3{
			X: position.X - first.X,
			Y: position.Y - first.Y,
			Z: position.Z - first.Z,
		}
		inPlace.Rotation = Vec3{X: 0, Y: frame.Rotation.Y, Z: 0}
		clip.result.InPlace[i] = inPlace
	}

	if len(frames) < 2 {
		return
	}

	step := r.stepFrames
	if step <= 0 {
		step = 1
	}
	for from := 0; from < len(frames)-1; {
		to := from + step
		if to > len(frames)-1 {
			to = len(frames) - 1
		}
		delta := r.delta(clip, from, to)
		clip.result.Segments = append(clip.result.Segments, delta)
		clip.result.Total.X += delta.Translation.X
		clip.result.Total.Z += delta.Translation.Z
		from = to
	}
}

func (r *RootMotionExtractor) delta(clip *clipState, from, to int) SegmentDelta {
	frames := clip.spec.Tracks[clip.rootIndex].Frames
	first := normalizedPosition(frames[from])
	last := normalizedPosition(frames[to])
	yaw := shortestYawDelta(frames[from].Rotation.Y, frames[to].Rotation.Y)
	if math.Abs(yaw) < r.cfg.YawEpsilon {
		yaw = 0
	}
	return SegmentDelta{
		From: from,
		To:   to,
		Translation: Vec3{
			X: last.X - first.X,
			Z: last.Z - first.Z,
		},
		YawDeg: yaw,
	}
}

func normalizedPosition(frame BoneFrame) Vec3 {
	position := frame.Position
	if frame.Scale.X != 0 && !math.IsNaN(frame.Scale.X) && !math.IsInf(frame.Scale.X, 0) {
		position.X /= frame.Scale.X
	}
	if frame.Scale.Y != 0 && !math.IsNaN(frame.Scale.Y) && !math.IsInf(frame.Scale.Y, 0) {
		position.Y /= frame.Scale.Y
	}
	if frame.Scale.Z != 0 && !math.IsNaN(frame.Scale.Z) && !math.IsInf(frame.Scale.Z, 0) {
		position.Z /= frame.Scale.Z
	}
	return position
}

func shortestYawDelta(from, to float64) float64 {
	delta := math.Mod(to-from, 360)
	if delta > 180 {
		delta -= 360
	} else if delta <= -180 {
		delta += 360
	}
	return delta
}

func cloneClipSpec(spec ClipSpec) ClipSpec {
	out := spec
	out.Tracks = make([]BoneTrack, len(spec.Tracks))
	for i, track := range spec.Tracks {
		out.Tracks[i] = track
		out.Tracks[i].Frames = cloneBoneFrames(track.Frames)
	}
	return out
}

func cloneBoneFrames(frames []BoneFrame) []BoneFrame {
	if frames == nil {
		return nil
	}
	out := make([]BoneFrame, len(frames))
	copy(out, frames)
	return out
}

func cloneExtractResult(result ExtractResult) ExtractResult {
	out := result
	if result.Segments != nil {
		out.Segments = make([]SegmentDelta, len(result.Segments))
		copy(out.Segments, result.Segments)
	}
	out.InPlace = cloneBoneFrames(result.InPlace)
	return out
}

func sameExtractResult(a, b ExtractResult) bool {
	if a.ClipID != b.ClipID || len(a.Segments) != len(b.Segments) || len(a.InPlace) != len(b.InPlace) {
		return false
	}
	if !sameVec3(a.Total, b.Total) {
		return false
	}
	for i := range a.Segments {
		if a.Segments[i] != b.Segments[i] {
			return false
		}
	}
	for i := range a.InPlace {
		if a.InPlace[i] != b.InPlace[i] {
			return false
		}
	}
	return true
}

func emptyExtractResult(result ExtractResult) bool {
	return result.ClipID == "" && len(result.Segments) == 0 && len(result.InPlace) == 0 && sameVec3(result.Total, Vec3{})
}

func sameVec3(a, b Vec3) bool {
	return a.X == b.X && a.Y == b.Y && a.Z == b.Z
}
