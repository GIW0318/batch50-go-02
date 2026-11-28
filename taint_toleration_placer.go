package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrBlankName 表示节点名、工作负载标识或参数为空白。
	ErrBlankName = errors.New("blank name")
	// ErrDuplicateObject 表示节点或工作负载重复登记。
	ErrDuplicateObject = errors.New("duplicate object")
	// ErrInvalidAmount 表示容量、请求量或权重不合法。
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrUnknownNode 表示节点未登记。
	ErrUnknownNode = errors.New("unknown node")
	// ErrUnknownWorkload 表示工作负载未登记或尚未放置。
	ErrUnknownWorkload = errors.New("unknown workload")
	// ErrNoFeasibleNode 表示没有可容纳该工作负载的节点。
	ErrNoFeasibleNode = errors.New("no feasible node")
	// ErrPlacerCapacity 表示节点数或工作负载数超过配置上限。
	ErrPlacerCapacity = errors.New("placer capacity exceeded")
	// ErrBadSnapshot 表示快照损坏。
	ErrBadSnapshot = errors.New("bad snapshot")
)

// TaintEffect 是污点的作用效果。
type TaintEffect string

const (
	// TaintNoSchedule 排斥新的放置。
	TaintNoSchedule TaintEffect = "NoSchedule"
	// TaintNoExecute 驱离不容忍该污点的负载。
	TaintNoExecute TaintEffect = "NoExecute"
)

// Taint 是节点上的一个污点，ExpiresAt 为零表示无时限。
type Taint struct {
	Key       string
	Value     string
	Effect    TaintEffect
	ExpiresAt int64
}

// Toleration 是工作负载对污点的容忍项，按键与效果匹配。
type Toleration struct {
	Key    string
	Effect TaintEffect
}

// Node 是可放置的节点及其容量与标签。
type Node struct {
	Name     string
	Capacity int
	Taints   []Taint
	Labels   map[string]string
}

// Workload 是待放置的工作负载及其请求量与偏好。
type Workload struct {
	ID        string
	Demand    int
	Tolerates []Toleration
	Prefer    map[string]string
}

// Usage 是节点的容量占用情况。
type Usage struct {
	Capacity  int
	Reserved  int
	Available int
}

// PlacerLimits 约束登记规模。
type PlacerLimits struct {
	MaxNodes     int
	MaxWorkloads int
}

// TaintTolerationPlacer 按污点容忍与剩余容量为工作负载选点。
type TaintTolerationPlacer struct {
	limits PlacerLimits
}

// NewTaintTolerationPlacer 按登记上限构造放置器。
func NewTaintTolerationPlacer(limits PlacerLimits) *TaintTolerationPlacer {
	return &TaintTolerationPlacer{limits: limits}
}

// AddNode 登记一个节点。
func (p *TaintTolerationPlacer) AddNode(node Node) error {
	return errNotImplemented
}

// AddWorkload 登记一个待放置的工作负载。
func (p *TaintTolerationPlacer) AddWorkload(workload Workload) error {
	return errNotImplemented
}

// Feasible 返回当前可容纳该负载的节点名。
func (p *TaintTolerationPlacer) Feasible(workloadID string) ([]string, error) {
	return nil, errNotImplemented
}

// Score 返回负载在指定节点上的打分。
func (p *TaintTolerationPlacer) Score(workloadID, nodeName string) (int, error) {
	return 0, errNotImplemented
}

// Place 为单个负载选出得分最高的节点并预留容量。
func (p *TaintTolerationPlacer) Place(workloadID string) (string, error) {
	return "", errNotImplemented
}

// PlaceBatch 为一组负载整批占位，任一失败则整批回滚。
func (p *TaintTolerationPlacer) PlaceBatch(workloadIDs []string) (map[string]string, error) {
	return nil, errNotImplemented
}

// Release 释放该负载占用的容量。
func (p *TaintTolerationPlacer) Release(workloadID string) error {
	return errNotImplemented
}

// SetPreference 设置标签偏好的权重。
func (p *TaintTolerationPlacer) SetPreference(key string, weight int) error {
	return errNotImplemented
}

// NodeUsage 返回节点的容量占用。
func (p *TaintTolerationPlacer) NodeUsage(nodeName string) (Usage, error) {
	return Usage{}, errNotImplemented
}

// Placed 返回当前已放置的负载与节点。
func (p *TaintTolerationPlacer) Placed() map[string]string {
	return nil
}

// Snapshot 序列化节点、负载与预留状态。
func (p *TaintTolerationPlacer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 用快照整份替换当前登记与预留。
func (p *TaintTolerationPlacer) Restore(data []byte) error {
	return errNotImplemented
}
