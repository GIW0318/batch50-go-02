package task

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
)

var (
	ErrUnsupportedLayout   = errors.New("unsupported channel layout")
	ErrUnsupportedTarget   = errors.New("unsupported target layout")
	ErrBadCoefficients     = errors.New("invalid coefficients")
	ErrUnsupportedMode     = errors.New("unsupported mode")
	ErrBlockLengthMismatch = errors.New("block length does not match layout")
	ErrFrameRange          = errors.New("invalid frame count")
	ErrHeadroomRange       = errors.New("headroom out of range")
	ErrBadSnapshot         = errors.New("invalid snapshot")
)

const (
	Layout51   = "5.1"
	Layout71   = "7.1"
	LayoutMono = "mono"

	TargetStereo = "stereo"
	TargetMono   = "mono"

	LfeOff         = "off"
	LfePassthrough = "passthrough"
	LfeAttenuated  = "attenuated"

	NormNone = "none"
	NormAuto = "auto"
)

const (
	monoChannel   = "mono"
	maxFrames     = 65536
	maxGainAbs    = 4.0
	minHeadroomDB = -60.0
)

// Matrix is the effective downmix coefficient table: Gains[source][target].
type Matrix struct {
	Sources []string
	Targets []string
	Gains   [][]float64
}

// layoutChannels maps each supported layout to its interleaved source order.
var layoutChannels = map[string][]string{
	Layout51:   {"L", "R", "C", "LFE", "Ls", "Rs"},
	Layout71:   {"L", "R", "C", "LFE", "Ls", "Rs", "Lb", "Rb"},
	LayoutMono: {monoChannel},
}

var targetChannels = map[string][]string{
	TargetStereo: {"L", "R"},
	TargetMono:   {monoChannel},
}

// SurroundDownmixPlanner builds and applies a multichannel downmix matrix.
//
// The published gain table is treated as immutable: every configuration
// change builds a fresh table and swifts it in under mu, so a concurrent
// Downmix always observes either the old or the new complete matrix.
type SurroundDownmixPlanner struct {
	mu         sync.RWMutex
	layout     string
	target     string
	lfeMode    string
	normMode   string
	headroomDB float64
	sources    []string
	targets    []string
	gains      [][]float64
	peak       float64
}

func NewSurroundDownmixPlanner() *SurroundDownmixPlanner {
	p := &SurroundDownmixPlanner{
		layout:     Layout51,
		target:     TargetStereo,
		lfeMode:    LfeOff,
		normMode:   NormNone,
		headroomDB: 0,
	}
	p.sources, p.targets, p.gains = defaultMatrix(p.layout, p.target, p.lfeMode)
	return p
}

func defaultMatrix(layout, target, lfeMode string) (sources, targets []string, gains [][]float64) {
	sources = append([]string(nil), layoutChannels[layout]...)
	targets = append([]string(nil), targetChannels[target]...)
	surround := math.Sqrt(0.5)

	for _, ch := range sources {
		row := make([]float64, len(targets))
		switch {
		case ch == monoChannel:
			row[0] = 1
		case ch == "LFE":
			applyLfeGain(row, lfeMode)
		case target == TargetStereo:
			switch ch {
			case "L":
				row[0], row[1] = 1, 0
			case "R":
				row[0], row[1] = 0, 1
			case "C":
				row[0], row[1] = surround, surround
			case "Ls", "Lb":
				row[0], row[1] = surround, -surround
			case "Rs", "Rb":
				row[0], row[1] = -surround, surround
			}
		default:
			switch ch {
			case "L", "R":
				row[0] = surround
			case "C":
				row[0] = 1
			case "Ls", "Rs", "Lb", "Rb":
				row[0] = 0.5
			}
		}
		gains = append(gains, row)
	}
	return sources, targets, gains
}

func applyLfeGain(row []float64, mode string) {
	gain := 0.0
	switch mode {
	case LfePassthrough:
		gain = 1
	case LfeAttenuated:
		gain = 0.5
	default:
		gain = 0
	}
	for i := range row {
		row[i] = gain
	}
}

func (p *SurroundDownmixPlanner) SetLayout(layout string) error {
	if _, ok := layoutChannels[layout]; !ok {
		return ErrUnsupportedLayout
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Rebuild the whole table so coefficients from the previous layout
	// cannot leak into the new one.
	p.layout = layout
	p.sources, p.targets, p.gains = defaultMatrix(layout, p.target, p.lfeMode)
	return nil
}

func (p *SurroundDownmixPlanner) SetTarget(target string) error {
	if _, ok := targetChannels[target]; !ok {
		return ErrUnsupportedTarget
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.target = target
	p.sources, p.targets, p.gains = defaultMatrix(p.layout, target, p.lfeMode)
	return nil
}

func validGainList(gains []float64, width int) bool {
	if len(gains) != width {
		return false
	}
	for _, g := range gains {
		if math.IsNaN(g) || math.IsInf(g, 0) || math.Abs(g) > maxGainAbs {
			return false
		}
	}
	return true
}

func (p *SurroundDownmixPlanner) SetCoefficients(ch string, gains []float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	index := -1
	for i, name := range p.sources {
		if name == ch {
			index = i
			break
		}
	}
	if index < 0 || !validGainList(gains, len(p.targets)) {
		return ErrBadCoefficients
	}

	row := append([]float64(nil), gains...)
	table := make([][]float64, len(p.gains))
	for i := range p.gains {
		if i == index {
			table[i] = row
		} else {
			table[i] = append([]float64(nil), p.gains[i]...)
		}
	}
	p.gains = table
	return nil
}

func (p *SurroundDownmixPlanner) SetLfeMode(mode string) error {
	if mode != LfeOff && mode != LfePassthrough && mode != LfeAttenuated {
		return ErrUnsupportedMode
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lfeMode = mode
	for i, ch := range p.sources {
		if ch == "LFE" {
			row := make([]float64, len(p.targets))
			applyLfeGain(row, mode)
			table := make([][]float64, len(p.gains))
			for j := range p.gains {
				if j == i {
					table[j] = row
				} else {
					table[j] = append([]float64(nil), p.gains[j]...)
				}
			}
			p.gains = table
			break
		}
	}
	return nil
}

func (p *SurroundDownmixPlanner) SetNormalization(mode string) error {
	if mode != NormNone && mode != NormAuto {
		return ErrUnsupportedMode
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.normMode = mode
	return nil
}

func (p *SurroundDownmixPlanner) Downmix(block []float32, frames int) ([]float32, error) {
	if frames <= 0 || frames > maxFrames {
		return nil, ErrFrameRange
	}

	p.mu.RLock()
	sourceCount := len(p.sources)
	targetCount := len(p.targets)
	if len(block) != frames*sourceCount {
		p.mu.RUnlock()
		return nil, ErrBlockLengthMismatch
	}
	gains := make([][]float64, len(p.gains))
	for i := range p.gains {
		gains[i] = append([]float64(nil), p.gains[i]...)
	}
	normMode := p.normMode
	headroomDB := p.headroomDB
	p.mu.RUnlock()

	scale := 1.0
	if normMode == NormAuto {
		// Worst case: every source at full scale aligning constructively
		// on each target. Derived from the matrix only, never from the
		// actual input samples.
		worst := 0.0
		for t := 0; t < targetCount; t++ {
			sum := 0.0
			for s := 0; s < sourceCount; s++ {
				sum += math.Abs(gains[s][t])
			}
			if sum > worst {
				worst = sum
			}
		}
		ceiling := math.Pow(10, headroomDB/20)
		if worst > ceiling {
			scale = ceiling / worst
		}
	}

	out := make([]float32, frames*targetCount)
	peak := 0.0
	for f := 0; f < frames; f++ {
		base := f * sourceCount
		for t := 0; t < targetCount; t++ {
			acc := 0.0
			for s := 0; s < sourceCount; s++ {
				acc += float64(block[base+s]) * gains[s][t]
			}
			acc *= scale
			sample := float32(acc)
			out[f*targetCount+t] = sample
			if abs := math.Abs(acc); abs > peak {
				peak = abs
			}
		}
	}

	p.mu.Lock()
	p.peak = peak
	p.mu.Unlock()
	return out, nil
}

func (p *SurroundDownmixPlanner) Peak() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.peak
}

func (p *SurroundDownmixPlanner) SetHeadroom(db float64) error {
	if math.IsNaN(db) || math.IsInf(db, 0) || db < minHeadroomDB || db > 0 {
		return ErrHeadroomRange
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.headroomDB = db
	return nil
}

func (p *SurroundDownmixPlanner) Explain() (Matrix, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	sources := append([]string(nil), p.sources...)
	targets := append([]string(nil), p.targets...)
	gains := make([][]float64, len(p.gains))
	for i := range p.gains {
		gains[i] = append([]float64(nil), p.gains[i]...)
	}
	return Matrix{Sources: sources, Targets: targets, Gains: gains}, nil
}

func (p *SurroundDownmixPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.layout = Layout51
	p.target = TargetStereo
	p.lfeMode = LfeOff
	p.normMode = NormNone
	p.headroomDB = 0
	p.sources, p.targets, p.gains = defaultMatrix(p.layout, p.target, p.lfeMode)
	return nil
}

type plannerSnapshot struct {
	Layout     string               `json:"layout"`
	Target     string               `json:"target"`
	LfeMode    string               `json:"lfeMode"`
	NormMode   string               `json:"normMode"`
	HeadroomDB float64              `json:"headroomDB"`
	Gains      map[string][]float64 `json:"gains"`
}

func (p *SurroundDownmixPlanner) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snap := plannerSnapshot{
		Layout:     p.layout,
		Target:     p.target,
		LfeMode:    p.lfeMode,
		NormMode:   p.normMode,
		HeadroomDB: p.headroomDB,
		Gains:      make(map[string][]float64, len(p.sources)),
	}
	for i, ch := range p.sources {
		snap.Gains[ch] = append([]float64(nil), p.gains[i]...)
	}
	return json.Marshal(snap)
}

func (p *SurroundDownmixPlanner) Restore(data []byte) error {
	var snap plannerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	sources, ok := layoutChannels[snap.Layout]
	if !ok {
		return ErrBadSnapshot
	}
	targets, ok := targetChannels[snap.Target]
	if !ok {
		return ErrBadSnapshot
	}
	if snap.LfeMode != LfeOff && snap.LfeMode != LfePassthrough && snap.LfeMode != LfeAttenuated {
		return ErrBadSnapshot
	}
	if snap.NormMode != NormNone && snap.NormMode != NormAuto {
		return ErrBadSnapshot
	}
	if math.IsNaN(snap.HeadroomDB) || math.IsInf(snap.HeadroomDB, 0) ||
		snap.HeadroomDB < minHeadroomDB || snap.HeadroomDB > 0 {
		return ErrBadSnapshot
	}
	if len(snap.Gains) != len(sources) {
		return ErrBadSnapshot
	}

	gains := make([][]float64, len(sources))
	for i, ch := range sources {
		row, present := snap.Gains[ch]
		if !present || !validGainList(row, len(targets)) {
			return ErrBadSnapshot
		}
		gains[i] = append([]float64(nil), row...)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.layout = snap.Layout
	p.target = snap.Target
	p.lfeMode = snap.LfeMode
	p.normMode = snap.NormMode
	p.headroomDB = snap.HeadroomDB
	p.sources = append([]string(nil), sources...)
	p.targets = append([]string(nil), targets...)
	p.gains = gains
	return nil
}
