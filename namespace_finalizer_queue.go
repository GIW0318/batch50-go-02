package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

var (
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
	mu         sync.Mutex
	limits     QueueLimits
	namespaces map[string]*namespaceEntry
}

type namespaceEntry struct {
	name       string
	phase      NamespacePhase
	finalizers map[string]struct{}
	children   map[string]struct{}
}

const snapshotVersion = 1

type queueSnapshot struct {
	Version    int                 `json:"version"`
	Namespaces []namespaceSnapshot `json:"namespaces"`
}

type namespaceSnapshot struct {
	Name       string         `json:"name"`
	Phase      NamespacePhase `json:"phase"`
	Finalizers []string       `json:"finalizers"`
	Children   []string       `json:"children"`
}

// NewNamespaceFinalizerQueue 按上限构造队列。
func NewNamespaceFinalizerQueue(limits QueueLimits) *NamespaceFinalizerQueue {
	return &NamespaceFinalizerQueue{
		limits:     limits,
		namespaces: make(map[string]*namespaceEntry),
	}
}

// Register 登记一个命名空间。
func (q *NamespaceFinalizerQueue) Register(name string) error {
	if isBlank(name) {
		return ErrBlankName
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.ensureInitializedLocked()
	if _, exists := q.namespaces[name]; exists {
		return ErrDuplicateName
	}
	if len(q.namespaces) >= q.limits.MaxNamespaces {
		return ErrNamespaceLimit
	}

	q.namespaces[name] = newNamespaceEntry(name)
	return nil
}

// MarkDeleted 把命名空间标记为待删除。
func (q *NamespaceFinalizerQueue) MarkDeleted(name string) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return false, err
	}
	if ns.phase != PhaseActive {
		return false, nil
	}

	ns.phase = PhaseTerminating
	q.reconcileLocked(ns)
	return true, nil
}

// AddFinalizer 为命名空间登记一个终结器。
func (q *NamespaceFinalizerQueue) AddFinalizer(name, finalizer string) error {
	if isBlank(finalizer) {
		return ErrBlankName
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return err
	}
	if ns.phase != PhaseActive {
		return ErrNamespaceGone
	}
	if _, exists := ns.finalizers[finalizer]; exists {
		return ErrDuplicateName
	}
	if len(ns.finalizers) >= q.limits.MaxFinalizers {
		return ErrFinalizerLimit
	}

	ns.finalizers[finalizer] = struct{}{}
	return nil
}

// RemoveFinalizer 移除命名空间上的终结器。
func (q *NamespaceFinalizerQueue) RemoveFinalizer(name, finalizer string) error {
	if isBlank(finalizer) {
		return ErrBlankName
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return err
	}
	if _, exists := ns.finalizers[finalizer]; !exists {
		return ErrUnknownFinalizer
	}

	delete(ns.finalizers, finalizer)
	q.reconcileLocked(ns)
	return nil
}

// AttachChild 声明父子级联关系。
func (q *NamespaceFinalizerQueue) AttachChild(parent, child string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	parentNS, err := q.lookupLocked(parent)
	if err != nil {
		return err
	}
	childNS, err := q.lookupLocked(child)
	if err != nil {
		return err
	}
	if parent == child {
		return ErrSelfChild
	}
	if parentNS.phase == PhaseGone || childNS.phase == PhaseGone {
		return ErrNamespaceGone
	}
	if _, exists := parentNS.children[child]; exists {
		return nil
	}
	if len(parentNS.children) >= q.limits.MaxChildren {
		return ErrChildLimit
	}

	parentNS.children[child] = struct{}{}
	return nil
}

// Pending 返回仍待删除的命名空间。
func (q *NamespaceFinalizerQueue) Pending() []string {
	q.mu.Lock()
	defer q.mu.Unlock()

	pending := make([]string, 0)
	for name, ns := range q.namespaces {
		if ns.phase == PhaseTerminating {
			pending = append(pending, name)
		}
	}
	sort.Strings(pending)
	return pending
}

// BlockReason 返回命名空间当前无法删除的原因。
func (q *NamespaceFinalizerQueue) BlockReason(name string) (string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return "", err
	}
	return q.blockReasonLocked(ns), nil
}

// Drain 移除全部终结器，返回移除条数。
func (q *NamespaceFinalizerQueue) Drain(name string) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return 0, err
	}

	removed := len(ns.finalizers)
	clear(ns.finalizers)
	q.reconcileLocked(ns)
	return removed, nil
}

// Force 跳过等待直接清理，返回移除的终结器条数。
func (q *NamespaceFinalizerQueue) Force(name string) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return 0, err
	}
	if len(ns.children) > 0 {
		return 0, ErrHasChildren
	}
	if ns.phase == PhaseGone {
		return 0, nil
	}

	removed := len(ns.finalizers)
	clear(ns.finalizers)
	ns.phase = PhaseTerminating
	q.reconcileLocked(ns)
	return removed, nil
}

// Status 返回单个命名空间的视图。
func (q *NamespaceFinalizerQueue) Status(name string) (NamespaceState, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return NamespaceState{}, err
	}

	return NamespaceState{
		Name:       ns.name,
		Phase:      ns.phase,
		Finalizers: sortedNames(ns.finalizers),
		Children:   sortedNames(ns.children),
		Reason:     q.blockReasonLocked(ns),
	}, nil
}

// Children 返回子命名空间。
func (q *NamespaceFinalizerQueue) Children(name string) ([]string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	ns, err := q.lookupLocked(name)
	if err != nil {
		return nil, err
	}
	return sortedNames(ns.children), nil
}

// Snapshot 序列化命名空间、终结器与父子关系。
func (q *NamespaceFinalizerQueue) Snapshot() ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	names := make([]string, 0, len(q.namespaces))
	for name := range q.namespaces {
		names = append(names, name)
	}
	sort.Strings(names)

	snapshot := queueSnapshot{
		Version:    snapshotVersion,
		Namespaces: make([]namespaceSnapshot, 0, len(names)),
	}
	for _, name := range names {
		ns := q.namespaces[name]
		snapshot.Namespaces = append(snapshot.Namespaces, namespaceSnapshot{
			Name:       ns.name,
			Phase:      ns.phase,
			Finalizers: sortedNames(ns.finalizers),
			Children:   sortedNames(ns.children),
		})
	}

	return json.Marshal(snapshot)
}

// Restore 用快照整份替换当前状态。
func (q *NamespaceFinalizerQueue) Restore(data []byte) error {
	var snapshot queueSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion || snapshot.Namespaces == nil {
		return ErrBadSnapshot
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.ensureInitializedLocked()
	if len(snapshot.Namespaces) > q.limits.MaxNamespaces {
		return ErrBadSnapshot
	}

	restored := make(map[string]*namespaceEntry, len(snapshot.Namespaces))
	for _, saved := range snapshot.Namespaces {
		if isBlank(saved.Name) {
			return ErrBadSnapshot
		}
		if _, exists := restored[saved.Name]; exists {
			return ErrBadSnapshot
		}
		if !validPhase(saved.Phase) {
			return ErrBadSnapshot
		}
		if len(saved.Finalizers) > q.limits.MaxFinalizers || len(saved.Children) > q.limits.MaxChildren {
			return ErrBadSnapshot
		}

		ns := newNamespaceEntry(saved.Name)
		ns.phase = saved.Phase
		for _, finalizer := range saved.Finalizers {
			if isBlank(finalizer) {
				return ErrBadSnapshot
			}
			if _, exists := ns.finalizers[finalizer]; exists {
				return ErrBadSnapshot
			}
			ns.finalizers[finalizer] = struct{}{}
		}
		for _, child := range saved.Children {
			if isBlank(child) {
				return ErrBadSnapshot
			}
			if _, exists := ns.children[child]; exists {
				return ErrBadSnapshot
			}
			ns.children[child] = struct{}{}
		}
		if ns.phase == PhaseGone && (len(ns.finalizers) > 0 || len(ns.children) > 0) {
			return ErrBadSnapshot
		}
		if ns.phase == PhaseTerminating && len(ns.finalizers) == 0 && len(ns.children) == 0 {
			return ErrBadSnapshot
		}
		restored[saved.Name] = ns
	}

	for _, ns := range restored {
		for child := range ns.children {
			childNS, exists := restored[child]
			if !exists || child == ns.name || childNS.phase == PhaseGone {
				return ErrBadSnapshot
			}
		}
	}

	q.namespaces = restored
	return nil
}

func newNamespaceEntry(name string) *namespaceEntry {
	return &namespaceEntry{
		name:       name,
		phase:      PhaseActive,
		finalizers: make(map[string]struct{}),
		children:   make(map[string]struct{}),
	}
}

func (q *NamespaceFinalizerQueue) ensureInitializedLocked() {
	if q.namespaces == nil {
		q.namespaces = make(map[string]*namespaceEntry)
	}
}

func (q *NamespaceFinalizerQueue) lookupLocked(name string) (*namespaceEntry, error) {
	q.ensureInitializedLocked()
	ns, exists := q.namespaces[name]
	if !exists {
		return nil, ErrNamespaceNotFound
	}
	return ns, nil
}

func (q *NamespaceFinalizerQueue) blockReasonLocked(ns *namespaceEntry) string {
	if len(ns.finalizers) > 0 {
		return "finalizer:" + sortedNames(ns.finalizers)[0]
	}
	if len(ns.children) > 0 {
		return "children:" + sortedNames(ns.children)[0]
	}
	return ""
}

// reconcileLocked 完成所有已满足条件的删除，并把 Gone 从父对象的待处理子项中移除。
func (q *NamespaceFinalizerQueue) reconcileLocked(ns *namespaceEntry) {
	if ns.phase != PhaseTerminating || len(ns.finalizers) > 0 || len(ns.children) > 0 {
		return
	}

	queue := []*namespaceEntry{ns}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current.phase != PhaseTerminating || len(current.finalizers) > 0 || len(current.children) > 0 {
			continue
		}

		current.phase = PhaseGone
		for _, parent := range q.namespaces {
			if parent == current || parent.phase == PhaseGone {
				continue
			}
			if _, exists := parent.children[current.name]; !exists {
				continue
			}

			delete(parent.children, current.name)
			if parent.phase == PhaseTerminating && len(parent.finalizers) == 0 && len(parent.children) == 0 {
				queue = append(queue, parent)
			}
		}
	}
}

func sortedNames(names map[string]struct{}) []string {
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validPhase(phase NamespacePhase) bool {
	switch phase {
	case PhaseActive, PhaseTerminating, PhaseGone:
		return true
	default:
		return false
	}
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("multiple json values")
		}
		return err
	}
	return nil
}
