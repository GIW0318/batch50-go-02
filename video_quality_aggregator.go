package task

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"sort"
	"sync"
)

var (
	ErrInvalidFrameSize  = errors.New("invalid frame size")
	ErrFrameSizeMismatch = errors.New("luma length does not match frame size")
	ErrFrameOrder        = errors.New("frame index is not increasing")
	ErrPTSOrder          = errors.New("presentation time is not increasing")
	ErrFrameLimit        = errors.New("frame window limit reached")
	ErrFrameNotFound     = errors.New("frame not found")
	ErrUnsupportedPool   = errors.New("unsupported pooling method")
	ErrBadWeights        = errors.New("invalid weights")
	ErrNoFrames          = errors.New("no frames recorded")
	ErrBadSnapshot       = errors.New("invalid snapshot")
)

const (
	MinDimension = 8
	MaxDimension = 4096
	MaxPixels    = 1 << 24
	MaxFrames    = 256

	blockDimension       = 8
	blackLumaThreshold   = 16.0
	freezeDiffThreshold  = 2.0
	worstPoolPercentile  = 0.10
	snapshotVersion      = 1
	snapshotFooterLength = 4
)

const snapshotMagic = "VQAGG01\n"

// Weights controls how the four objective metrics combine into a score.
type Weights struct {
	Blockiness float64
	Blur       float64
	Freeze     float64
	Black      float64
}

type frameRecord struct {
	index      int
	pts        int64
	sceneCut   bool
	luma       []byte
	blockiness float64
	blur       float64
	meanLuma   float64

	// intervalDuration is the PTS distance from the preceding frame. The
	// scene-cut interval remains part of the window duration, but its current
	// frame is deliberately excluded from freeze accumulation.
	intervalDuration float64
	freezeDuration   float64
}

// VideoQualityAggregator scores decoded luma planes frame by frame.
type VideoQualityAggregator struct {
	mu      sync.RWMutex
	width   int
	height  int
	weights Weights
	frames  []frameRecord
}

func defaultWeights() Weights {
	return Weights{Blockiness: 0.4, Blur: 0.3, Freeze: 0.2, Black: 0.1}
}

func NewVideoQualityAggregator() *VideoQualityAggregator {
	return &VideoQualityAggregator{weights: defaultWeights()}
}

func validFrameSize(w, h int) bool {
	if w < MinDimension || w > MaxDimension || h < MinDimension || h > MaxDimension {
		return false
	}
	return w*h <= MaxPixels
}

func (v *VideoQualityAggregator) SetFrameSize(w, h int) error {
	if !validFrameSize(w, h) {
		return ErrInvalidFrameSize
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.width != w || v.height != h {
		v.width = w
		v.height = h
		v.frames = nil
	}
	return nil
}

func (v *VideoQualityAggregator) AddFrame(index int, pts int64, luma []byte, sceneCut bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if !validFrameSize(v.width, v.height) {
		return ErrInvalidFrameSize
	}
	framePixels := v.width * v.height
	if len(luma) != framePixels {
		return ErrFrameSizeMismatch
	}

	n := len(v.frames)
	if n > 0 {
		last := &v.frames[n-1]
		if index <= last.index {
			return ErrFrameOrder
		}
		if pts <= last.pts {
			return ErrPTSOrder
		}
	}
	if n >= MaxFrames {
		return ErrFrameLimit
	}

	lumaCopy := make([]byte, len(luma))
	copy(lumaCopy, luma)
	blockiness, blur, meanLuma := analyzeLuma(v.width, v.height, lumaCopy)

	frame := frameRecord{
		index:      index,
		pts:        pts,
		sceneCut:   sceneCut,
		luma:       lumaCopy,
		blockiness: blockiness,
		blur:       blur,
		meanLuma:   meanLuma,
	}
	if n > 0 {
		previous := &v.frames[n-1]
		frame.intervalDuration = float64(pts) - float64(previous.pts)
		if !sceneCut && framesAreFrozen(previous.luma, lumaCopy) {
			frame.freezeDuration = frame.intervalDuration
		}
	}
	v.frames = append(v.frames, frame)
	return nil
}

func analyzeLuma(w, h int, luma []byte) (blockiness, blur, meanLuma float64) {
	var lumaSum int64
	var boundaryGradient, interiorGradient uint64
	var boundarySamples, interiorSamples int64

	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			pixel := int64(luma[row+x])
			lumaSum += pixel

			if x > 0 {
				gradient := absByteDiff(luma[row+x], luma[row+x-1])
				if x%blockDimension == 0 {
					boundaryGradient += uint64(gradient)
					boundarySamples++
				} else {
					interiorGradient += uint64(gradient)
					interiorSamples++
				}
			}
			if y > 0 {
				gradient := absByteDiff(luma[row+x], luma[(y-1)*w+x])
				if y%blockDimension == 0 {
					boundaryGradient += uint64(gradient)
					boundarySamples++
				} else {
					interiorGradient += uint64(gradient)
					interiorSamples++
				}
			}
		}
	}

	meanLuma = float64(lumaSum) / float64(w*h)
	totalGradient := boundaryGradient + interiorGradient
	totalSamples := boundarySamples + interiorSamples
	if totalGradient == 0 {
		if meanLuma <= blackLumaThreshold {
			// A black frame has no detail to assess. Treat it as neither
			// blocking nor maximally blurred.
			return 0, 0, meanLuma
		}
		return 0, 1, meanLuma
	}

	if boundarySamples > 0 && interiorSamples > 0 {
		boundaryMean := float64(boundaryGradient) / float64(boundarySamples)
		interiorMean := float64(interiorGradient) / float64(interiorSamples)
		blockiness = (boundaryMean - interiorMean) / 255.0
	}

	highFrequency := float64(totalGradient) / float64(totalSamples) / 255.0
	blur = 1.0 - highFrequency

	return clamp01(blockiness), clamp01(blur), meanLuma
}

func absByteDiff(a, b byte) int {
	if a >= b {
		return int(a - b)
	}
	return int(b - a)
}

func framesAreFrozen(previous, current []byte) bool {
	if len(previous) != len(current) || len(current) == 0 {
		return false
	}
	var difference uint64
	for i, value := range current {
		difference += uint64(absByteDiff(previous[i], value))
	}
	return float64(difference)/float64(len(current)) < freezeDiffThreshold
}

func (v *VideoQualityAggregator) frameLocked(index int) *frameRecord {
	for i := range v.frames {
		if v.frames[i].index == index {
			return &v.frames[i]
		}
	}
	return nil
}

func (v *VideoQualityAggregator) Blockiness(index int) (float64, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	frame := v.frameLocked(index)
	if frame == nil {
		return 0, ErrFrameNotFound
	}
	return frame.blockiness, nil
}

func (v *VideoQualityAggregator) Blur(index int) (float64, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	frame := v.frameLocked(index)
	if frame == nil {
		return 0, ErrFrameNotFound
	}
	return frame.blur, nil
}

func (v *VideoQualityAggregator) freezeRatioLocked() float64 {
	if len(v.frames) < 2 {
		return 0
	}
	var totalDuration, frozenDuration float64
	for i := 1; i < len(v.frames); i++ {
		totalDuration += v.frames[i].intervalDuration
		frozenDuration += v.frames[i].freezeDuration
	}
	if totalDuration <= 0 {
		return 0
	}
	return clamp01(frozenDuration / totalDuration)
}

func (v *VideoQualityAggregator) FreezeRatio() float64 {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.freezeRatioLocked()
}

func (v *VideoQualityAggregator) blackRatioLocked() float64 {
	if len(v.frames) == 0 {
		return 0
	}
	darkFrames := 0
	for i := range v.frames {
		if v.frames[i].meanLuma <= blackLumaThreshold {
			darkFrames++
		}
	}
	return float64(darkFrames) / float64(len(v.frames))
}

func (v *VideoQualityAggregator) BlackRatio() float64 {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.blackRatioLocked()
}

func (v *VideoQualityAggregator) frameQualityLocked(frame *frameRecord) float64 {
	freezeFraction := 0.0
	if frame.intervalDuration > 0 {
		freezeFraction = frame.freezeDuration / frame.intervalDuration
	}
	blackFraction := 0.0
	if frame.meanLuma <= blackLumaThreshold {
		blackFraction = 1
	}

	score := v.weights.Blockiness*frame.blockiness +
		v.weights.Blur*(1-frame.blur) +
		v.weights.Freeze*(1-freezeFraction) +
		v.weights.Black*(1-blackFraction)
	return clamp01(score)
}

func (v *VideoQualityAggregator) Pool(method string) (float64, error) {
	switch method {
	case "mean":
		return v.Score()
	case "worst_pct":
		return v.worstPercentilePool()
	case "scene_weighted":
		return v.sceneWeightedPool()
	default:
		return 0, ErrUnsupportedPool
	}
}

func (v *VideoQualityAggregator) worstPercentilePool() (float64, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	if len(v.frames) == 0 {
		return 0, ErrNoFrames
	}
	qualities := make([]float64, len(v.frames))
	for i := range v.frames {
		qualities[i] = v.frameQualityLocked(&v.frames[i])
	}
	sort.Float64s(qualities)

	// Nearest-rank percentile: with fewer than ten samples this deliberately
	// selects the real worst sample instead of inventing a zero-filled tail.
	rank := int(math.Ceil(float64(len(qualities)) * worstPoolPercentile))
	if rank < 1 {
		rank = 1
	}
	return round4(clamp01(qualities[rank-1])), nil
}

func (v *VideoQualityAggregator) sceneWeightedPool() (float64, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	if len(v.frames) == 0 {
		return 0, ErrNoFrames
	}

	var sceneScores []float64
	var sceneSum float64
	var sceneFrames int
	for i := range v.frames {
		if i > 0 && v.frames[i].sceneCut && sceneFrames > 0 {
			sceneScores = append(sceneScores, sceneSum/float64(sceneFrames))
			sceneSum = 0
			sceneFrames = 0
		}
		sceneSum += v.frameQualityLocked(&v.frames[i])
		sceneFrames++
	}
	if sceneFrames > 0 {
		sceneScores = append(sceneScores, sceneSum/float64(sceneFrames))
	}

	var total float64
	for _, score := range sceneScores {
		total += score
	}
	return round4(clamp01(total / float64(len(sceneScores)))), nil
}

func (v *VideoQualityAggregator) scoreLocked() (float64, error) {
	if len(v.frames) == 0 {
		return 0, ErrNoFrames
	}

	var blockinessSum, blurSum float64
	for i := range v.frames {
		blockinessSum += v.frames[i].blockiness
		blurSum += v.frames[i].blur
	}
	frameCount := float64(len(v.frames))
	meanBlockiness := blockinessSum / frameCount
	meanBlur := blurSum / frameCount
	freezeRatio := v.freezeRatioLocked()
	blackRatio := v.blackRatioLocked()

	score := v.weights.Blockiness*meanBlockiness +
		v.weights.Blur*(1-meanBlur) +
		v.weights.Freeze*(1-freezeRatio) +
		v.weights.Black*(1-blackRatio)
	return round4(clamp01(score)), nil
}

func (v *VideoQualityAggregator) Score() (float64, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.scoreLocked()
}

func (v *VideoQualityAggregator) Grade(score float64) string {
	switch {
	case score >= 0.9:
		return "A"
	case score >= 0.75:
		return "B"
	case score >= 0.6:
		return "C"
	case score >= 0.4:
		return "D"
	default:
		return "F"
	}
}

func validWeights(w Weights) bool {
	values := [...]float64{w.Blockiness, w.Blur, w.Freeze, w.Black}
	var total float64
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
			return false
		}
		total += value
	}
	return !math.IsNaN(total) && !math.IsInf(total, 0) && total > 0
}

func (v *VideoQualityAggregator) SetWeights(w Weights) error {
	if !validWeights(w) {
		return ErrBadWeights
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.weights = w
	return nil
}

func (v *VideoQualityAggregator) Reset() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.frames = nil
	v.weights = defaultWeights()
	return nil
}

func clamp01(value float64) float64 {
	switch {
	case math.IsNaN(value), value < 0:
		return 0
	case value > 1:
		return 1
	default:
		return value
	}
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

func (v *VideoQualityAggregator) Snapshot() ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	buffer := make([]byte, 0, 8+2+4+4+32+4+len(v.frames)*(8+8+1+40+4+16))
	buffer = append(buffer, snapshotMagic...)
	buffer = appendUint16(buffer, snapshotVersion)
	buffer = appendUint32(buffer, uint32(v.width))
	buffer = appendUint32(buffer, uint32(v.height))
	buffer = appendFloat64(buffer, v.weights.Blockiness)
	buffer = appendFloat64(buffer, v.weights.Blur)
	buffer = appendFloat64(buffer, v.weights.Freeze)
	buffer = appendFloat64(buffer, v.weights.Black)
	buffer = appendUint32(buffer, uint32(len(v.frames)))

	for i := range v.frames {
		frame := &v.frames[i]
		buffer = appendInt64(buffer, int64(frame.index))
		buffer = appendInt64(buffer, frame.pts)
		if frame.sceneCut {
			buffer = append(buffer, 1)
		} else {
			buffer = append(buffer, 0)
		}
		buffer = appendFloat64(buffer, frame.blockiness)
		buffer = appendFloat64(buffer, frame.blur)
		buffer = appendFloat64(buffer, frame.meanLuma)
		buffer = appendFloat64(buffer, frame.intervalDuration)
		buffer = appendFloat64(buffer, frame.freezeDuration)
		buffer = appendUint32(buffer, uint32(len(frame.luma)))
		buffer = append(buffer, frame.luma...)
	}

	checksum := crc32.ChecksumIEEE(buffer)
	buffer = appendUint32(buffer, checksum)
	return buffer, nil
}

func (v *VideoQualityAggregator) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.width = restored.width
	v.height = restored.height
	v.weights = restored.weights
	v.frames = restored.frames
	return nil
}

func decodeSnapshot(data []byte) (*VideoQualityAggregator, error) {
	if len(data) < len(snapshotMagic)+2+snapshotFooterLength {
		return nil, ErrBadSnapshot
	}

	payloadEnd := len(data) - snapshotFooterLength
	payload := data[:payloadEnd]
	wantChecksum := binary.LittleEndian.Uint32(data[payloadEnd:])
	if crc32.ChecksumIEEE(payload) != wantChecksum {
		return nil, ErrBadSnapshot
	}

	reader := snapshotReader{data: payload}
	magic := reader.take(len(snapshotMagic))
	if string(magic) != snapshotMagic {
		return nil, ErrBadSnapshot
	}
	version, ok := reader.uint16()
	if !ok || version != snapshotVersion {
		return nil, ErrBadSnapshot
	}
	width, ok := reader.uint32()
	if !ok {
		return nil, ErrBadSnapshot
	}
	height, ok := reader.uint32()
	if !ok {
		return nil, ErrBadSnapshot
	}
	if uint64(width) > uint64(MaxDimension) || uint64(height) > uint64(MaxDimension) {
		return nil, ErrBadSnapshot
	}
	if (width == 0) != (height == 0) {
		return nil, ErrBadSnapshot
	}
	if width != 0 && !validFrameSize(int(width), int(height)) {
		return nil, ErrBadSnapshot
	}

	var weights Weights
	for _, destination := range []*float64{&weights.Blockiness, &weights.Blur, &weights.Freeze, &weights.Black} {
		value, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		*destination = value
	}
	if !validWeights(weights) {
		return nil, ErrBadSnapshot
	}

	frameCount, ok := reader.uint32()
	if !ok || frameCount > MaxFrames {
		return nil, ErrBadSnapshot
	}
	if frameCount > 0 && width == 0 {
		return nil, ErrBadSnapshot
	}

	pixels := int(width) * int(height)
	frames := make([]frameRecord, 0, int(frameCount))
	for i := 0; i < int(frameCount); i++ {
		index64, ok := reader.int64()
		if !ok || int64(int(index64)) != index64 {
			return nil, ErrBadSnapshot
		}
		pts, ok := reader.int64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		sceneCutByte := reader.take(1)
		if len(sceneCutByte) != 1 || sceneCutByte[0] > 1 {
			return nil, ErrBadSnapshot
		}
		blockiness, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		blur, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		meanLuma, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		intervalDuration, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		freezeDuration, ok := reader.float64()
		if !ok {
			return nil, ErrBadSnapshot
		}
		lumaLength, ok := reader.uint32()
		if !ok || uint64(lumaLength) != uint64(pixels) || pixels == 0 {
			return nil, ErrBadSnapshot
		}
		lumaData := reader.take(int(lumaLength))
		if len(lumaData) != int(lumaLength) {
			return nil, ErrBadSnapshot
		}
		lumaCopy := make([]byte, len(lumaData))
		copy(lumaCopy, lumaData)

		if !unitFinite(blockiness) || !unitFinite(blur) ||
			math.IsNaN(meanLuma) || math.IsInf(meanLuma, 0) ||
			meanLuma < 0 || meanLuma > 255 ||
			!nonNegativeFinite(intervalDuration) || !nonNegativeFinite(freezeDuration) ||
			freezeDuration > intervalDuration {
			return nil, ErrBadSnapshot
		}

		calculatedBlockiness, calculatedBlur, calculatedMean := analyzeLuma(int(width), int(height), lumaCopy)
		if !closeFloat(blockiness, calculatedBlockiness) ||
			!closeFloat(blur, calculatedBlur) ||
			!closeFloat(meanLuma, calculatedMean) {
			return nil, ErrBadSnapshot
		}

		frame := frameRecord{
			index:            int(index64),
			pts:              pts,
			sceneCut:         sceneCutByte[0] == 1,
			luma:             lumaCopy,
			blockiness:       blockiness,
			blur:             blur,
			meanLuma:         meanLuma,
			intervalDuration: intervalDuration,
			freezeDuration:   freezeDuration,
		}

		if i == 0 {
			if intervalDuration != 0 || freezeDuration != 0 {
				return nil, ErrBadSnapshot
			}
		} else {
			previous := &frames[len(frames)-1]
			if frame.index <= previous.index || frame.pts <= previous.pts {
				return nil, ErrBadSnapshot
			}
			expectedInterval := float64(frame.pts) - float64(previous.pts)
			expectedFreeze := 0.0
			if !frame.sceneCut && framesAreFrozen(previous.luma, frame.luma) {
				expectedFreeze = expectedInterval
			}
			if !closeFloat(intervalDuration, expectedInterval) ||
				!closeFloat(freezeDuration, expectedFreeze) {
				return nil, ErrBadSnapshot
			}
		}
		frames = append(frames, frame)
	}
	if reader.remaining() != 0 {
		return nil, ErrBadSnapshot
	}

	return &VideoQualityAggregator{
		width:   int(width),
		height:  int(height),
		weights: weights,
		frames:  frames,
	}, nil
}

func unitFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1
}

func nonNegativeFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func closeFloat(a, b float64) bool {
	return math.Abs(a-b) <= 1e-12
}

type snapshotReader struct {
	data   []byte
	offset int
}

func (r *snapshotReader) take(length int) []byte {
	if length < 0 || r.offset > len(r.data)-length {
		return nil
	}
	value := r.data[r.offset : r.offset+length]
	r.offset += length
	return value
}

func (r *snapshotReader) remaining() int {
	return len(r.data) - r.offset
}

func (r *snapshotReader) uint16() (uint16, bool) {
	value := r.take(2)
	if len(value) != 2 {
		return 0, false
	}
	return binary.LittleEndian.Uint16(value), true
}

func (r *snapshotReader) uint32() (uint32, bool) {
	value := r.take(4)
	if len(value) != 4 {
		return 0, false
	}
	return binary.LittleEndian.Uint32(value), true
}

func (r *snapshotReader) int64() (int64, bool) {
	value := r.take(8)
	if len(value) != 8 {
		return 0, false
	}
	return int64(binary.LittleEndian.Uint64(value)), true
}

func (r *snapshotReader) float64() (float64, bool) {
	value := r.take(8)
	if len(value) != 8 {
		return 0, false
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(value)), true
}

func appendUint16(buffer []byte, value uint16) []byte {
	var encoded [2]byte
	binary.LittleEndian.PutUint16(encoded[:], value)
	return append(buffer, encoded[:]...)
}

func appendUint32(buffer []byte, value uint32) []byte {
	var encoded [4]byte
	binary.LittleEndian.PutUint32(encoded[:], value)
	return append(buffer, encoded[:]...)
}

func appendInt64(buffer []byte, value int64) []byte {
	var encoded [8]byte
	binary.LittleEndian.PutUint64(encoded[:], uint64(value))
	return append(buffer, encoded[:]...)
}

func appendFloat64(buffer []byte, value float64) []byte {
	return appendInt64(buffer, int64(math.Float64bits(value)))
}
