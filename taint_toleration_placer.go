package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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
	mu          sync.RWMutex
	limits      PlacerLimits
	nodes       map[string]Node
	workloads   map[string]Workload
	reserved    map[string]int
	preferences map[string]int
	placed      map[string]string
}

// NewTaintTolerationPlacer 按登记上限构造放置器。
func NewTaintTolerationPlacer(limits PlacerLimits) *TaintTolerationPlacer {
	return &TaintTolerationPlacer{
		limits:      limits,
		nodes:       make(map[string]Node),
		workloads:   make(map[string]Workload),
		reserved:    make(map[string]int),
		preferences: make(map[string]int),
		placed:      make(map[string]string),
	}
}

// AddNode 登记一个节点。
func (p *TaintTolerationPlacer) AddNode(node Node) error {
	if strings.TrimSpace(node.Name) == "" {
		return ErrBlankName
	}
	if node.Capacity <= 0 {
		return ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.nodes[node.Name]; exists {
		return ErrDuplicateObject
	}
	if len(p.nodes) >= p.limits.MaxNodes {
		return ErrPlacerCapacity
	}

	p.nodes[node.Name] = cloneNode(node)
	p.reserved[node.Name] = 0
	return nil
}

// AddWorkload 登记一个待放置的工作负载。
func (p *TaintTolerationPlacer) AddWorkload(workload Workload) error {
	if strings.TrimSpace(workload.ID) == "" {
		return ErrBlankName
	}
	if workload.Demand <= 0 {
		return ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.workloads[workload.ID]; exists {
		return ErrDuplicateObject
	}
	if len(p.workloads) >= p.limits.MaxWorkloads {
		return ErrPlacerCapacity
	}

	p.workloads[workload.ID] = cloneWorkload(workload)
	return nil
}

// Feasible 返回当前可容纳该负载的节点名。
func (p *TaintTolerationPlacer) Feasible(workloadID string) ([]string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	workload, ok := p.workloads[workloadID]
	if !ok {
		return nil, ErrUnknownWorkload
	}

	return p.feasibleLocked(workload, time.Now().Unix()), nil
}

// Score 返回负载在指定节点上的打分。
func (p *TaintTolerationPlacer) Score(workloadID, nodeName string) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	workload, ok := p.workloads[workloadID]
	if !ok {
		return 0, ErrUnknownWorkload
	}
	node, ok := p.nodes[nodeName]
	if !ok {
		return 0, ErrUnknownNode
	}

	return p.scoreLocked(workload, node), nil
}

// Place 为单个负载选出得分最高的节点并预留容量。
func (p *TaintTolerationPlacer) Place(workloadID string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.workloads[workloadID]; !ok {
		return "", ErrUnknownWorkload
	}
	if _, ok := p.placed[workloadID]; ok {
		return "", ErrDuplicateObject
	}

	nodeName, ok := p.bestNodeLocked(p.workloads[workloadID], time.Now().Unix())
	if !ok {
		return "", ErrNoFeasibleNode
	}

	p.reserveLocked(workloadID, nodeName)
	return nodeName, nil
}

// PlaceBatch 为一组负载整批占位，任一失败则整批回滚。
func (p *TaintTolerationPlacer) PlaceBatch(workloadIDs []string) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	seen := make(map[string]struct{}, len(workloadIDs))
	for _, workloadID := range workloadIDs {
		if _, ok := p.workloads[workloadID]; !ok {
			return nil, ErrUnknownWorkload
		}
		if _, ok := p.placed[workloadID]; ok {
			return nil, ErrDuplicateObject
		}
		if _, ok := seen[workloadID]; ok {
			return nil, ErrDuplicateObject
		}
		seen[workloadID] = struct{}{}
	}

	result := make(map[string]string, len(workloadIDs))
	placedNow := make([]string, 0, len(workloadIDs))
	now := time.Now().Unix()
	for _, workloadID := range workloadIDs {
		nodeName, ok := p.bestNodeLocked(p.workloads[workloadID], now)
		if !ok {
			for i := len(placedNow) - 1; i >= 0; i-- {
				p.unreserveLocked(placedNow[i])
			}
			return nil, ErrNoFeasibleNode
		}

		p.reserveLocked(workloadID, nodeName)
		placedNow = append(placedNow, workloadID)
		result[workloadID] = nodeName
	}

	return result, nil
}

// Release 释放该负载占用的容量。
func (p *TaintTolerationPlacer) Release(workloadID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.placed[workloadID]; !ok {
		return ErrUnknownWorkload
	}
	p.unreserveLocked(workloadID)
	return nil
}

// SetPreference 设置标签偏好的权重。
func (p *TaintTolerationPlacer) SetPreference(key string, weight int) error {
	if strings.TrimSpace(key) == "" {
		return ErrBlankName
	}
	if weight <= 0 {
		return ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.preferences[key] = weight
	return nil
}

// NodeUsage 返回节点的容量占用。
func (p *TaintTolerationPlacer) NodeUsage(nodeName string) (Usage, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	node, ok := p.nodes[nodeName]
	if !ok {
		return Usage{}, ErrUnknownNode
	}
	reserved := p.reserved[nodeName]
	return Usage{
		Capacity:  node.Capacity,
		Reserved:  reserved,
		Available: node.Capacity - reserved,
	}, nil
}

// Placed 返回当前已放置的负载与节点。
func (p *TaintTolerationPlacer) Placed() map[string]string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	result := make(map[string]string, len(p.placed))
	for workloadID, nodeName := range p.placed {
		result[workloadID] = nodeName
	}
	return result
}

// Snapshot 序列化节点、负载与预留状态。
func (p *TaintTolerationPlacer) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	nodeNames := make([]string, 0, len(p.nodes))
	for name := range p.nodes {
		nodeNames = append(nodeNames, name)
	}
	sort.Strings(nodeNames)

	workloadIDs := make([]string, 0, len(p.workloads))
	for workloadID := range p.workloads {
		workloadIDs = append(workloadIDs, workloadID)
	}
	sort.Strings(workloadIDs)

	state := placerSnapshot{
		Version:     snapshotVersion,
		Nodes:       make([]Node, 0, len(nodeNames)),
		Workloads:   make([]Workload, 0, len(workloadIDs)),
		Preferences: copyIntMap(p.preferences),
		Reserved:    make(map[string]int, len(p.nodes)),
		Placed:      copyStringMap(p.placed),
	}
	for _, name := range nodeNames {
		state.Nodes = append(state.Nodes, cloneNode(p.nodes[name]))
		state.Reserved[name] = p.reserved[name]
	}
	for _, workloadID := range workloadIDs {
		state.Workloads = append(state.Workloads, cloneWorkload(p.workloads[workloadID]))
	}

	return json.Marshal(state)
}

// Restore 用快照整份替换当前登记与预留。
func (p *TaintTolerationPlacer) Restore(data []byte) error {
	var state placerSnapshot
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	nodes, workloads, preferences, reserved, placed, err := validateSnapshot(state, p.limits)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.nodes = nodes
	p.workloads = workloads
	p.reserved = reserved
	p.preferences = preferences
	p.placed = placed
	return nil
}

const snapshotVersion = 1

type placerSnapshot struct {
	Version     int               `json:"version"`
	Nodes       []Node            `json:"nodes"`
	Workloads   []Workload        `json:"workloads"`
	Preferences map[string]int    `json:"preferences"`
	Reserved    map[string]int    `json:"reserved"`
	Placed      map[string]string `json:"placed"`
}

func (p *TaintTolerationPlacer) feasibleLocked(workload Workload, now int64) []string {
	result := make([]string, 0)
	for name, node := range p.nodes {
		if !toleratesTaints(node.Taints, workload.Tolerates, now) {
			continue
		}
		if workload.Demand > node.Capacity-p.reserved[name] {
			continue
		}
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func (p *TaintTolerationPlacer) bestNodeLocked(workload Workload, now int64) (string, bool) {
	candidates := p.feasibleLocked(workload, now)
	if len(candidates) == 0 {
		return "", false
	}

	best := candidates[0]
	bestScore := p.scoreLocked(workload, p.nodes[best])
	for _, name := range candidates[1:] {
		score := p.scoreLocked(workload, p.nodes[name])
		if score > bestScore {
			best = name
			bestScore = score
		}
	}
	return best, true
}

func (p *TaintTolerationPlacer) scoreLocked(workload Workload, node Node) int {
	available := node.Capacity - p.reserved[node.Name]
	score := int(int64(available) * 100 / int64(node.Capacity))
	for key, wanted := range workload.Prefer {
		if nodeValue, ok := node.Labels[key]; ok && nodeValue == wanted {
			score += p.preferences[key]
		}
	}
	return score
}

func (p *TaintTolerationPlacer) reserveLocked(workloadID, nodeName string) {
	p.reserved[nodeName] += p.workloads[workloadID].Demand
	p.placed[workloadID] = nodeName
}

func (p *TaintTolerationPlacer) unreserveLocked(workloadID string) {
	nodeName := p.placed[workloadID]
	p.reserved[nodeName] -= p.workloads[workloadID].Demand
	delete(p.placed, workloadID)
}

func toleratesTaints(taints []Taint, tolerations []Toleration, now int64) bool {
	for _, taint := range taints {
		switch taint.Effect {
		case TaintNoSchedule:
			if !hasToleration(tolerations, taint) {
				return false
			}
		case TaintNoExecute:
			if taint.ExpiresAt != 0 && taint.ExpiresAt <= now {
				continue
			}
			if !hasToleration(tolerations, taint) {
				return false
			}
		}
	}
	return true
}

func hasToleration(tolerations []Toleration, taint Taint) bool {
	for _, toleration := range tolerations {
		if toleration.Key == taint.Key && toleration.Effect == taint.Effect {
			return true
		}
	}
	return false
}

func cloneNode(node Node) Node {
	cloned := node
	cloned.Taints = append([]Taint(nil), node.Taints...)
	if node.Labels != nil {
		cloned.Labels = copyStringMap(node.Labels)
	}
	return cloned
}

func cloneWorkload(workload Workload) Workload {
	cloned := workload
	cloned.Tolerates = append([]Toleration(nil), workload.Tolerates...)
	if workload.Prefer != nil {
		cloned.Prefer = copyStringMap(workload.Prefer)
	}
	return cloned
}

func copyStringMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func copyIntMap(source map[string]int) map[string]int {
	result := make(map[string]int, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func validateSnapshot(state placerSnapshot, limits PlacerLimits) (map[string]Node, map[string]Workload, map[string]int, map[string]int, map[string]string, error) {
	if len(state.Nodes) > limits.MaxNodes || len(state.Workloads) > limits.MaxWorkloads {
		return nil, nil, nil, nil, nil, ErrPlacerCapacity
	}

	nodes := make(map[string]Node, len(state.Nodes))
	for _, node := range state.Nodes {
		if strings.TrimSpace(node.Name) == "" || node.Capacity <= 0 {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := nodes[node.Name]; exists {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		nodes[node.Name] = cloneNode(node)
	}

	workloads := make(map[string]Workload, len(state.Workloads))
	for _, workload := range state.Workloads {
		if strings.TrimSpace(workload.ID) == "" || workload.Demand <= 0 {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := workloads[workload.ID]; exists {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		workloads[workload.ID] = cloneWorkload(workload)
	}

	preferences := make(map[string]int, len(state.Preferences))
	for key, weight := range state.Preferences {
		if strings.TrimSpace(key) == "" || weight <= 0 {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		preferences[key] = weight
	}

	reserved := make(map[string]int, len(nodes))
	for name := range nodes {
		amount, exists := state.Reserved[name]
		if !exists {
			continue
		}
		if amount < 0 || amount > nodes[name].Capacity {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		reserved[name] = amount
	}
	for name := range state.Reserved {
		if _, exists := nodes[name]; !exists {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
	}

	placed := make(map[string]string, len(state.Placed))
	expected := make(map[string]int, len(nodes))
	for workloadID, nodeName := range state.Placed {
		workload, workloadExists := workloads[workloadID]
		node, nodeExists := nodes[nodeName]
		if !workloadExists || !nodeExists {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		if workload.Demand > node.Capacity-expected[nodeName] {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
		expected[nodeName] += workload.Demand
		placed[workloadID] = nodeName
	}
	for name := range nodes {
		if reserved[name] != expected[name] {
			return nil, nil, nil, nil, nil, ErrBadSnapshot
		}
	}

	return nodes, workloads, preferences, reserved, placed, nil
}
