package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
)

var (
	ErrBlankProbeID        = errors.New("probe id is required")
	ErrDuplicateProbe      = errors.New("probe already exists")
	ErrInvalidSH           = errors.New("spherical harmonics payload has the wrong size")
	ErrInvalidPosition     = errors.New("probe position is not finite")
	ErrProbeLimit          = errors.New("probe limit reached")
	ErrUnknownProbe        = errors.New("probe not found")
	ErrBlankCellID         = errors.New("cell id is required")
	ErrDuplicateCellMember = errors.New("cell must reference four distinct probes")
	ErrDegenerateCell      = errors.New("cell probes are coplanar")
	ErrCellLimit           = errors.New("cell limit reached")
	ErrOutsideCells        = errors.New("position is outside every probe cell")
	ErrNoCells             = errors.New("no probe cells are defined")
	ErrBadSnapshot         = errors.New("invalid snapshot payload")
)

type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type Sample struct {
	CellID   string     `json:"cell_id"`
	SH       []float64  `json:"sh"`
	Weights  [4]float64 `json:"weights"`
	Fallback bool       `json:"fallback"`
	Degraded bool       `json:"degraded"`
}

type ProbeConfig struct {
	SHSize    int
	MaxProbes int
	MaxCells  int
}

type probeData struct {
	pos     Vec3
	sh      []float64
	invalid bool
}

type cellData struct {
	id     string
	probes [4]string
}

type LightProbeInterpolator struct {
	mu sync.RWMutex

	cfg     ProbeConfig
	probes  map[string]*probeData
	cells   map[string]*cellData
	order   []string
	cellIDs []string
}

func NewLightProbeInterpolator(cfg ProbeConfig) *LightProbeInterpolator {
	return &LightProbeInterpolator{
		cfg:    cfg,
		probes: make(map[string]*probeData),
		cells:  make(map[string]*cellData),
	}
}

func (l *LightProbeInterpolator) AddProbe(id string, pos Vec3, sh []float64) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.initLocked()
	if strings.TrimSpace(id) == "" {
		return ErrBlankProbeID
	}
	if !finiteVec(pos) {
		return ErrInvalidPosition
	}
	if len(sh) != l.cfg.SHSize {
		return ErrInvalidSH
	}
	if _, ok := l.probes[id]; ok {
		return ErrDuplicateProbe
	}
	if len(l.probes) >= l.cfg.MaxProbes {
		return ErrProbeLimit
	}

	l.probes[id] = &probeData{
		pos: pos,
		sh:  append([]float64(nil), sh...),
	}
	l.rebuildProbeOrderLocked()
	return nil
}

func (l *LightProbeInterpolator) RemoveProbe(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.initLocked()
	if _, ok := l.probes[id]; !ok {
		return ErrUnknownProbe
	}
	delete(l.probes, id)

	for cellID, cell := range l.cells {
		for _, member := range cell.probes {
			if member == id {
				delete(l.cells, cellID)
				break
			}
		}
	}
	l.rebuildProbeOrderLocked()
	l.rebuildCellOrderLocked()
	return nil
}

func (l *LightProbeInterpolator) SetCell(cellID string, probes [4]string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.initLocked()
	if strings.TrimSpace(cellID) == "" {
		return ErrBlankCellID
	}

	var seen [4]bool
	for i, id := range probes {
		for j := 0; j < i; j++ {
			if id == probes[j] {
				seen[i] = true
				break
			}
		}
		if seen[i] {
			return ErrDuplicateCellMember
		}
		if _, ok := l.probes[id]; !ok {
			return ErrUnknownProbe
		}
	}

	if _, exists := l.cells[cellID]; !exists && len(l.cells) >= l.cfg.MaxCells {
		return ErrCellLimit
	}
	if !validTetra(l.probePositionsLocked(probes)) {
		return ErrDegenerateCell
	}

	l.cells[cellID] = &cellData{id: cellID, probes: probes}
	l.rebuildCellOrderLocked()
	return nil
}

func (l *LightProbeInterpolator) CellAt(pos Vec3) (string, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !finiteVec(pos) {
		return "", ErrOutsideCells
	}
	cell, _, ok := l.hitCellLocked(pos)
	if !ok {
		return "", ErrOutsideCells
	}
	return cell.id, nil
}

func (l *LightProbeInterpolator) Sample(pos Vec3) (Sample, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !finiteVec(pos) {
		return Sample{}, ErrOutsideCells
	}

	cell, raw, ok := l.hitCellLocked(pos)
	if ok {
		weights, effective, degraded := l.effectiveWeightsLocked(cell, raw, pos)
		if effective {
			sh := make([]float64, l.cfg.SHSize)
			for i, id := range cell.probes {
				if weights[i] == 0 {
					continue
				}
				probe := l.probes[id]
				if probe == nil || probe.invalid {
					continue
				}
				for k := range sh {
					sh[k] += weights[i] * probe.sh[k]
				}
			}
			return Sample{
				CellID:   cell.id,
				SH:       sh,
				Weights:  weights,
				Degraded: degraded,
			}, nil
		}

		probe, found := l.nearestValidProbeLocked(pos)
		if !found {
			return Sample{}, ErrOutsideCells
		}
		return Sample{
			SH:       append([]float64(nil), probe.sh...),
			Fallback: true,
			Degraded: true,
		}, nil
	}

	probe, found := l.nearestValidProbeLocked(pos)
	if !found {
		return Sample{}, ErrOutsideCells
	}
	return Sample{
		SH:       append([]float64(nil), probe.sh...),
		Fallback: true,
	}, nil
}

func (l *LightProbeInterpolator) Weights(pos Vec3) ([4]float64, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !finiteVec(pos) {
		return [4]float64{}, ErrOutsideCells
	}
	cell, raw, ok := l.hitCellLocked(pos)
	if !ok {
		return [4]float64{}, ErrOutsideCells
	}
	weights, effective, _ := l.effectiveWeightsLocked(cell, raw, pos)
	if !effective {
		return [4]float64{}, ErrOutsideCells
	}
	return weights, nil
}

func (l *LightProbeInterpolator) MarkInvalid(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	probe, ok := l.probes[id]
	if !ok {
		return ErrUnknownProbe
	}
	probe.invalid = true
	return nil
}

func (l *LightProbeInterpolator) ClearInvalid(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.initLocked()
	probe, ok := l.probes[id]
	if !ok {
		return ErrUnknownProbe
	}
	probe.invalid = false
	return nil
}

func (l *LightProbeInterpolator) IsInvalid(id string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()

	probe, ok := l.probes[id]
	return ok && probe.invalid
}

func (l *LightProbeInterpolator) Rebuild() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.initLocked()
	if len(l.cells) == 0 {
		return ErrNoCells
	}
	l.rebuildProbeOrderLocked()
	l.rebuildCellOrderLocked()
	return nil
}

func (l *LightProbeInterpolator) ProbeCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return len(l.probes)
}

func (l *LightProbeInterpolator) CellCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return len(l.cells)
}

func (l *LightProbeInterpolator) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	payload := snapshotPayload{
		Version:    snapshotVersion,
		Config:     l.cfg,
		Probes:     make([]snapshotProbe, 0, len(l.probes)),
		Cells:      make([]snapshotCell, 0, len(l.cells)),
		ProbeOrder: append([]string(nil), l.order...),
		CellOrder:  append([]string(nil), l.cellIDs...),
	}

	for _, id := range l.order {
		probe := l.probes[id]
		if probe == nil {
			continue
		}
		bits := make([]uint64, len(probe.sh))
		for i, value := range probe.sh {
			bits[i] = math.Float64bits(value)
		}
		payload.Probes = append(payload.Probes, snapshotProbe{
			ID:       id,
			Position: probe.pos,
			SHBits:   bits,
			Invalid:  probe.invalid,
		})
	}
	for _, id := range l.cellIDs {
		cell := l.cells[id]
		if cell == nil {
			continue
		}
		payload.Cells = append(payload.Cells, snapshotCell{
			ID:     cell.id,
			Probes: cell.probes,
		})
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *LightProbeInterpolator) Restore(data []byte) error {
	payload, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	restored, err := restoredState(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = restored.cfg
	l.probes = restored.probes
	l.cells = restored.cells
	l.order = restored.order
	l.cellIDs = restored.cellIDs
	return nil
}

const snapshotVersion = 1

type snapshotPayload struct {
	Version    int             `json:"version"`
	Config     ProbeConfig     `json:"config"`
	Probes     []snapshotProbe `json:"probes"`
	Cells      []snapshotCell  `json:"cells"`
	ProbeOrder []string        `json:"probe_order"`
	CellOrder  []string        `json:"cell_order"`
}

type snapshotProbe struct {
	ID       string   `json:"id"`
	Position Vec3     `json:"position"`
	SHBits   []uint64 `json:"sh_bits"`
	Invalid  bool     `json:"invalid,omitempty"`
}

type snapshotCell struct {
	ID     string    `json:"id"`
	Probes [4]string `json:"probes"`
}

func decodeSnapshot(data []byte) (snapshotPayload, error) {
	var payload snapshotPayload
	if len(data) == 0 {
		return payload, ErrBadSnapshot
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return snapshotPayload{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return snapshotPayload{}, ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return snapshotPayload{}, ErrBadSnapshot
	}
	return payload, nil
}

func restoredState(payload snapshotPayload) (*LightProbeInterpolator, error) {
	cfg := payload.Config
	if cfg.SHSize < 0 || cfg.MaxProbes < 0 || cfg.MaxCells < 0 {
		return nil, ErrBadSnapshot
	}
	if len(payload.Probes) > cfg.MaxProbes || len(payload.Cells) > cfg.MaxCells {
		return nil, ErrBadSnapshot
	}

	state := &LightProbeInterpolator{
		cfg:    cfg,
		probes: make(map[string]*probeData, len(payload.Probes)),
		cells:  make(map[string]*cellData, len(payload.Cells)),
	}
	for _, saved := range payload.Probes {
		if strings.TrimSpace(saved.ID) == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.probes[saved.ID]; exists {
			return nil, ErrBadSnapshot
		}
		if !finiteVec(saved.Position) || len(saved.SHBits) != cfg.SHSize {
			return nil, ErrBadSnapshot
		}
		sh := make([]float64, len(saved.SHBits))
		for i, bits := range saved.SHBits {
			sh[i] = math.Float64frombits(bits)
		}
		state.probes[saved.ID] = &probeData{
			pos:     saved.Position,
			sh:      sh,
			invalid: saved.Invalid,
		}
	}

	for _, saved := range payload.Cells {
		if strings.TrimSpace(saved.ID) == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.cells[saved.ID]; exists {
			return nil, ErrBadSnapshot
		}
		if !validCellMembers(state.probes, saved.Probes) {
			return nil, ErrBadSnapshot
		}
		state.cells[saved.ID] = &cellData{id: saved.ID, probes: saved.Probes}
	}

	if !validIndex(payload.ProbeOrder, state.probes) || !validIndex(payload.CellOrder, state.cells) {
		return nil, ErrBadSnapshot
	}
	state.rebuildProbeOrderLocked()
	state.rebuildCellOrderLocked()
	return state, nil
}

func validIndex[T any](order []string, values map[string]T) bool {
	if len(order) != len(values) {
		return false
	}
	seen := make(map[string]struct{}, len(order))
	for _, id := range order {
		if _, exists := values[id]; !exists {
			return false
		}
		if _, exists := seen[id]; exists {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func validCellMembers(probes map[string]*probeData, members [4]string) bool {
	for i, id := range members {
		for j := 0; j < i; j++ {
			if id == members[j] {
				return false
			}
		}
		if _, exists := probes[id]; !exists {
			return false
		}
	}
	var positions [4]Vec3
	for i, id := range members {
		positions[i] = probes[id].pos
	}
	return validTetra(positions)
}

func (l *LightProbeInterpolator) initLocked() {
	if l.probes == nil {
		l.probes = make(map[string]*probeData)
	}
	if l.cells == nil {
		l.cells = make(map[string]*cellData)
	}
}

func (l *LightProbeInterpolator) rebuildProbeOrderLocked() {
	l.order = l.order[:0]
	for id := range l.probes {
		l.order = append(l.order, id)
	}
	sort.Strings(l.order)
}

func (l *LightProbeInterpolator) rebuildCellOrderLocked() {
	l.cellIDs = l.cellIDs[:0]
	for id := range l.cells {
		l.cellIDs = append(l.cellIDs, id)
	}
	sort.Strings(l.cellIDs)
}

func (l *LightProbeInterpolator) probePositionsLocked(ids [4]string) [4]Vec3 {
	var positions [4]Vec3
	for i, id := range ids {
		if probe := l.probes[id]; probe != nil {
			positions[i] = probe.pos
		}
	}
	return positions
}

func (l *LightProbeInterpolator) hitCellLocked(pos Vec3) (*cellData, [4]float64, bool) {
	for _, id := range l.cellIDs {
		cell := l.cells[id]
		if cell == nil {
			continue
		}
		positions := l.probePositionsLocked(cell.probes)
		raw, inside := barycentric(pos, positions)
		if !inside {
			continue
		}
		weights, ok := normalizeInsideWeights(raw)
		if !ok {
			continue
		}
		return cell, weights, true
	}
	return nil, [4]float64{}, false
}

func (l *LightProbeInterpolator) effectiveWeightsLocked(cell *cellData, raw [4]float64, pos Vec3) ([4]float64, bool, bool) {
	var weights [4]float64
	degraded := false
	validSum := 0.0
	for i, id := range cell.probes {
		probe := l.probes[id]
		if probe == nil || probe.invalid {
			degraded = true
			continue
		}
		weights[i] = raw[i]
		validSum += raw[i]
	}
	if !degraded {
		return raw, true, false
	}
	if validSum > 1e-15 && !math.IsInf(validSum, 0) && !math.IsNaN(validSum) {
		for i := range weights {
			weights[i] /= validSum
		}
		return weights, true, true
	}

	best := -1
	bestID := ""
	bestDist := math.Inf(1)
	for i, id := range cell.probes {
		probe := l.probes[id]
		if probe == nil || probe.invalid {
			continue
		}
		distance := distanceSquared(pos, probe.pos)
		if best < 0 || distance < bestDist || (distance == bestDist && id < bestID) {
			best = i
			bestID = id
			bestDist = distance
		}
	}
	if best >= 0 {
		weights = [4]float64{}
		weights[best] = 1
		return weights, true, true
	}
	return [4]float64{}, false, true
}

func (l *LightProbeInterpolator) nearestValidProbeLocked(pos Vec3) (*probeData, bool) {
	var best *probeData
	bestID := ""
	bestDist := math.Inf(1)
	for _, id := range l.order {
		probe := l.probes[id]
		if probe == nil || probe.invalid {
			continue
		}
		distance := distanceSquared(pos, probe.pos)
		if best == nil || distance < bestDist || (distance == bestDist && id < bestID) {
			best = probe
			bestID = id
			bestDist = distance
		}
	}
	return best, best != nil
}

func barycentric(pos Vec3, positions [4]Vec3) ([4]float64, bool) {
	v1 := subVec(positions[1], positions[0])
	v2 := subVec(positions[2], positions[0])
	v3 := subVec(positions[3], positions[0])
	det := dotVec(v1, crossVec(v2, v3))
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return [4]float64{}, false
	}

	rhs := subVec(pos, positions[0])
	w1 := dotVec(rhs, crossVec(v2, v3)) / det
	w2 := dotVec(v1, crossVec(rhs, v3)) / det
	w3 := dotVec(v1, crossVec(v2, rhs)) / det
	w0 := 1 - w1 - w2 - w3
	weights := [4]float64{w0, w1, w2, w3}
	for _, weight := range weights {
		if math.IsNaN(weight) || math.IsInf(weight, 0) {
			return [4]float64{}, false
		}
	}
	return weights, true
}

func normalizeInsideWeights(weights [4]float64) ([4]float64, bool) {
	const tolerance = 1e-9
	sum := 0.0
	for i, weight := range weights {
		if weight < -tolerance {
			return [4]float64{}, false
		}
		if weight < 0 {
			weights[i] = 0
		}
		sum += weights[i]
	}
	if sum <= 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return [4]float64{}, false
	}
	for i := range weights {
		weights[i] /= sum
	}
	return weights, true
}

func validTetra(positions [4]Vec3) bool {
	scale := 0.0
	for i := 0; i < 4; i++ {
		difference := subVec(positions[i], positions[0])
		scale = math.Max(scale, math.Abs(difference.X))
		scale = math.Max(scale, math.Abs(difference.Y))
		scale = math.Max(scale, math.Abs(difference.Z))
	}
	if scale == 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return false
	}

	v1 := subVec(positions[1], positions[0])
	v2 := subVec(positions[2], positions[0])
	v3 := subVec(positions[3], positions[0])
	det := dotVec(v1, crossVec(v2, v3))
	if math.IsNaN(det) || math.IsInf(det, 0) {
		return false
	}
	limit := 1e-12 * scale * scale * scale
	return math.Abs(det) > limit
}

func finiteVec(v Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

func subVec(a, b Vec3) Vec3 {
	return Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z}
}

func crossVec(a, b Vec3) Vec3 {
	return Vec3{
		X: a.Y*b.Z - a.Z*b.Y,
		Y: a.Z*b.X - a.X*b.Z,
		Z: a.X*b.Y - a.Y*b.X,
	}
}

func dotVec(a, b Vec3) float64 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

func distanceSquared(a, b Vec3) float64 {
	dx := a.X - b.X
	dy := a.Y - b.Y
	dz := a.Z - b.Z
	return dx*dx + dy*dy + dz*dz
}
