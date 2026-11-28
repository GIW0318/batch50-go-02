package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrBlankShard          = errors.New("shard id is required")
	ErrShardExists         = errors.New("shard already registered")
	ErrShardLimit          = errors.New("shard limit reached")
	ErrUnknownShard        = errors.New("shard not registered")
	ErrWatermarkRegression = errors.New("watermark moved backwards")
	ErrWindowLimit         = errors.New("open window limit reached")
	ErrWindowNotFound      = errors.New("window not found")
	ErrWindowCommitted     = errors.New("window already committed")
	ErrLateLimit           = errors.New("late buffer limit reached")
	ErrInvalidLateness     = errors.New("lateness must not be negative")
	ErrBadCheckpoint       = errors.New("invalid shard checkpoint")
	ErrBadSnapshot         = errors.New("invalid ledger snapshot")
)

// Config 是分片与窗口的静态配置。
type Config struct {
	MaxShards  int
	MaxWindows int
	MaxLate    int
	Lateness   int64
	WindowSize int64
}

// Event 是一条带事件时间的采集记录。
type Event struct {
	Shard   string
	Seq     uint64
	Time    int64
	Payload string
}

// Verdict 是一条事件的接收结论。
type Verdict struct {
	Accepted  bool
	Late      bool
	Duplicate bool
	Watermark int64
}

// Window 是一个已结算的滚动窗口。
type Window struct {
	ID        string
	Shard     string
	Start     int64
	End       int64
	Count     int
	Committed bool
}

// Stats 是账本的计数快照。
type Stats struct {
	Shards    int
	Events    int
	Late      int
	Windows   int
	Committed int
	Watermark int64
}

type shardState struct {
	watermark int64
	seen      map[uint64]struct{}
	late      []Event
}

type windowState struct {
	id        string
	shard     string
	start     int64
	end       int64
	count     int
	closed    bool
	committed bool
}

type WatermarkShardLedger struct {
	mu      sync.Mutex
	cfg     Config
	shards  map[string]*shardState
	windows map[string]*windowState
}

func NewWatermarkShardLedger(cfg Config) *WatermarkShardLedger {
	if cfg.WindowSize <= 0 {
		cfg.WindowSize = 1
	}
	return &WatermarkShardLedger{
		cfg:     cfg,
		shards:  make(map[string]*shardState),
		windows: make(map[string]*windowState),
	}
}

func (l *WatermarkShardLedger) RegisterShard(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if strings.TrimSpace(id) == "" {
		return ErrBlankShard
	}
	if _, ok := l.shards[id]; ok {
		return ErrShardExists
	}
	if len(l.shards) >= l.cfg.MaxShards {
		return ErrShardLimit
	}
	l.shards[id] = &shardState{seen: make(map[uint64]struct{})}
	return nil
}

func (l *WatermarkShardLedger) Advance(shard string, watermark int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.shards[shard]
	if !ok {
		return ErrUnknownShard
	}
	if watermark < st.watermark {
		return ErrWatermarkRegression
	}
	st.watermark = watermark
	return nil
}

// globalWatermarkLocked 取各分片位点的最小值，调用方须持锁。
func (l *WatermarkShardLedger) globalWatermarkLocked() int64 {
	first := true
	var min int64
	for _, st := range l.shards {
		if first || st.watermark < min {
			min = st.watermark
			first = false
		}
	}
	return min
}

func (l *WatermarkShardLedger) Watermark() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.globalWatermarkLocked()
}

func windowBounds(t, size int64) (start, end int64) {
	start = t / size * size
	if t < 0 && t%size != 0 {
		start -= size
	}
	return start, start + size
}

func windowID(shard string, start int64) string {
	return fmt.Sprintf("%s#%d", shard, start)
}

func (l *WatermarkShardLedger) Add(shard string, ev Event) (Verdict, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.shards[shard]
	if !ok {
		return Verdict{}, ErrUnknownShard
	}
	wm := l.globalWatermarkLocked()
	if _, dup := st.seen[ev.Seq]; dup {
		return Verdict{Duplicate: true, Watermark: wm}, nil
	}
	start, end := windowBounds(ev.Time, l.cfg.WindowSize)
	deadline := end + l.cfg.Lateness
	if wm > deadline {
		if len(st.late) >= l.cfg.MaxLate {
			return Verdict{}, ErrLateLimit
		}
		st.late = append(st.late, ev)
		st.seen[ev.Seq] = struct{}{}
		return Verdict{Late: true, Watermark: wm}, nil
	}
	id := windowID(shard, start)
	w, ok := l.windows[id]
	if !ok {
		open := 0
		for _, existing := range l.windows {
			if !existing.closed && !existing.committed {
				open++
			}
		}
		if open >= l.cfg.MaxWindows {
			return Verdict{}, ErrWindowLimit
		}
		w = &windowState{id: id, shard: shard, start: start, end: end}
		l.windows[id] = w
	}
	w.count++
	st.seen[ev.Seq] = struct{}{}
	return Verdict{Accepted: true, Watermark: wm}, nil
}

func (l *WatermarkShardLedger) Close(now int64) []Window {
	l.mu.Lock()
	defer l.mu.Unlock()
	wm := l.globalWatermarkLocked()
	var closed []Window
	for _, w := range l.windows {
		if w.closed || w.committed {
			continue
		}
		deadline := w.end + l.cfg.Lateness
		if now > deadline && wm > deadline {
			w.closed = true
			closed = append(closed, Window{
				ID:    w.id,
				Shard: w.shard,
				Start: w.start,
				End:   w.end,
				Count: w.count,
			})
		}
	}
	sort.Slice(closed, func(i, j int) bool {
		if closed[i].Start != closed[j].Start {
			return closed[i].Start < closed[j].Start
		}
		return closed[i].ID < closed[j].ID
	})
	return closed
}

func (l *WatermarkShardLedger) Late(shard string) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.shards[shard]
	if !ok || len(st.late) == 0 {
		return nil
	}
	out := make([]Event, len(st.late))
	copy(out, st.late)
	return out
}

func (l *WatermarkShardLedger) Commit(windowID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.windows[windowID]
	if !ok {
		return ErrWindowNotFound
	}
	if w.committed {
		return ErrWindowCommitted
	}
	w.committed = true
	return nil
}

func (l *WatermarkShardLedger) SetLateness(d int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d < 0 {
		return ErrInvalidLateness
	}
	l.cfg.Lateness = d
	return nil
}

type shardCheckpoint struct {
	ID        string   `json:"id"`
	Watermark int64    `json:"watermark"`
	Seen      []uint64 `json:"seen"`
	Late      []Event  `json:"late"`
}

func (l *WatermarkShardLedger) RestoreShard(id string, checkpoint []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.shards[id]
	if !ok {
		return ErrUnknownShard
	}
	var cp shardCheckpoint
	if err := json.Unmarshal(checkpoint, &cp); err != nil {
		return ErrBadCheckpoint
	}
	if cp.ID != "" && cp.ID != id {
		return ErrBadCheckpoint
	}
	st.watermark = cp.Watermark
	st.seen = make(map[uint64]struct{}, len(cp.Seen))
	for _, seq := range cp.Seen {
		st.seen[seq] = struct{}{}
	}
	st.late = append([]Event(nil), cp.Late...)
	return nil
}

func (l *WatermarkShardLedger) Stats() Stats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := Stats{
		Shards:    len(l.shards),
		Windows:   len(l.windows),
		Watermark: l.globalWatermarkLocked(),
	}
	for _, w := range l.windows {
		stats.Events += w.count
		if w.committed {
			stats.Committed++
		}
	}
	for _, st := range l.shards {
		stats.Late += len(st.late)
	}
	return stats
}

type ledgerSnapshot struct {
	Config  Config                   `json:"config"`
	Shards  map[string]shardSnapshot `json:"shards"`
	Windows []windowSnapshot         `json:"windows"`
}

type shardSnapshot struct {
	Watermark int64    `json:"watermark"`
	Seen      []uint64 `json:"seen"`
	Late      []Event  `json:"late"`
}

type windowSnapshot struct {
	ID        string `json:"id"`
	Shard     string `json:"shard"`
	Start     int64  `json:"start"`
	End       int64  `json:"end"`
	Count     int    `json:"count"`
	Closed    bool   `json:"closed"`
	Committed bool   `json:"committed"`
}

func (l *WatermarkShardLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	snap := ledgerSnapshot{
		Config: l.cfg,
		Shards: make(map[string]shardSnapshot, len(l.shards)),
	}
	for id, st := range l.shards {
		entry := shardSnapshot{Watermark: st.watermark}
		for seq := range st.seen {
			entry.Seen = append(entry.Seen, seq)
		}
		sort.Slice(entry.Seen, func(i, j int) bool { return entry.Seen[i] < entry.Seen[j] })
		entry.Late = append([]Event(nil), st.late...)
		snap.Shards[id] = entry
	}
	for _, w := range l.windows {
		snap.Windows = append(snap.Windows, windowSnapshot{
			ID:        w.id,
			Shard:     w.shard,
			Start:     w.start,
			End:       w.end,
			Count:     w.count,
			Closed:    w.closed,
			Committed: w.committed,
		})
	}
	sort.Slice(snap.Windows, func(i, j int) bool { return snap.Windows[i].ID < snap.Windows[j].ID })
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *WatermarkShardLedger) Restore(data []byte) error {
	var snap ledgerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Config.WindowSize <= 0 {
		return ErrBadSnapshot
	}
	shards := make(map[string]*shardState, len(snap.Shards))
	for id, entry := range snap.Shards {
		st := &shardState{
			watermark: entry.Watermark,
			seen:      make(map[uint64]struct{}, len(entry.Seen)),
			late:      append([]Event(nil), entry.Late...),
		}
		for _, seq := range entry.Seen {
			st.seen[seq] = struct{}{}
		}
		shards[id] = st
	}
	windows := make(map[string]*windowState, len(snap.Windows))
	for _, ws := range snap.Windows {
		if _, ok := shards[ws.Shard]; !ok {
			return ErrBadSnapshot
		}
		windows[ws.ID] = &windowState{
			id:        ws.ID,
			shard:     ws.Shard,
			start:     ws.Start,
			end:       ws.End,
			count:     ws.Count,
			closed:    ws.Closed,
			committed: ws.Committed,
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snap.Config
	l.shards = shards
	l.windows = windows
	return nil
}
