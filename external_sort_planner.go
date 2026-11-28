package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyKey       = errors.New("record key is required")
	ErrInvalidSeq     = errors.New("record sequence must not be negative")
	ErrRecordTooLarge = errors.New("record exceeds memory budget")
	ErrMemoryBudget   = errors.New("memory budget must be positive")
	ErrTempBudget     = errors.New("temp bytes exceed budget")
	ErrRunLimit       = errors.New("run count exceeds limit")
	ErrFanInExceeded  = errors.New("merge fan-in exceeded")
	ErrUnknownRun     = errors.New("unknown run id")
	ErrUnknownLevel   = errors.New("unknown merge level")
	ErrBadSnapshot    = errors.New("invalid planner snapshot")
)

type Record struct {
	Key     string `json:"key"`
	Seq     int64  `json:"seq"`
	Payload string `json:"payload"`
	Bytes   int    `json:"bytes"`
}

type SortLimits struct {
	MemoryBytes    int `json:"memory_bytes"`
	MaxFanIn       int `json:"max_fan_in"`
	MaxRuns        int `json:"max_runs"`
	TempBytesLimit int `json:"temp_bytes_limit"`
}

type Run struct {
	ID       int    `json:"id"`
	StartKey string `json:"start_key"`
	EndKey   string `json:"end_key"`
	Count    int    `json:"count"`
	Bytes    int    `json:"bytes"`
}

type SortPlan struct {
	Runs        []Run `json:"runs"`
	MergePasses int   `json:"merge_passes"`
	TotalBytes  int   `json:"total_bytes"`
	Records     int   `json:"records"`
}

type ExternalSortPlanner struct {
	limits SortLimits

	mu         sync.RWMutex
	runs       []Run
	sorted     []storedRecord
	levels     [][][]int
	passes     int
	totalBytes int
	seqToRun   map[int64]int
}

type storedRecord struct {
	Rec Record `json:"rec"`
	Idx int    `json:"idx"`
}

type snapshotState struct {
	Limits     SortLimits     `json:"limits"`
	Runs       []Run          `json:"runs"`
	Sorted     []storedRecord `json:"sorted"`
	SeqRuns    []seqRun       `json:"seq_runs"`
	Levels     [][][]int      `json:"levels"`
	Passes     int            `json:"passes"`
	TotalBytes int            `json:"total_bytes"`
}

type seqRun struct {
	Seq   int64 `json:"seq"`
	RunID int   `json:"run_id"`
}

func NewExternalSortPlanner(limits SortLimits) *ExternalSortPlanner {
	return &ExternalSortPlanner{limits: limits, seqToRun: make(map[int64]int)}
}

func (p *ExternalSortPlanner) Plan(records []Record) (SortPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.limits.MemoryBytes <= 0 {
		return SortPlan{}, ErrMemoryBudget
	}
	for _, rec := range records {
		if rec.Key == "" {
			return SortPlan{}, ErrEmptyKey
		}
		if rec.Seq < 0 {
			return SortPlan{}, ErrInvalidSeq
		}
		if rec.Bytes > p.limits.MemoryBytes {
			return SortPlan{}, ErrRecordTooLarge
		}
	}

	var runs []Run
	var seqRuns []seqRun
	var current []storedRecord
	currentBytes := 0
	flush := func() {
		if len(current) == 0 {
			return
		}
		runID := len(runs) + 1
		startKey, endKey := current[0].Rec.Key, current[0].Rec.Key
		for _, sr := range current {
			if sr.Rec.Key < startKey {
				startKey = sr.Rec.Key
			}
			if sr.Rec.Key > endKey {
				endKey = sr.Rec.Key
			}
			seqRuns = append(seqRuns, seqRun{Seq: sr.Rec.Seq, RunID: runID})
		}
		runs = append(runs, Run{
			ID:       runID,
			StartKey: startKey,
			EndKey:   endKey,
			Count:    len(current),
			Bytes:    currentBytes,
		})
		current = nil
		currentBytes = 0
	}
	for i, rec := range records {
		if len(current) > 0 && currentBytes+rec.Bytes > p.limits.MemoryBytes {
			flush()
		}
		current = append(current, storedRecord{Rec: rec, Idx: i})
		currentBytes += rec.Bytes
	}
	flush()

	if p.limits.MaxRuns > 0 && len(runs) > p.limits.MaxRuns {
		return SortPlan{}, ErrRunLimit
	}
	totalBytes := 0
	for _, run := range runs {
		totalBytes += run.Bytes
	}
	if p.limits.TempBytesLimit > 0 && totalBytes > p.limits.TempBytesLimit {
		return SortPlan{}, ErrTempBudget
	}

	sorted := make([]storedRecord, len(records))
	for i, rec := range records {
		sorted[i] = storedRecord{Rec: rec, Idx: i}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return recordLess(sorted[i], sorted[j])
	})

	passes, levels := buildMergeLevels(len(runs), fanIn(p.limits))

	seqToRun := make(map[int64]int, len(records))
	for _, sr := range seqRuns {
		seqToRun[sr.Seq] = sr.RunID
	}

	p.runs = runs
	p.sorted = sorted
	p.levels = levels
	p.passes = passes
	p.totalBytes = totalBytes
	p.seqToRun = seqToRun

	return SortPlan{
		Runs:        cloneRuns(runs),
		MergePasses: passes,
		TotalBytes:  totalBytes,
		Records:     len(records),
	}, nil
}

func fanIn(limits SortLimits) int {
	if limits.MaxFanIn < 2 {
		return 2
	}
	return limits.MaxFanIn
}

func buildMergeLevels(numRuns, width int) (int, [][][]int) {
	if numRuns <= 1 {
		return 0, nil
	}
	current := make([]int, numRuns)
	for i := range current {
		current[i] = i + 1
	}
	nextID := numRuns + 1
	var levels [][][]int
	for len(current) > 1 {
		var groups [][]int
		var outputs []int
		for start := 0; start < len(current); start += width {
			end := start + width
			if end > len(current) {
				end = len(current)
			}
			group := make([]int, end-start)
			copy(group, current[start:end])
			groups = append(groups, group)
			outputs = append(outputs, nextID)
			nextID++
		}
		levels = append(levels, groups)
		current = outputs
	}
	return len(levels), levels
}

func cloneRuns(runs []Run) []Run {
	if runs == nil {
		return nil
	}
	out := make([]Run, len(runs))
	copy(out, runs)
	return out
}

func (p *ExternalSortPlanner) Runs() []Run {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return cloneRuns(p.runs)
}

func (p *ExternalSortPlanner) MergePasses() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.passes
}

func (p *ExternalSortPlanner) MergeLevel(level int) ([][]int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if level < 0 || level >= len(p.levels) {
		return nil, ErrUnknownLevel
	}
	groups := p.levels[level]
	out := make([][]int, len(groups))
	for i, group := range groups {
		copied := make([]int, len(group))
		copy(copied, group)
		out[i] = copied
	}
	return out, nil
}

func (p *ExternalSortPlanner) MergeBatch(runIDs []int) ([]Record, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(runIDs) == 0 {
		return nil, ErrUnknownRun
	}
	if len(runIDs) > fanIn(p.limits) {
		return nil, ErrFanInExceeded
	}
	seen := make(map[int]bool, len(runIDs))
	offsets := make([]int, len(p.runs)+1)
	for i, run := range p.runs {
		offsets[i+1] = offsets[i] + run.Count
	}
	sources := make([][]storedRecord, 0, len(runIDs))
	for _, id := range runIDs {
		if id < 1 || id > len(p.runs) || seen[id] {
			return nil, ErrUnknownRun
		}
		seen[id] = true
		sources = append(sources, p.sorted[offsets[id-1]:offsets[id]])
	}
	return mergeStored(sources), nil
}

func mergeStored(sources [][]storedRecord) []Record {
	total := 0
	for _, src := range sources {
		total += len(src)
	}
	out := make([]Record, 0, total)
	cursors := make([]int, len(sources))
	less := func(a, b storedRecord) bool {
		if a.Rec.Key != b.Rec.Key {
			return a.Rec.Key < b.Rec.Key
		}
		if a.Rec.Seq != b.Rec.Seq {
			return a.Rec.Seq < b.Rec.Seq
		}
		return a.Idx < b.Idx
	}
	for len(out) < total {
		best := -1
		for i, src := range sources {
			if cursors[i] >= len(src) {
				continue
			}
			if best == -1 || less(src[cursors[i]], sources[best][cursors[best]]) {
				best = i
			}
		}
		out = append(out, sources[best][cursors[best]].Rec)
		cursors[best]++
	}
	return out
}

func (p *ExternalSortPlanner) SortedKeys() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.sorted) == 0 {
		return nil
	}
	keys := make([]string, 0, len(p.sorted))
	for _, sr := range p.sorted {
		keys = append(keys, sr.Rec.Key)
	}
	return keys
}

func (p *ExternalSortPlanner) RunFor(seq int64) (Run, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	id, ok := p.seqToRun[seq]
	if !ok {
		return Run{}, false
	}
	return p.runs[id-1], true
}

func (p *ExternalSortPlanner) TempBytes() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.totalBytes
}

func (p *ExternalSortPlanner) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	state := snapshotState{
		Limits:     p.limits,
		Runs:       cloneRuns(p.runs),
		Sorted:     cloneStored(p.sorted),
		SeqRuns:    cloneSeqRuns(p.seqToRun),
		Levels:     cloneLevels(p.levels),
		Passes:     p.passes,
		TotalBytes: p.totalBytes,
	}
	return json.Marshal(state)
}

func cloneStored(in []storedRecord) []storedRecord {
	if in == nil {
		return nil
	}
	out := make([]storedRecord, len(in))
	copy(out, in)
	return out
}

func cloneSeqRuns(seqToRun map[int64]int) []seqRun {
	if len(seqToRun) == 0 {
		return nil
	}
	out := make([]seqRun, 0, len(seqToRun))
	for seq, runID := range seqToRun {
		out = append(out, seqRun{Seq: seq, RunID: runID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func cloneLevels(in [][][]int) [][][]int {
	if in == nil {
		return nil
	}
	out := make([][][]int, len(in))
	for i, groups := range in {
		copiedGroups := make([][]int, len(groups))
		for j, group := range groups {
			copied := make([]int, len(group))
			copy(copied, group)
			copiedGroups[j] = copied
		}
		out[i] = copiedGroups
	}
	return out
}

func (p *ExternalSortPlanner) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Limits.MemoryBytes <= 0 {
		return ErrBadSnapshot
	}
	totalBytes := 0
	totalCount := 0
	for i, run := range state.Runs {
		if run.ID != i+1 {
			return ErrBadSnapshot
		}
		if run.Count <= 0 || run.Bytes <= 0 || run.StartKey > run.EndKey {
			return ErrBadSnapshot
		}
		totalBytes += run.Bytes
		totalCount += run.Count
	}
	if state.TotalBytes != totalBytes || len(state.Sorted) != totalCount || len(state.SeqRuns) != totalCount {
		return ErrBadSnapshot
	}
	sortedBytes := 0
	for i, sr := range state.Sorted {
		if sr.Rec.Key == "" || sr.Rec.Seq < 0 || sr.Rec.Bytes > state.Limits.MemoryBytes {
			return ErrBadSnapshot
		}
		if i > 0 && recordLess(sr, state.Sorted[i-1]) {
			return ErrBadSnapshot
		}
		sortedBytes += sr.Rec.Bytes
	}
	if sortedBytes != totalBytes {
		return ErrBadSnapshot
	}
	seqToRun := make(map[int64]int, len(state.SeqRuns))
	for i, sr := range state.SeqRuns {
		if sr.Seq < 0 || sr.RunID < 1 || sr.RunID > len(state.Runs) {
			return ErrBadSnapshot
		}
		if i > 0 && state.SeqRuns[i-1].Seq >= sr.Seq {
			return ErrBadSnapshot
		}
		seqToRun[sr.Seq] = sr.RunID
	}
	if len(seqToRun) != totalCount {
		return ErrBadSnapshot
	}
	passes, levels := buildMergeLevels(len(state.Runs), fanIn(state.Limits))
	if state.Passes != passes || !levelsEqual(state.Levels, levels) {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.limits = state.Limits
	p.runs = cloneRuns(state.Runs)
	p.sorted = cloneStored(state.Sorted)
	p.levels = cloneLevels(state.Levels)
	p.passes = state.Passes
	p.totalBytes = state.TotalBytes
	p.seqToRun = seqToRun
	return nil
}

func recordLess(a, b storedRecord) bool {
	if a.Rec.Key != b.Rec.Key {
		return a.Rec.Key < b.Rec.Key
	}
	if a.Rec.Seq != b.Rec.Seq {
		return a.Rec.Seq < b.Rec.Seq
	}
	return a.Idx < b.Idx
}

func levelsEqual(a, b [][][]int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if len(a[i][j]) != len(b[i][j]) {
				return false
			}
			for k := range a[i][j] {
				if a[i][j][k] != b[i][j][k] {
					return false
				}
			}
		}
	}
	return true
}

func (p *ExternalSortPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runs = nil
	p.sorted = nil
	p.levels = nil
	p.passes = 0
	p.totalBytes = 0
	p.seqToRun = make(map[int64]int)
	return nil
}
