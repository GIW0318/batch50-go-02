package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrBlankName 表示命名空间名或终结器名为空白。
	ErrBlankName = errors.New("blank name")
	// ErrDuplicateName 表示命名空间或终结器重复登记。
	ErrDuplicateName = errors.New("duplicate name")
	// ErrNamespaceNotFound 表示命名空间未登记。
	ErrNamespaceNotFound = errors.New("namespace not found")
	// ErrNamespaceLimit 表示命名空间数超过配置上限。
	ErrNamespaceLimit = errors.New("namespace limit exceeded")
	// ErrFinalizerLimit 表示单命名空间终结器数超过配置上限。
	ErrFinalizerLimit = errors.New("finalizer limit exceeded")
	// ErrChildLimit 表示子命名空间数超过配置上限。
	ErrChildLimit = errors.New("child limit exceeded")
	// ErrNamespaceGone 表示命名空间已进入删除流程，不再接受终结器登记。
	ErrNamespaceGone = errors.New("namespace already marked deleted")
	// ErrUnknownFinalizer 表示该终结器不在命名空间上。
	ErrUnknownFinalizer = errors.New("unknown finalizer")
	// ErrHasChildren 表示命名空间仍有子对象，不能强制清空。
	ErrHasChildren = errors.New("namespace still has children")
	// ErrSelfChild 表示把命名空间挂成自己的子对象。
	ErrSelfChild = errors.New("namespace cannot be its own child")
	// ErrBadSnapshot 表示快照损坏。
	ErrBadSnapshot = errors.New("bad snapshot")
)

// NamespacePhase 是命名空间的删除阶段。
type NamespacePhase string

const (
	// PhaseActive 表示命名空间正常存在。
	PhaseActive NamespacePhase = "Active"
	// PhaseTerminating 表示已标记删除但仍有阻塞项。
	PhaseTerminating NamespacePhase = "Terminating"
	// PhaseGone 表示已完成删除。
	PhaseGone NamespacePhase = "Gone"
)

// Finalizer 是挂在命名空间上的一个终结器，TimeoutAt 为零表示无时限。
type Finalizer struct {
	Name      string
	TimeoutAt int64
}

// NamespaceState 是单个命名空间的对外视图。
type NamespaceState struct {
	Name       string
	Phase      NamespacePhase
	Finalizers []string
	Children   []string
	Reason     string
}

// QueueLimits 约束命名空间、终结器与子对象规模。
type QueueLimits struct {
	MaxNamespaces int
	MaxFinalizers int
	MaxChildren   int
}

// NamespaceFinalizerQueue 管理待删除命名空间及其终结器队列。
type NamespaceFinalizerQueue struct {
	limits QueueLimits
}

// NewNamespaceFinalizerQueue 按上限构造队列。
func NewNamespaceFinalizerQueue(limits QueueLimits) *NamespaceFinalizerQueue {
	return &NamespaceFinalizerQueue{limits: limits}
}

// Register 登记一个命名空间。
func (q *NamespaceFinalizerQueue) Register(name string) error {
	return errNotImplemented
}

// MarkDeleted 把命名空间标记为待删除。
func (q *NamespaceFinalizerQueue) MarkDeleted(name string) (bool, error) {
	return false, errNotImplemented
}

// AddFinalizer 为命名空间登记一个终结器。
func (q *NamespaceFinalizerQueue) AddFinalizer(name, finalizer string) error {
	return errNotImplemented
}

// RemoveFinalizer 移除命名空间上的终结器。
func (q *NamespaceFinalizerQueue) RemoveFinalizer(name, finalizer string) error {
	return errNotImplemented
}

// AttachChild 声明父子级联关系。
func (q *NamespaceFinalizerQueue) AttachChild(parent, child string) error {
	return errNotImplemented
}

// Pending 返回仍待删除的命名空间。
func (q *NamespaceFinalizerQueue) Pending() []string {
	return nil
}

// BlockReason 返回命名空间当前无法删除的原因。
func (q *NamespaceFinalizerQueue) BlockReason(name string) (string, error) {
	return "", errNotImplemented
}

// Drain 移除全部终结器，返回移除条数。
func (q *NamespaceFinalizerQueue) Drain(name string) (int, error) {
	return 0, errNotImplemented
}

// Force 跳过等待直接清理，返回移除的终结器条数。
func (q *NamespaceFinalizerQueue) Force(name string) (int, error) {
	return 0, errNotImplemented
}

// Status 返回单个命名空间的视图。
func (q *NamespaceFinalizerQueue) Status(name string) (NamespaceState, error) {
	return NamespaceState{}, errNotImplemented
}

// Children 返回子命名空间。
func (q *NamespaceFinalizerQueue) Children(name string) ([]string, error) {
	return nil, errNotImplemented
}

// Snapshot 序列化命名空间、终结器与父子关系。
func (q *NamespaceFinalizerQueue) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 用快照整份替换当前状态。
func (q *NamespaceFinalizerQueue) Restore(data []byte) error {
	return errNotImplemented
}
