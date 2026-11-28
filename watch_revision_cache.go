package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrBlankKey 表示对象键或参数为空白。
	ErrBlankKey = errors.New("blank key")
	// ErrEmptyBatch 表示批量变更为空。
	ErrEmptyBatch = errors.New("empty batch")
	// ErrObjectCapacity 表示存活对象数已达到配置上限。
	ErrObjectCapacity = errors.New("object capacity exceeded")
	// ErrRevisionAhead 表示请求的游标超过当前版本。
	ErrRevisionAhead = errors.New("revision ahead of current")
	// ErrStaleSnapshot 表示快照损坏或版本低于当前状态。
	ErrStaleSnapshot = errors.New("stale snapshot")
)

// Mutation 是一次批量变更中的单个对象操作。
type Mutation struct {
	Key     string
	Value   []byte
	Deleted bool
}

// ObjectMeta 描述一个存活对象的键与最后变更版本。
type ObjectMeta struct {
	Key      string
	Revision int64
}

// Event 是版本化事件流中的一条记录。
type Event struct {
	Revision int64
	Key      string
	Deleted  bool
	Value    []byte
}

// WatchBatch 是一次增量或重同步下发的载荷。
type WatchBatch struct {
	Events   []Event
	Resync   bool
	Baseline []Event
	Bookmark int64
}

// RetentionLimits 约束缓存规模与可回放窗口。
type RetentionLimits struct {
	MaxObjects int
	MaxHistory int
}

// WatchRevisionCache 维护资源对象的版本化缓存与增量事件窗口。
type WatchRevisionCache struct {
	mu       sync.RWMutex
	limits   RetentionLimits
	objects  map[string]objectRecord
	history  []Event
	revision int64
	boundary int64
}

type objectRecord struct {
	value    []byte
	revision int64
}

const (
	snapshotFormat        = "watch-revision-cache"
	snapshotFormatVersion = 1
)

type snapshotEnvelope struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

type snapshotPayload struct {
	Revision int64            `json:"revision"`
	Boundary int64            `json:"boundary"`
	Objects  []snapshotObject `json:"objects"`
	Events   []Event          `json:"events"`
}

type snapshotObject struct {
	Key      string `json:"key"`
	Value    []byte `json:"value"`
	Revision int64  `json:"revision"`
}

// NewWatchRevisionCache 按容量上限构造缓存。
func NewWatchRevisionCache(limits RetentionLimits) *WatchRevisionCache {
	if limits.MaxObjects < 0 {
		limits.MaxObjects = 0
	}
	if limits.MaxHistory < 0 {
		limits.MaxHistory = 0
	}
	return &WatchRevisionCache{
		limits:  limits,
		objects: make(map[string]objectRecord),
	}
}

// Put 写入单个对象并返回本次变更的版本。
func (c *WatchRevisionCache) Put(key string, value []byte) (int64, error) {
	if isBlank(key) {
		return 0, ErrBlankKey
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	if _, exists := c.objects[key]; !exists && len(c.objects)+1 > c.limits.MaxObjects {
		return 0, ErrObjectCapacity
	}

	rev := c.revision + 1
	stored := cloneBytes(value)
	c.objects[key] = objectRecord{value: stored, revision: rev}
	c.appendRevisionLocked([]Event{{
		Revision: rev,
		Key:      key,
		Value:    stored,
	}})
	return rev, nil
}

// Delete 标记对象删除并返回本次变更的版本。
func (c *WatchRevisionCache) Delete(key string) (int64, error) {
	if isBlank(key) {
		return 0, ErrBlankKey
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	rev := c.revision + 1
	delete(c.objects, key)
	c.appendRevisionLocked([]Event{{
		Revision: rev,
		Key:      key,
		Deleted:  true,
	}})
	return rev, nil
}

// Apply 在一批变更上分配同一版本。
func (c *WatchRevisionCache) Apply(mutations []Mutation) (int64, error) {
	if len(mutations) == 0 {
		return 0, ErrEmptyBatch
	}
	for _, mutation := range mutations {
		if isBlank(mutation.Key) {
			return 0, ErrBlankKey
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	live := make(map[string]bool, len(c.objects)+len(mutations))
	for key := range c.objects {
		live[key] = true
	}
	for _, mutation := range mutations {
		live[mutation.Key] = !mutation.Deleted
	}
	liveCount := 0
	for _, exists := range live {
		if exists {
			liveCount++
		}
	}
	if liveCount > c.limits.MaxObjects {
		return 0, ErrObjectCapacity
	}

	rev := c.revision + 1
	events := make([]Event, len(mutations))
	for i, mutation := range mutations {
		event := Event{
			Revision: rev,
			Key:      mutation.Key,
			Deleted:  mutation.Deleted,
		}
		if mutation.Deleted {
			delete(c.objects, mutation.Key)
		} else {
			value := cloneBytes(mutation.Value)
			event.Value = value
			c.objects[mutation.Key] = objectRecord{value: value, revision: rev}
		}
		events[i] = event
	}
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].Key < events[j].Key
	})
	c.appendRevisionLocked(events)
	return rev, nil
}

// Get 读取对象当前值与其最后变更版本。
func (c *WatchRevisionCache) Get(key string) ([]byte, int64, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	record, ok := c.objects[key]
	if !ok {
		return nil, 0, false
	}
	return cloneBytes(record.value), record.revision, true
}

// List 返回所有存活对象的键与版本。
func (c *WatchRevisionCache) List() []ObjectMeta {
	c.mu.RLock()
	defer c.mu.RUnlock()

	keys := make([]string, 0, len(c.objects))
	for key := range c.objects {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	result := make([]ObjectMeta, 0, len(keys))
	for _, key := range keys {
		result = append(result, ObjectMeta{Key: key, Revision: c.objects[key].revision})
	}
	return result
}

// Revision 返回当前最新版本。
func (c *WatchRevisionCache) Revision() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.revision
}

// Since 返回严格晚于游标的事件；窗口被裁剪到游标之后时要求重同步。
func (c *WatchRevisionCache) Since(cursor int64) (WatchBatch, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sinceLocked(cursor)
}

// Watch 在 Since 语义上限制单批事件条数。
func (c *WatchRevisionCache) Watch(from int64, limit int) (WatchBatch, error) {
	batch, err := c.Since(from)
	if err != nil || batch.Resync {
		return batch, err
	}

	if limit <= 0 {
		limit = c.limits.MaxHistory
	}
	if limit > 0 && len(batch.Events) > limit {
		end := 0
		for end < len(batch.Events) {
			revision := batch.Events[end].Revision
			groupEnd := end + 1
			for groupEnd < len(batch.Events) && batch.Events[groupEnd].Revision == revision {
				groupEnd++
			}
			// 游标只能按版本续传，截断必须落在版本边界上，避免同版本剩余事件丢失。
			if groupEnd > limit && end > 0 {
				break
			}
			end = groupEnd
			if end >= limit {
				break
			}
		}
		batch.Events = batch.Events[:end]
		if len(batch.Events) == 0 {
			batch.Bookmark = from
		} else {
			batch.Bookmark = batch.Events[len(batch.Events)-1].Revision
		}
	}
	return batch, nil
}

// Compact 回收指定版本及更早的事件，返回回收条数。
func (c *WatchRevisionCache) Compact(upTo int64) (int, error) {
	if upTo < 0 {
		return 0, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	if upTo > c.revision {
		upTo = c.revision
	}
	if upTo > c.boundary {
		c.boundary = upTo
	}

	firstKept := sort.Search(len(c.history), func(i int) bool {
		return c.history[i].Revision > upTo
	})
	if firstKept == 0 {
		return 0, nil
	}

	reclaimed := firstKept
	kept := make([]Event, len(c.history)-firstKept)
	copy(kept, c.history[firstKept:])
	c.history = kept
	return reclaimed, nil
}

// Bookmark 返回可在无遗漏前提下继续拉取的版本。
func (c *WatchRevisionCache) Bookmark() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.boundary > 0 {
		return c.boundary
	}
	return c.revision
}

// Snapshot 序列化对象、版本与事件窗口。
func (c *WatchRevisionCache) Snapshot() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	keys := make([]string, 0, len(c.objects))
	for key := range c.objects {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	payload := snapshotPayload{
		Revision: c.revision,
		Boundary: c.boundary,
		Objects:  make([]snapshotObject, 0, len(keys)),
		Events:   make([]Event, len(c.history)),
	}
	for _, key := range keys {
		record := c.objects[key]
		payload.Objects = append(payload.Objects, snapshotObject{
			Key:      key,
			Value:    cloneBytes(record.value),
			Revision: record.revision,
		})
	}
	for i, event := range c.history {
		payload.Events[i] = cloneEvent(event)
	}

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(rawPayload)
	envelope := snapshotEnvelope{
		Format:   snapshotFormat,
		Version:  snapshotFormatVersion,
		Payload:  rawPayload,
		Checksum: hex.EncodeToString(checksum[:]),
	}
	return json.Marshal(envelope)
}

// Restore 用快照整份替换当前状态。
func (c *WatchRevisionCache) Restore(data []byte) error {
	payload, err := decodeSnapshot(data)
	if err != nil {
		return ErrStaleSnapshot
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if payload.Revision < c.revision {
		return ErrStaleSnapshot
	}
	if len(payload.Objects) > c.limits.MaxObjects || len(payload.Events) > c.limits.MaxHistory {
		return ErrStaleSnapshot
	}

	objects := make(map[string]objectRecord, len(payload.Objects))
	for _, object := range payload.Objects {
		objects[object.Key] = objectRecord{
			value:    cloneBytes(object.Value),
			revision: object.Revision,
		}
	}
	history := make([]Event, len(payload.Events))
	for i, event := range payload.Events {
		history[i] = cloneEvent(event)
	}

	c.objects = objects
	c.history = history
	c.revision = payload.Revision
	c.boundary = payload.Boundary
	return nil
}

func (c *WatchRevisionCache) initLocked() {
	if c.objects == nil {
		c.objects = make(map[string]objectRecord)
	}
}

func (c *WatchRevisionCache) appendRevisionLocked(events []Event) {
	c.revision++
	for i := range events {
		events[i].Revision = c.revision
	}
	c.history = append(c.history, events...)
	c.trimHistoryLocked()
}

func (c *WatchRevisionCache) trimHistoryLocked() {
	if len(c.history) <= c.limits.MaxHistory {
		return
	}

	dropEnd := 0
	for dropEnd < len(c.history) && len(c.history)-dropEnd > c.limits.MaxHistory {
		droppedRevision := c.history[dropEnd].Revision
		dropEnd++
		for dropEnd < len(c.history) && c.history[dropEnd].Revision == droppedRevision {
			dropEnd++
		}
		// 按完整版本淘汰，保留边界始终指向最后一个被回收的版本。
		if droppedRevision > c.boundary {
			c.boundary = droppedRevision
		}
	}

	kept := make([]Event, len(c.history)-dropEnd)
	copy(kept, c.history[dropEnd:])
	c.history = kept
}

func (c *WatchRevisionCache) sinceLocked(cursor int64) (WatchBatch, error) {
	if cursor > c.revision {
		return WatchBatch{}, ErrRevisionAhead
	}
	if cursor < c.boundary {
		return WatchBatch{
			Resync:   true,
			Baseline: c.baselineLocked(),
			Bookmark: c.revision,
		}, nil
	}

	start := sort.Search(len(c.history), func(i int) bool {
		return c.history[i].Revision > cursor
	})
	events := make([]Event, 0, len(c.history)-start)
	for _, event := range c.history[start:] {
		events = append(events, cloneEvent(event))
	}
	bookmark := cursor
	if len(events) > 0 {
		bookmark = events[len(events)-1].Revision
	}
	return WatchBatch{Events: events, Bookmark: bookmark}, nil
}

func (c *WatchRevisionCache) baselineLocked() []Event {
	keys := make([]string, 0, len(c.objects))
	for key := range c.objects {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	baseline := make([]Event, 0, len(keys))
	for _, key := range keys {
		record := c.objects[key]
		baseline = append(baseline, Event{
			Revision: record.revision,
			Key:      key,
			Value:    cloneBytes(record.value),
		})
	}
	return baseline
}

func decodeSnapshot(data []byte) (snapshotPayload, error) {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return snapshotPayload{}, err
	}
	if envelope.Format != snapshotFormat || envelope.Version != snapshotFormatVersion || len(envelope.Payload) == 0 {
		return snapshotPayload{}, ErrStaleSnapshot
	}
	checksum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(checksum[:]) != envelope.Checksum {
		return snapshotPayload{}, ErrStaleSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return snapshotPayload{}, err
	}
	if err := validateSnapshotPayload(payload); err != nil {
		return snapshotPayload{}, err
	}
	return payload, nil
}

func validateSnapshotPayload(payload snapshotPayload) error {
	if payload.Revision < 0 || payload.Boundary < 0 || payload.Boundary > payload.Revision {
		return ErrStaleSnapshot
	}

	seen := make(map[string]bool, len(payload.Objects))
	for _, object := range payload.Objects {
		if isBlank(object.Key) || seen[object.Key] || object.Revision <= 0 || object.Revision > payload.Revision {
			return ErrStaleSnapshot
		}
		seen[object.Key] = true
	}

	lastRevision := int64(0)
	lastKey := ""
	for _, event := range payload.Events {
		if isBlank(event.Key) || event.Revision <= 0 || event.Revision > payload.Revision || event.Revision <= payload.Boundary {
			return ErrStaleSnapshot
		}
		if event.Revision < lastRevision || (event.Revision == lastRevision && event.Key < lastKey) {
			return ErrStaleSnapshot
		}
		lastRevision = event.Revision
		lastKey = event.Key
	}
	if len(payload.Events) > 0 && payload.Events[len(payload.Events)-1].Revision != payload.Revision {
		return ErrStaleSnapshot
	}
	return nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	result := make([]byte, len(value))
	copy(result, value)
	return result
}

func cloneEvent(event Event) Event {
	event.Value = cloneBytes(event.Value)
	return event
}
