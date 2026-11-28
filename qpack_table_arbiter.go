package task

import (
	"bytes"
	"encoding/gob"
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidCapacity         = errors.New("invalid table capacity")
	ErrCapacityNotAtBlockStart = errors.New("capacity update outside block start")
	ErrEntryTooLarge           = errors.New("entry exceeds table capacity")
	ErrEntryLimit              = errors.New("table entry limit reached")
	ErrEntryEvicted            = errors.New("entry already evicted")
	ErrRefNotFound             = errors.New("reference not found")
	ErrBlockOpen               = errors.New("block already open for stream")
	ErrNoOpenBlock             = errors.New("no open block for stream")
	ErrBlockedStreamLimit      = errors.New("blocked stream limit reached")
	ErrInvalidStream           = errors.New("invalid stream id")
	ErrBadSnapshot             = errors.New("invalid snapshot")
)

const entryOverhead = 32

type ArbiterConfig struct {
	InitialCapacity   int
	MaxEntries        int
	MaxBlockedStreams int
}

type Ref struct {
	ID   uint64
	Name string
}

type Entry struct {
	Ref   Ref
	Name  string
	Value string
	Size  int
}

type TableStats struct {
	Entries   int
	BytesUsed int
	Capacity  int
	Evictions int
	Acks      int
}

type liveEntry struct {
	id    uint64
	name  string
	value string
	size  int
}

type blockState struct {
	inserted bool
	ended    bool
	refs     []uint64
}

type QpackTableArbiter struct {
	mu        sync.Mutex
	cfg       ArbiterConfig
	capacity  int
	nextID    uint64
	entries   []liveEntry
	evicted   map[uint64]struct{}
	blocks    map[int]*blockState
	bytesUsed int
	evictions int
	acks      int
}

func NewQpackTableArbiter(cfg ArbiterConfig) *QpackTableArbiter {
	return &QpackTableArbiter{
		cfg:      cfg,
		capacity: cfg.InitialCapacity,
		nextID:   1,
		evicted:  make(map[uint64]struct{}),
		blocks:   make(map[int]*blockState),
	}
}

func (a *QpackTableArbiter) SetCapacity(peer int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if peer < 0 || a.capacity < 0 {
		return ErrInvalidCapacity
	}
	if !a.atBlockHeadLocked() {
		return ErrCapacityNotAtBlockStart
	}
	a.capacity = peer
	a.evictToFitLocked(0)
	return nil
}

func (a *QpackTableArbiter) Insert(name, value string) (Ref, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.capacity < 0 {
		return Ref{}, ErrInvalidCapacity
	}
	size := entryOverhead + len(name) + len(value)
	if size > a.capacity {
		return Ref{}, ErrEntryTooLarge
	}
	if a.cfg.MaxEntries > 0 && len(a.entries) >= a.cfg.MaxEntries {
		return Ref{}, ErrEntryLimit
	}
	a.evictToFitLocked(size)
	id := a.nextID
	a.nextID++
	a.entries = append(a.entries, liveEntry{id: id, name: name, value: value, size: size})
	a.bytesUsed += size
	for _, b := range a.blocks {
		if !b.ended {
			b.inserted = true
			b.refs = append(b.refs, id)
		}
	}
	return Ref{ID: id, Name: name}, nil
}

func (a *QpackTableArbiter) Lookup(ref Ref) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, err := a.findLocked(ref)
	if err != nil {
		return "", err
	}
	return entry.value, nil
}

func (a *QpackTableArbiter) Resolve(ref Ref) (Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, err := a.findLocked(ref)
	if err != nil {
		return Entry{}, err
	}
	return Entry{
		Ref:   Ref{ID: entry.id, Name: entry.name},
		Name:  entry.name,
		Value: entry.value,
		Size:  entry.size,
	}, nil
}

func (a *QpackTableArbiter) BeginBlock(stream int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stream < 0 {
		return ErrInvalidStream
	}
	if _, ok := a.blocks[stream]; ok {
		return ErrBlockOpen
	}
	if a.cfg.MaxBlockedStreams > 0 && len(a.blocks) >= a.cfg.MaxBlockedStreams {
		return ErrBlockedStreamLimit
	}
	a.blocks[stream] = &blockState{}
	return nil
}

func (a *QpackTableArbiter) EndBlock(stream int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stream < 0 {
		return ErrInvalidStream
	}
	b, ok := a.blocks[stream]
	if !ok || b.ended {
		return ErrNoOpenBlock
	}
	b.ended = true
	return nil
}

func (a *QpackTableArbiter) AckSection(stream int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stream < 0 {
		return ErrInvalidStream
	}
	b, ok := a.blocks[stream]
	if !ok {
		return nil
	}
	delete(a.blocks, stream)
	_ = b
	a.acks++
	return nil
}

func (a *QpackTableArbiter) Blocked(stream int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.blocks[stream]
	return ok
}

func (a *QpackTableArbiter) Capacity() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.capacity
}

func (a *QpackTableArbiter) Len() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.entries)
}

func (a *QpackTableArbiter) Stats() TableStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return TableStats{
		Entries:   len(a.entries),
		BytesUsed: a.bytesUsed,
		Capacity:  a.capacity,
		Evictions: a.evictions,
		Acks:      a.acks,
	}
}

func (a *QpackTableArbiter) atBlockHeadLocked() bool {
	for _, b := range a.blocks {
		if !b.ended && !b.inserted {
			return true
		}
	}
	return false
}

func (a *QpackTableArbiter) evictToFitLocked(extra int) {
	for len(a.entries) > 0 && a.bytesUsed+extra > a.capacity {
		oldest := a.entries[0]
		a.entries = a.entries[1:]
		a.bytesUsed -= oldest.size
		a.evicted[oldest.id] = struct{}{}
		a.evictions++
	}
}

func (a *QpackTableArbiter) findLocked(ref Ref) (liveEntry, error) {
	if ref.ID != 0 {
		for _, e := range a.entries {
			if e.id == ref.ID {
				return e, nil
			}
		}
		if _, ok := a.evicted[ref.ID]; ok {
			return liveEntry{}, ErrEntryEvicted
		}
	}
	return liveEntry{}, ErrRefNotFound
}

type snapshotEntry struct {
	ID    uint64
	Name  string
	Value string
}

type snapshotBlock struct {
	Stream   int
	Inserted bool
	Ended    bool
	Refs     []uint64
}

type snapshot struct {
	Capacity  int
	NextID    uint64
	Evictions int
	Acks      int
	Entries   []snapshotEntry
	Evicted   []uint64
	Blocks    []snapshotBlock
}

func (a *QpackTableArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snap := snapshot{
		Capacity:  a.capacity,
		NextID:    a.nextID,
		Evictions: a.evictions,
		Acks:      a.acks,
		Entries:   make([]snapshotEntry, 0, len(a.entries)),
		Evicted:   make([]uint64, 0, len(a.evicted)),
		Blocks:    make([]snapshotBlock, 0, len(a.blocks)),
	}
	for _, e := range a.entries {
		snap.Entries = append(snap.Entries, snapshotEntry{ID: e.id, Name: e.name, Value: e.value})
	}
	for id := range a.evicted {
		snap.Evicted = append(snap.Evicted, id)
	}
	sort.Slice(snap.Evicted, func(i, j int) bool { return snap.Evicted[i] < snap.Evicted[j] })
	streams := make([]int, 0, len(a.blocks))
	for stream := range a.blocks {
		streams = append(streams, stream)
	}
	sort.Ints(streams)
	for _, stream := range streams {
		b := a.blocks[stream]
		refs := make([]uint64, len(b.refs))
		copy(refs, b.refs)
		snap.Blocks = append(snap.Blocks, snapshotBlock{
			Stream:   stream,
			Inserted: b.inserted,
			Ended:    b.ended,
			Refs:     refs,
		})
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(snap); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *QpackTableArbiter) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var snap snapshot
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.NextID == 0 {
		return ErrBadSnapshot
	}
	entries := make([]liveEntry, 0, len(snap.Entries))
	seen := make(map[uint64]struct{}, len(snap.Entries))
	bytesUsed := 0
	var maxID uint64
	for _, se := range snap.Entries {
		if se.ID == 0 {
			return ErrBadSnapshot
		}
		if _, dup := seen[se.ID]; dup {
			return ErrBadSnapshot
		}
		seen[se.ID] = struct{}{}
		if se.ID > maxID {
			maxID = se.ID
		}
		size := entryOverhead + len(se.Name) + len(se.Value)
		entries = append(entries, liveEntry{id: se.ID, name: se.Name, value: se.Value, size: size})
		bytesUsed += size
	}
	if snap.NextID <= maxID {
		return ErrBadSnapshot
	}
	evicted := make(map[uint64]struct{}, len(snap.Evicted))
	for _, id := range snap.Evicted {
		evicted[id] = struct{}{}
	}
	blocks := make(map[int]*blockState, len(snap.Blocks))
	for _, sb := range snap.Blocks {
		if sb.Stream < 0 {
			return ErrBadSnapshot
		}
		if _, dup := blocks[sb.Stream]; dup {
			return ErrBadSnapshot
		}
		refs := make([]uint64, len(sb.Refs))
		copy(refs, sb.Refs)
		blocks[sb.Stream] = &blockState{inserted: sb.Inserted, ended: sb.Ended, refs: refs}
	}
	a.capacity = snap.Capacity
	a.nextID = snap.NextID
	a.entries = entries
	a.evicted = evicted
	a.blocks = blocks
	a.bytesUsed = bytesUsed
	a.evictions = snap.Evictions
	a.acks = snap.Acks
	return nil
}
