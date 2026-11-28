package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	limits RetentionLimits
}

// NewWatchRevisionCache 按容量上限构造缓存。
func NewWatchRevisionCache(limits RetentionLimits) *WatchRevisionCache {
	return &WatchRevisionCache{limits: limits}
}

// Put 写入单个对象并返回本次变更的版本。
func (c *WatchRevisionCache) Put(key string, value []byte) (int64, error) {
	return 0, errNotImplemented
}

// Delete 标记对象删除并返回本次变更的版本。
func (c *WatchRevisionCache) Delete(key string) (int64, error) {
	return 0, errNotImplemented
}

// Apply 在一批变更上分配同一版本。
func (c *WatchRevisionCache) Apply(mutations []Mutation) (int64, error) {
	return 0, errNotImplemented
}

// Get 读取对象当前值与其最后变更版本。
func (c *WatchRevisionCache) Get(key string) ([]byte, int64, bool) {
	return nil, 0, false
}

// List 返回所有存活对象的键与版本。
func (c *WatchRevisionCache) List() []ObjectMeta {
	return nil
}

// Revision 返回当前最新版本。
func (c *WatchRevisionCache) Revision() int64 {
	return 0
}

// Since 返回严格晚于游标的事件；窗口被裁剪到游标之后时要求重同步。
func (c *WatchRevisionCache) Since(cursor int64) (WatchBatch, error) {
	return WatchBatch{}, errNotImplemented
}

// Watch 在 Since 语义上限制单批事件条数。
func (c *WatchRevisionCache) Watch(from int64, limit int) (WatchBatch, error) {
	return WatchBatch{}, errNotImplemented
}

// Compact 回收指定版本及更早的事件，返回回收条数。
func (c *WatchRevisionCache) Compact(upTo int64) (int, error) {
	return 0, errNotImplemented
}

// Bookmark 返回可在无遗漏前提下继续拉取的版本。
func (c *WatchRevisionCache) Bookmark() int64 {
	return 0
}

// Snapshot 序列化对象、版本与事件窗口。
func (c *WatchRevisionCache) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 用快照整份替换当前状态。
func (c *WatchRevisionCache) Restore(data []byte) error {
	return errNotImplemented
}
