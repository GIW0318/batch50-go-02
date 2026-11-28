package task

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"sort"
	"strings"
	"sync"
)

const (
	EncodingPlain      = "plain"
	EncodingDictionary = "dictionary"
	EncodingRLE        = "rle"
	EncodingDelta      = "delta"
	EncodingBitPack    = "bitpack"
)

var (
	ErrEmptyColumn     = errors.New("column name is required")
	ErrNoRows          = errors.New("column has no rows")
	ErrInvalidBudget   = errors.New("budget must be positive")
	ErrBlockTooLarge   = errors.New("block has too many columns")
	ErrUnknownEncoding = errors.New("unknown encoding")
	ErrBudgetTooSmall  = errors.New("budget cannot hold the block")
	ErrBadSnapshot     = errors.New("invalid planner snapshot")
)

type Column struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
	Nulls  int      `json:"nulls"`
}

type ColumnStats struct {
	Name      string `json:"name"`
	Rows      int    `json:"rows"`
	Distinct  int    `json:"distinct"`
	Runs      int    `json:"runs"`
	MaxRun    int    `json:"max_run"`
	SumLen    int    `json:"sum_len"`
	Nulls     int    `json:"nulls"`
	MinWidth  int    `json:"min_width"`
	Numeric   bool   `json:"numeric"`
	NullRatio int    `json:"null_ratio"`
}

type EncodingChoice struct {
	Column   string `json:"column"`
	Encoding string `json:"encoding"`
	Bytes    int    `json:"bytes"`
}

type BlockPlan struct {
	Columns    []EncodingChoice `json:"columns"`
	TotalBytes int              `json:"total_bytes"`
	Budget     int              `json:"budget"`
	Fallbacks  int              `json:"fallbacks"`
}

type PlanLimits struct {
	MaxColumns int `json:"max_columns"`
}

type ColumnEncodingPlanner struct {
	mu        sync.RWMutex
	limits    PlanLimits
	stats     map[string]ColumnStats
	lastPlan  *BlockPlan
	planCount int
}

const (
	encodingHeaderBytes = 4
	emptyColumnRLEBytes = 3
	snapshotVersion     = 1
)

func NewColumnEncodingPlanner(limits PlanLimits) *ColumnEncodingPlanner {
	return &ColumnEncodingPlanner{
		limits: limits,
		stats:  make(map[string]ColumnStats),
	}
}

func (p *ColumnEncodingPlanner) Analyze(col Column) (ColumnStats, error) {
	stats, err := analyzeColumn(col)
	if err != nil {
		return ColumnStats{}, err
	}

	p.mu.Lock()
	if p.stats == nil {
		p.stats = make(map[string]ColumnStats)
	}
	p.stats[stats.Name] = stats
	p.mu.Unlock()
	return stats, nil
}

func (p *ColumnEncodingPlanner) ChooseEncoding(stats ColumnStats) (string, error) {
	if stats.Rows <= 0 {
		return "", ErrNoRows
	}
	if isAllNull(stats) {
		return EncodingRLE, nil
	}

	candidates := []string{
		EncodingRLE,
		EncodingBitPack,
		EncodingDelta,
		EncodingDictionary,
		EncodingPlain,
	}

	bestEncoding := ""
	bestBytes := 0
	for _, encoding := range candidates {
		estimate, err := estimateBytes(encoding, stats)
		if err != nil {
			if errors.Is(err, ErrUnknownEncoding) && encoding == EncodingDelta {
				continue
			}
			return "", err
		}
		if bestEncoding == "" || estimate < bestBytes {
			bestEncoding = encoding
			bestBytes = estimate
		}
	}
	if bestEncoding == "" {
		return "", ErrUnknownEncoding
	}
	return bestEncoding, nil
}

func (p *ColumnEncodingPlanner) EstimateBytes(encoding string, stats ColumnStats) (int, error) {
	return estimateBytes(encoding, stats)
}

func (p *ColumnEncodingPlanner) Plan(columns []Column, budget int) (BlockPlan, error) {
	if budget <= 0 {
		return BlockPlan{}, ErrInvalidBudget
	}

	p.mu.RLock()
	maxColumns := p.limits.MaxColumns
	p.mu.RUnlock()
	if len(columns) > maxColumns {
		return BlockPlan{}, ErrBlockTooLarge
	}

	stats := make([]ColumnStats, len(columns))
	choices := make([]EncodingChoice, len(columns))
	plainEstimates := make([]int, len(columns))
	for i, col := range columns {
		colStats, err := analyzeColumn(col)
		if err != nil {
			return BlockPlan{}, err
		}
		stats[i] = colStats

		encoding, err := p.ChooseEncoding(colStats)
		if err != nil {
			return BlockPlan{}, err
		}
		estimate, err := estimateBytes(encoding, colStats)
		if err != nil {
			return BlockPlan{}, err
		}
		plainEstimate, err := estimateBytes(EncodingPlain, colStats)
		if err != nil {
			return BlockPlan{}, err
		}
		choices[i] = EncodingChoice{
			Column:   colStats.Name,
			Encoding: encoding,
			Bytes:    estimate,
		}
		plainEstimates[i] = plainEstimate
	}

	plan, err := fitPlan(choices, plainEstimates, budget)
	if err != nil {
		return BlockPlan{}, err
	}

	p.mu.Lock()
	if p.stats == nil {
		p.stats = make(map[string]ColumnStats)
	}
	for _, colStats := range stats {
		p.stats[colStats.Name] = colStats
	}
	planned := clonePlan(plan)
	p.lastPlan = &planned
	p.planCount++
	p.mu.Unlock()

	return plan, nil
}

func (p *ColumnEncodingPlanner) ColumnChoice(plan BlockPlan, name string) (EncodingChoice, bool) {
	for _, choice := range plan.Columns {
		if choice.Column == name {
			return choice, true
		}
	}
	return EncodingChoice{}, false
}

func (p *ColumnEncodingPlanner) Encodings() []string {
	return []string{
		EncodingPlain,
		EncodingDictionary,
		EncodingRLE,
		EncodingDelta,
		EncodingBitPack,
	}
}

func (p *ColumnEncodingPlanner) PlanCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.planCount
}

type snapshotEnvelope struct {
	Version  int    `json:"version"`
	Payload  []byte `json:"payload"`
	Checksum string `json:"checksum"`
}

type plannerSnapshot struct {
	Stats []ColumnStats `json:"stats"`
	Plan  *BlockPlan    `json:"plan,omitempty"`
}

func (p *ColumnEncodingPlanner) Snapshot() ([]byte, error) {
	p.mu.RLock()
	state := plannerSnapshot{
		Stats: make([]ColumnStats, 0, len(p.stats)),
		Plan:  clonePlanPtr(p.lastPlan),
	}
	for _, stats := range p.stats {
		state.Stats = append(state.Stats, stats)
	}
	p.mu.RUnlock()

	sort.Slice(state.Stats, func(i, j int) bool {
		return state.Stats[i].Name < state.Stats[j].Name
	})

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	checksum := snapshotChecksum(payload)
	envelope := snapshotEnvelope{
		Version:  snapshotVersion,
		Payload:  payload,
		Checksum: checksum,
	}
	return json.Marshal(envelope)
}

func (p *ColumnEncodingPlanner) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || envelope.Payload == nil {
		return ErrBadSnapshot
	}
	expected := snapshotChecksum(envelope.Payload)
	if len(expected) != len(envelope.Checksum) ||
		subtle.ConstantTimeCompare([]byte(expected), []byte(envelope.Checksum)) != 1 {
		return ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(envelope.Payload))
	decoder.DisallowUnknownFields()
	var state plannerSnapshot
	if err := decoder.Decode(&state); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return ErrBadSnapshot
	}
	if !validSnapshotState(state) {
		return ErrBadSnapshot
	}

	stats := make(map[string]ColumnStats, len(state.Stats))
	for _, colStats := range state.Stats {
		stats[colStats.Name] = colStats
	}

	p.mu.Lock()
	p.stats = stats
	p.lastPlan = clonePlanPtr(state.Plan)
	p.planCount = 0
	p.mu.Unlock()
	return nil
}

func (p *ColumnEncodingPlanner) Reset() error {
	p.mu.Lock()
	p.stats = make(map[string]ColumnStats)
	p.lastPlan = nil
	p.planCount = 0
	p.mu.Unlock()
	return nil
}

func analyzeColumn(col Column) (ColumnStats, error) {
	if col.Name == "" {
		return ColumnStats{}, ErrEmptyColumn
	}
	if len(col.Values) == 0 && col.Nulls == 0 {
		return ColumnStats{}, ErrNoRows
	}

	stats := ColumnStats{
		Name:  col.Name,
		Rows:  len(col.Values) + col.Nulls,
		Nulls: col.Nulls,
	}
	if stats.Rows > 0 {
		stats.NullRatio = saturatingMul(stats.Nulls, 100) / stats.Rows
	}

	seen := make(map[string]struct{}, len(col.Values))
	numeric := len(col.Values) > 0
	havePrevious := false
	previous := ""
	previousRun := ""
	currentRun := 0

	for i, value := range col.Values {
		seen[value] = struct{}{}
		stats.SumLen = saturatingAdd(stats.SumLen, len(value))
		if i == 0 || len(value) < stats.MinWidth {
			stats.MinWidth = len(value)
		}

		if i == 0 || value != previousRun {
			stats.Runs++
			currentRun = 1
		} else {
			currentRun++
		}
		if currentRun > stats.MaxRun {
			stats.MaxRun = currentRun
		}
		previousRun = value

		if numeric {
			if !isNonNegativeDecimal(value) {
				numeric = false
			} else if havePrevious && compareDecimal(value, previous) < 0 {
				numeric = false
			} else {
				previous = value
				havePrevious = true
			}
		}
	}

	stats.Distinct = len(seen)
	stats.Numeric = numeric
	return stats, nil
}

func isNonNegativeDecimal(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func compareDecimal(left, right string) int {
	left = strings.TrimLeft(left, "0")
	right = strings.TrimLeft(right, "0")
	if left == "" {
		left = "0"
	}
	if right == "" {
		right = "0"
	}
	if len(left) < len(right) {
		return -1
	}
	if len(left) > len(right) {
		return 1
	}
	return strings.Compare(left, right)
}

func estimateBytes(encoding string, stats ColumnStats) (int, error) {
	switch encoding {
	case EncodingPlain:
		return saturatingAdd(stats.SumLen, stats.Rows), nil
	case EncodingRLE:
		if isAllNull(stats) {
			return emptyColumnRLEBytes, nil
		}
		bytes := saturatingMul(stats.Runs, 3)
		bytes = saturatingAdd(bytes, saturatingMul(stats.Distinct, 2))
		return saturatingAdd(bytes, stats.Nulls), nil
	case EncodingDictionary:
		width := saturatingAdd(stats.MinWidth, 2)
		bytes := saturatingMul(stats.Distinct, width)
		bytes = saturatingAdd(bytes, stats.Rows)
		return saturatingAdd(bytes, stats.Nulls), nil
	case EncodingDelta:
		if !stats.Numeric {
			return 0, ErrUnknownEncoding
		}
		width := saturatingAdd(stats.MinWidth, 1)
		return saturatingMul(stats.Rows, width), nil
	case EncodingBitPack:
		bytes := saturatingMul(stats.Rows, bitPackWidthBytes(stats.Distinct))
		return saturatingAdd(bytes, saturatingMul(stats.Distinct, 2)), nil
	default:
		return 0, ErrUnknownEncoding
	}
}

func fitPlan(choices []EncodingChoice, plainEstimates []int, budget int) (BlockPlan, error) {
	plan := BlockPlan{
		Columns: append([]EncodingChoice(nil), choices...),
		Budget:  budget,
	}
	plan.TotalBytes = choicesTotal(plan.Columns)
	if plan.TotalBytes <= budget {
		return plan, nil
	}

	for i := len(plan.Columns) - 1; i >= 0; i-- {
		if plan.TotalBytes <= budget {
			break
		}
		if plan.Columns[i].Encoding == EncodingPlain {
			continue
		}
		plan.Columns[i].Encoding = EncodingPlain
		plan.Columns[i].Bytes = plainEstimates[i]
		plan.Fallbacks++
		plan.TotalBytes = choicesTotal(plan.Columns)
	}

	if plan.TotalBytes > budget {
		return BlockPlan{}, ErrBudgetTooSmall
	}
	return plan, nil
}

func choicesTotal(choices []EncodingChoice) int {
	total := 0
	for _, choice := range choices {
		bytes := choice.Bytes
		if choice.Encoding != EncodingPlain {
			bytes = saturatingAdd(bytes, encodingHeaderBytes)
		}
		total = saturatingAdd(total, bytes)
	}
	return total
}

func bitPackWidthBytes(distinct int) int {
	if distinct <= 1 {
		return 1
	}
	widthBits := bits.Len(uint(distinct - 1))
	width := (widthBits + 7) / 8
	if width < 1 {
		return 1
	}
	return width
}

func isAllNull(stats ColumnStats) bool {
	return stats.Rows > 0 && stats.Nulls >= stats.Rows
}

func validSnapshotState(state plannerSnapshot) bool {
	seen := make(map[string]struct{}, len(state.Stats))
	for _, stats := range state.Stats {
		if stats.Name == "" || stats.Rows <= 0 {
			return false
		}
		if stats.Distinct < 0 || stats.Runs < 0 || stats.MaxRun < 0 ||
			stats.SumLen < 0 || stats.Nulls < 0 || stats.MinWidth < 0 ||
			stats.NullRatio < 0 || stats.NullRatio > 100 {
			return false
		}
		if _, exists := seen[stats.Name]; exists {
			return false
		}
		seen[stats.Name] = struct{}{}
	}
	if state.Plan != nil {
		if state.Plan.Budget <= 0 || state.Plan.TotalBytes < 0 ||
			state.Plan.TotalBytes > state.Plan.Budget || state.Plan.Fallbacks < 0 {
			return false
		}
		for _, choice := range state.Plan.Columns {
			if choice.Column == "" || choice.Bytes < 0 || !knownEncoding(choice.Encoding) {
				return false
			}
		}
	}
	return true
}

func knownEncoding(encoding string) bool {
	switch encoding {
	case EncodingPlain, EncodingDictionary, EncodingRLE, EncodingDelta, EncodingBitPack:
		return true
	default:
		return false
	}
}

func snapshotChecksum(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func clonePlan(plan BlockPlan) BlockPlan {
	plan.Columns = append([]EncodingChoice(nil), plan.Columns...)
	return plan
}

func clonePlanPtr(plan *BlockPlan) *BlockPlan {
	if plan == nil {
		return nil
	}
	cloned := clonePlan(*plan)
	return &cloned
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func saturatingAdd(left, right int) int {
	if left < 0 || right < 0 {
		return left + right
	}
	limit := int(^uint(0) >> 1)
	if left > limit-right {
		return limit
	}
	return left + right
}

func saturatingMul(left, right int) int {
	if left < 0 || right < 0 {
		return left * right
	}
	if left == 0 || right == 0 {
		return 0
	}
	limit := int(^uint(0) >> 1)
	if left > limit/right {
		return limit
	}
	return left * right
}
