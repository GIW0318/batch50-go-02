package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 移动状态。
const (
	MoveWalk    = "walk"
	MoveClimb   = "climb"
	MoveVehicle = "vehicle"
	MoveAir     = "air"
)

// 违规代码。
const (
	ViolationOverspeed = "overspeed"
	ViolationAirborne  = "airborne"
	ViolationBlocked   = "blocked"
)

var (
	ErrInvalidSample   = errors.New("invalid movement sample")
	ErrUnknownPlayer   = errors.New("unknown player")
	ErrBelowThreshold  = errors.New("score below isolation threshold")
	ErrAlreadyIsolated = errors.New("player already isolated")
	ErrIsolateLimit    = errors.New("isolate limit reached")
	ErrNotIsolated     = errors.New("player not isolated")
	ErrBadSnapshot     = errors.New("invalid audit snapshot")
)

type Sample struct {
	Player   string    `json:"player"`
	Seq      int64     `json:"seq"`
	At       time.Time `json:"at"`
	X        float64   `json:"x"`
	Y        float64   `json:"y"`
	Z        float64   `json:"z"`
	Grounded bool      `json:"grounded"`
	State    string    `json:"state"`
}

type AuditConfig struct {
	MaxSpeed            float64       `json:"max_speed"`
	MaxVerticalSpeed    float64       `json:"max_vertical_speed"`
	MaxSamplesPerPlayer int           `json:"max_samples_per_player"`
	MaxIsolated         int           `json:"max_isolated"`
	RollbackWindow      time.Duration `json:"rollback_window"`
	SpeedPoints         int           `json:"speed_points"`
	AirbornePoints      int           `json:"airborne_points"`
	BlockedPoints       int           `json:"blocked_points"`
	DecayInterval       time.Duration `json:"decay_interval"`
	DecayPoints         int           `json:"decay_points"`
	IsolateThreshold    int           `json:"isolate_threshold"`
	BlockedCells        []string      `json:"blocked_cells"`
}

type Violation struct {
	Player string    `json:"player"`
	Seq    int64     `json:"seq"`
	Code   string    `json:"code"`
	Points int       `json:"points"`
	At     time.Time `json:"at"`
}

type PlayerState struct {
	Player   string    `json:"player"`
	Score    int       `json:"score"`
	Isolated bool      `json:"isolated"`
	Samples  int       `json:"samples"`
	LastSeq  int64     `json:"last_seq"`
	LastAt   time.Time `json:"last_at"`
}

type playerRecord struct {
	player     string
	samples    []Sample
	score      int
	isolated   bool
	firstAt    time.Time
	lastAt     time.Time
	lastSeq    int64
	violations []Violation
	// decayed counts elapsed decay intervals, not points removed. Keeping the
	// interval count makes decay idempotent when the score is already zero.
	decayed int
	seen    map[int64]struct{}
}

type blockedCell struct {
	x float64
	y float64
}

type MovementIntegrityAuditor struct {
	mu      sync.Mutex
	cfg     AuditConfig
	now     time.Time
	players map[string]*playerRecord
	order   []string

	blockedKeys  map[string]struct{}
	blockedCells []blockedCell
}

func NewMovementIntegrityAuditor(cfg AuditConfig) *MovementIntegrityAuditor {
	cfg.BlockedCells = append([]string(nil), cfg.BlockedCells...)
	auditor := &MovementIntegrityAuditor{
		cfg:     cfg,
		players: make(map[string]*playerRecord),
	}
	auditor.buildBlockedCells()
	return auditor
}

func (a *MovementIntegrityAuditor) SetNow(now time.Time) {
	a.mu.Lock()
	a.now = now
	a.mu.Unlock()
}

func (a *MovementIntegrityAuditor) Ingest(sample Sample) error {
	sample.Player = strings.TrimSpace(sample.Player)
	if sample.Player == "" || sample.Seq <= 0 || sample.At.IsZero() {
		return ErrInvalidSample
	}
	if !finite(sample.X) || !finite(sample.Y) || !finite(sample.Z) {
		return ErrInvalidSample
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[sample.Player]
	if record == nil {
		record = &playerRecord{
			player: sample.Player,
			seen:   make(map[int64]struct{}),
		}
		a.players[sample.Player] = record
		a.order = append(a.order, sample.Player)
	}

	if _, duplicate := record.seen[sample.Seq]; duplicate {
		return nil
	}
	record.seen[sample.Seq] = struct{}{}

	if record.firstAt.IsZero() || sample.At.Before(record.firstAt) {
		record.firstAt = sample.At
	}

	index := sort.Search(len(record.samples), func(i int) bool {
		return compareSamples(sample, record.samples[i]) < 0
	})
	record.samples = append(record.samples, Sample{})
	copy(record.samples[index+1:], record.samples[index:])
	record.samples[index] = sample

	if limit := a.sampleLimit(); len(record.samples) > limit {
		record.samples = append([]Sample(nil), record.samples[len(record.samples)-limit:]...)
	}

	// Re-evaluate the inserted sample and the sample it now precedes. This is
	// enough for an ordered insertion: all other adjacent pairs are unchanged.
	if inserted := indexOfSeq(record.samples, sample.Seq); inserted >= 0 {
		a.evaluateLocked(record, inserted)
		if inserted+1 < len(record.samples) {
			a.evaluateLocked(record, inserted+1)
		}
	}

	a.refreshLastLocked(record)
	return nil
}

func (a *MovementIntegrityAuditor) Score(player string) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil {
		return 0
	}
	return record.score
}

func (a *MovementIntegrityAuditor) State(player string) (PlayerState, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil {
		return PlayerState{}, false
	}
	return PlayerState{
		Player:   record.player,
		Score:    record.score,
		Isolated: record.isolated,
		Samples:  len(record.samples),
		LastSeq:  record.lastSeq,
		LastAt:   record.lastAt,
	}, true
}

func (a *MovementIntegrityAuditor) Violations(player string) []Violation {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil {
		return nil
	}
	violations := append([]Violation(nil), record.violations...)
	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].Seq != violations[j].Seq {
			return violations[i].Seq < violations[j].Seq
		}
		if !violations[i].At.Equal(violations[j].At) {
			return violations[i].At.Before(violations[j].At)
		}
		return violations[i].Code < violations[j].Code
	})
	return violations
}

func (a *MovementIntegrityAuditor) Window(player string, from, to time.Time) []Sample {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil || from.After(to) {
		return nil
	}

	samples := make([]Sample, 0, len(record.samples))
	for _, sample := range record.samples {
		if !sample.At.Before(from) && !sample.At.After(to) {
			samples = append(samples, sample)
		}
	}
	sort.SliceStable(samples, func(i, j int) bool {
		return compareSamples(samples[i], samples[j]) < 0
	})
	if len(samples) == 0 {
		return nil
	}
	return samples
}

func (a *MovementIntegrityAuditor) Isolate(player string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil {
		return ErrUnknownPlayer
	}
	if record.isolated {
		return ErrAlreadyIsolated
	}
	if record.score < a.cfg.IsolateThreshold {
		return ErrBelowThreshold
	}
	if a.isolatedCountLocked() >= a.cfg.MaxIsolated {
		return ErrIsolateLimit
	}

	record.isolated = true
	return nil
}

func (a *MovementIntegrityAuditor) Release(player string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	record := a.players[player]
	if record == nil {
		return ErrUnknownPlayer
	}
	if !record.isolated {
		return ErrNotIsolated
	}

	record.isolated = false
	record.score = 0
	record.decayed = 0
	record.firstAt = time.Time{}
	return nil
}

func (a *MovementIntegrityAuditor) Decay(now time.Time) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	if now.IsZero() {
		now = a.now
	} else {
		a.now = now
	}
	if now.IsZero() || a.cfg.DecayInterval <= 0 || a.cfg.DecayPoints <= 0 {
		return 0
	}

	total := 0
	for _, record := range a.players {
		if record.isolated || record.firstAt.IsZero() || now.Before(record.firstAt) {
			continue
		}

		elapsedSteps := int64(now.Sub(record.firstAt) / a.cfg.DecayInterval)
		if elapsedSteps <= int64(record.decayed) {
			continue
		}
		newSteps := elapsedSteps - int64(record.decayed)
		record.decayed = int(elapsedSteps)

		deduct := newSteps * int64(a.cfg.DecayPoints)
		if deduct <= 0 {
			continue
		}
		actual := deduct
		if actual > int64(record.score) {
			actual = int64(record.score)
		}
		if actual <= 0 {
			continue
		}
		record.score -= int(actual)
		total += int(actual)
	}
	return total
}

type snapshotPlayer struct {
	Player     string      `json:"player"`
	Samples    []Sample    `json:"samples"`
	Score      int         `json:"score"`
	Isolated   bool        `json:"isolated"`
	FirstAt    time.Time   `json:"first_at"`
	LastAt     time.Time   `json:"last_at"`
	LastSeq    int64       `json:"last_seq"`
	Violations []Violation `json:"violations"`
	Decayed    int         `json:"decayed"`
	Seen       []int64     `json:"seen"`
}

type snapshotEnvelope struct {
	Version int              `json:"version"`
	Config  *AuditConfig     `json:"config"`
	Now     time.Time        `json:"now"`
	Players []snapshotPlayer `json:"players"`
}

const snapshotVersion = 1

func (a *MovementIntegrityAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	envelope := snapshotEnvelope{
		Version: snapshotVersion,
		Config:  cloneConfig(a.cfg),
		Now:     a.now,
		Players: make([]snapshotPlayer, 0, len(a.order)),
	}
	for _, player := range a.order {
		record := a.players[player]
		if record == nil {
			continue
		}
		seen := make([]int64, 0, len(record.seen))
		for seq := range record.seen {
			seen = append(seen, seq)
		}
		sort.Slice(seen, func(i, j int) bool { return seen[i] < seen[j] })
		envelope.Players = append(envelope.Players, snapshotPlayer{
			Player:     record.player,
			Samples:    append([]Sample(nil), record.samples...),
			Score:      record.score,
			Isolated:   record.isolated,
			FirstAt:    record.firstAt,
			LastAt:     record.lastAt,
			LastSeq:    record.lastSeq,
			Violations: append([]Violation(nil), record.violations...),
			Decayed:    record.decayed,
			Seen:       seen,
		})
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func (a *MovementIntegrityAuditor) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || envelope.Config == nil {
		return ErrBadSnapshot
	}

	cfg := cloneConfig(*envelope.Config)
	if cfg.MaxIsolated < 0 {
		return ErrBadSnapshot
	}
	restored := &MovementIntegrityAuditor{
		cfg:     cfg,
		now:     envelope.Now,
		players: make(map[string]*playerRecord),
	}
	restored.buildBlockedCells()

	sampleLimit := restored.sampleLimit()
	isolatedCount := 0
	for _, snapshotRecord := range envelope.Players {
		player := strings.TrimSpace(snapshotRecord.Player)
		if player == "" || player != snapshotRecord.Player {
			return ErrBadSnapshot
		}
		if _, duplicate := restored.players[player]; duplicate {
			return ErrBadSnapshot
		}
		if snapshotRecord.Score < 0 || snapshotRecord.Decayed < 0 {
			return ErrBadSnapshot
		}

		record := &playerRecord{
			player:     player,
			score:      snapshotRecord.Score,
			isolated:   snapshotRecord.Isolated,
			firstAt:    snapshotRecord.FirstAt,
			lastAt:     snapshotRecord.LastAt,
			lastSeq:    snapshotRecord.LastSeq,
			violations: append([]Violation(nil), snapshotRecord.Violations...),
			decayed:    snapshotRecord.Decayed,
			seen:       make(map[int64]struct{}),
		}

		for _, sample := range snapshotRecord.Samples {
			sample.Player = strings.TrimSpace(sample.Player)
			if sample.Player != player || sample.Seq <= 0 || sample.At.IsZero() ||
				!finite(sample.X) || !finite(sample.Y) || !finite(sample.Z) {
				return ErrBadSnapshot
			}
			if _, duplicate := record.seen[sample.Seq]; duplicate {
				return ErrBadSnapshot
			}
			record.seen[sample.Seq] = struct{}{}
			record.samples = append(record.samples, sample)
		}
		sort.Slice(record.samples, func(i, j int) bool {
			return compareSamples(record.samples[i], record.samples[j]) < 0
		})
		if len(record.samples) > sampleLimit {
			record.samples = append([]Sample(nil), record.samples[len(record.samples)-sampleLimit:]...)
		}

		for _, seq := range snapshotRecord.Seen {
			if seq <= 0 {
				return ErrBadSnapshot
			}
			record.seen[seq] = struct{}{}
		}
		for _, sample := range record.samples {
			record.seen[sample.Seq] = struct{}{}
		}

		for i := range record.violations {
			violation := &record.violations[i]
			if violation.Player != player || violation.Seq <= 0 || violation.At.IsZero() ||
				!validViolationCode(violation.Code) {
				return ErrBadSnapshot
			}
		}
		sort.SliceStable(record.violations, func(i, j int) bool {
			if record.violations[i].Seq != record.violations[j].Seq {
				return record.violations[i].Seq < record.violations[j].Seq
			}
			return record.violations[i].Code < record.violations[j].Code
		})

		if record.firstAt.IsZero() && len(record.samples) > 0 {
			record.firstAt = record.samples[0].At
		}
		refreshLast(record)
		if record.isolated {
			isolatedCount++
		}
		restored.players[player] = record
		restored.order = append(restored.order, player)
	}

	if isolatedCount > cfg.MaxIsolated {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	a.cfg = restored.cfg
	a.now = restored.now
	a.players = restored.players
	a.order = restored.order
	a.blockedKeys = restored.blockedKeys
	a.blockedCells = restored.blockedCells
	a.mu.Unlock()
	return nil
}

func (a *MovementIntegrityAuditor) evaluateLocked(record *playerRecord, index int) {
	if index < 0 || index >= len(record.samples) {
		return
	}
	target := record.samples[index]
	oldPoints := removeViolationsForSeq(record, target.Seq)
	desired := a.violationsForSample(record, index)
	record.violations = append(record.violations, desired...)

	if record.isolated {
		return
	}
	newPoints := 0
	for _, violation := range desired {
		newPoints += violation.Points
	}
	record.score += newPoints - oldPoints
	if record.score < 0 {
		record.score = 0
	}
}

func (a *MovementIntegrityAuditor) violationsForSample(record *playerRecord, index int) []Violation {
	target := record.samples[index]
	var violations []Violation

	var previous *Sample
	if index > 0 {
		previous = &record.samples[index-1]
	}

	if previous != nil {
		delta := target.At.Sub(previous.At)
		if delta > 0 {
			seconds := delta.Seconds()
			horizontalDistance := math.Hypot(target.X-previous.X, target.Y-previous.Y)
			coarseOnly := a.cfg.RollbackWindow > 0 && delta > a.cfg.RollbackWindow

			if horizontalDistance > a.cfg.MaxSpeed*seconds {
				violations = append(violations, a.violation(target, ViolationOverspeed, a.cfg.SpeedPoints))
			}
			if !coarseOnly && math.Abs(target.Z-previous.Z) > a.verticalLimit(target.State)*seconds {
				violations = append(violations, a.violation(target, ViolationOverspeed, a.cfg.SpeedPoints))
			}
		}
	}

	if !target.Grounded && !supportedState(target.State) {
		violations = append(violations, a.violation(target, ViolationAirborne, a.cfg.AirbornePoints))
	}

	if a.crossesBlockedCell(previous, target) {
		violations = append(violations, a.violation(target, ViolationBlocked, a.cfg.BlockedPoints))
	}
	return violations
}

func (a *MovementIntegrityAuditor) violation(sample Sample, code string, points int) Violation {
	return Violation{
		Player: sample.Player,
		Seq:    sample.Seq,
		Code:   code,
		Points: points,
		At:     sample.At,
	}
}

func (a *MovementIntegrityAuditor) verticalLimit(state string) float64 {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case MoveClimb, MoveVehicle:
		limit := a.cfg.MaxSpeed
		if limit < a.cfg.MaxVerticalSpeed {
			limit = a.cfg.MaxVerticalSpeed
		}
		return limit
	default:
		return a.cfg.MaxVerticalSpeed
	}
}

func (a *MovementIntegrityAuditor) sampleLimit() int {
	if a.cfg.MaxSamplesPerPlayer < 1 {
		return 1
	}
	return a.cfg.MaxSamplesPerPlayer
}

func (a *MovementIntegrityAuditor) isolatedCountLocked() int {
	count := 0
	for _, record := range a.players {
		if record.isolated {
			count++
		}
	}
	return count
}

func (a *MovementIntegrityAuditor) refreshLastLocked(record *playerRecord) {
	refreshLast(record)
}

func refreshLast(record *playerRecord) {
	if len(record.samples) == 0 {
		record.lastAt = time.Time{}
		record.lastSeq = 0
		return
	}
	last := record.samples[len(record.samples)-1]
	record.lastAt = last.At
	record.lastSeq = last.Seq
}

func removeViolationsForSeq(record *playerRecord, seq int64) int {
	if len(record.violations) == 0 {
		return 0
	}
	points := 0
	kept := record.violations[:0]
	for _, violation := range record.violations {
		if violation.Seq == seq {
			points += violation.Points
			continue
		}
		kept = append(kept, violation)
	}
	record.violations = kept
	return points
}

func indexOfSeq(samples []Sample, seq int64) int {
	for i := range samples {
		if samples[i].Seq == seq {
			return i
		}
	}
	return -1
}

func compareSamples(left, right Sample) int {
	if left.At.Before(right.At) {
		return -1
	}
	if left.At.After(right.At) {
		return 1
	}
	switch {
	case left.Seq < right.Seq:
		return -1
	case left.Seq > right.Seq:
		return 1
	default:
		return 0
	}
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func supportedState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case MoveClimb, MoveVehicle:
		return true
	default:
		return false
	}
}

func validViolationCode(code string) bool {
	switch code {
	case ViolationOverspeed, ViolationAirborne, ViolationBlocked:
		return true
	default:
		return false
	}
}

func cloneConfig(cfg AuditConfig) *AuditConfig {
	cfg.BlockedCells = append([]string(nil), cfg.BlockedCells...)
	return &cfg
}

func (a *MovementIntegrityAuditor) buildBlockedCells() {
	a.blockedKeys = make(map[string]struct{})
	a.blockedCells = nil
	for _, cell := range a.cfg.BlockedCells {
		key := normalizeCell(cell)
		if key != "" {
			a.blockedKeys[key] = struct{}{}
		}
		if x, y, ok := parseBlockedCell(cell); ok {
			a.blockedCells = append(a.blockedCells, blockedCell{x: x, y: y})
		}
	}
}

func normalizeCell(cell string) string {
	cell = strings.TrimSpace(cell)
	cell = strings.Trim(cell, "()[]{}'\"")
	var builder strings.Builder
	for _, char := range cell {
		switch {
		case unicode.IsSpace(char):
			builder.WriteByte(',')
		case char == ':' || char == ';' || char == '/' || char == '|':
			builder.WriteByte(',')
		default:
			builder.WriteRune(char)
		}
	}
	key := builder.String()
	for strings.Contains(key, ",,") {
		key = strings.ReplaceAll(key, ",,", ",")
	}
	key = strings.Trim(key, ",")
	return key
}

func parseBlockedCell(cell string) (float64, float64, bool) {
	parts := strings.Split(normalizeCell(cell), ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	x, errX := strconv.ParseFloat(parts[0], 64)
	y, errY := strconv.ParseFloat(parts[1], 64)
	if errX != nil || errY != nil || !finite(x) || !finite(y) {
		return 0, 0, false
	}
	return x, y, true
}

func (a *MovementIntegrityAuditor) crossesBlockedCell(previous *Sample, target Sample) bool {
	if len(a.blockedKeys) == 0 && len(a.blockedCells) == 0 {
		return false
	}
	if a.isBlockedPosition(target.X, target.Y) {
		return true
	}
	if previous == nil {
		return false
	}

	x0, y0 := math.Floor(previous.X), math.Floor(previous.Y)
	x1, y1 := math.Floor(target.X), math.Floor(target.Y)
	steps := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0)))
	if steps == 0 || steps > 100000 {
		return false
	}
	for i := 1; i <= steps; i++ {
		fraction := float64(i) / float64(steps)
		x := previous.X + (target.X-previous.X)*fraction
		y := previous.Y + (target.Y-previous.Y)*fraction
		if a.isBlockedPosition(x, y) {
			return true
		}
	}
	return false
}

func (a *MovementIntegrityAuditor) isBlockedPosition(x, y float64) bool {
	for _, key := range sampleCellKeys(x, y) {
		if _, blocked := a.blockedKeys[key]; blocked {
			return true
		}
	}
	cellX, cellY := math.Floor(x), math.Floor(y)
	for _, cell := range a.blockedCells {
		if (x == cell.x && y == cell.y) ||
			(cellX == math.Floor(cell.x) && cellY == math.Floor(cell.y)) {
			return true
		}
	}
	return false
}

func sampleCellKeys(x, y float64) []string {
	exactX := strconv.FormatFloat(x, 'f', -1, 64)
	exactY := strconv.FormatFloat(y, 'f', -1, 64)
	floorX := strconv.FormatFloat(math.Floor(x), 'f', -1, 64)
	floorY := strconv.FormatFloat(math.Floor(y), 'f', -1, 64)
	return []string{
		exactX + "," + exactY,
		floorX + "," + floorY,
	}
}
