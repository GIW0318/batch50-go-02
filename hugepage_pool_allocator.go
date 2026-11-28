package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnsupportedSize reports a page size outside the supported tiers.
	ErrUnsupportedSize = errors.New("unsupported hugepage size")
	// ErrNoFreePages reports that no node can satisfy the request.
	ErrNoFreePages = errors.New("no free hugepages")
	// ErrDoubleRelease reports a second release of the same allocation.
	ErrDoubleRelease = errors.New("allocation already released")
	// ErrOvercommitCap reports an overcommit setting or reservation beyond the cap.
	ErrOvercommitCap = errors.New("overcommit cap exceeded")
	// ErrUnknownReservation reports a reservation identifier that is not tracked.
	ErrUnknownReservation = errors.New("unknown reservation")
	// ErrInvalidRequest reports malformed input that cannot be accounted for.
	ErrInvalidRequest = errors.New("invalid hugepage request")
	// ErrBadSnapshot reports a malformed or inconsistent pool snapshot.
	ErrBadSnapshot = errors.New("invalid hugepage pool snapshot")
)

// HugepageSize identifies a hugepage tier.
type HugepageSize int

// Supported hugepage tiers.
const (
	Size2MB HugepageSize = iota + 1
	Size1GB
)

const (
	minOvercommitPercent = 100
	maxOvercommitPercent = 400
)

// NodeCapacity describes the pages installed on one NUMA node.
type NodeCapacity struct {
	Node     int `json:"node"`
	Pages2MB int `json:"pages_2mb"`
	Pages1GB int `json:"pages_1gb"`
}

// PoolConfig carries the pool layout and policy.
type PoolConfig struct {
	Nodes             []NodeCapacity `json:"nodes"`
	CrossNodeFallback bool           `json:"cross_node_fallback"`
	OvercommitPercent int            `json:"overcommit_percent"`
	ReservationTTL    int64          `json:"reservation_ttl"`
}

// AllocResult describes one successful allocation.
type AllocResult struct {
	AllocID   string
	Size      HugepageSize
	Pages     int
	Node      int
	CrossNode bool
}

// PoolStats reports reservation and occupancy counters.
type PoolStats struct {
	Reserved2MB       int
	Reserved1GB       int
	InUse2MB          int
	InUse1GB          int
	OvercommitPercent int
}

type pageSegment struct {
	Node  int `json:"node"`
	Pages int `json:"pages"`
}

type reservationRecord struct {
	ID        string        `json:"id"`
	Size      HugepageSize  `json:"size"`
	Pages     int           `json:"pages"`
	Node      int           `json:"node"`
	Segments  []pageSegment `json:"segments"`
	CreatedAt int64         `json:"created_at"`
}

type allocationRecord struct {
	ID        string        `json:"id"`
	Size      HugepageSize  `json:"size"`
	Pages     int           `json:"pages"`
	Node      int           `json:"node"`
	CrossNode bool          `json:"cross_node"`
	Segments  []pageSegment `json:"segments"`
}

// HugepagePoolAllocator manages per-node hugepage pools.
type HugepagePoolAllocator struct {
	mu           sync.Mutex
	cfg          PoolConfig
	nodes        map[int]NodeCapacity
	nodeIDs      []int
	now          int64
	clockSet     bool
	reservations map[string]*reservationRecord
	allocations  map[string]*allocationRecord
	released     map[string]struct{}
}

// NewHugepagePoolAllocator builds a pool allocator from cfg.
func NewHugepagePoolAllocator(cfg PoolConfig) *HugepagePoolAllocator {
	normalized := normalizeConfig(cfg)
	p := &HugepagePoolAllocator{
		cfg:          normalized,
		nodes:        make(map[int]NodeCapacity, len(normalized.Nodes)),
		reservations: make(map[string]*reservationRecord),
		allocations:  make(map[string]*allocationRecord),
		released:     make(map[string]struct{}),
	}
	for _, node := range normalized.Nodes {
		p.nodes[node.Node] = node
		p.nodeIDs = append(p.nodeIDs, node.Node)
	}
	sort.Ints(p.nodeIDs)
	return p
}

// SetNow fixes the clock used for reservation expiry.
func (p *HugepagePoolAllocator) SetNow(now int64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.clockSet = true
	p.now = now
	p.expireLocked()
}

// Reserve records a reservation for pages on node.
func (p *HugepagePoolAllocator) Reserve(id string, size HugepageSize, pages, node int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if err := validateSize(size); err != nil {
		return err
	}
	if err := validatePages(pages); err != nil {
		return err
	}
	if !validID(id) {
		return ErrInvalidRequest
	}
	if _, ok := p.nodes[node]; !ok {
		return ErrNoFreePages
	}
	if _, ok := p.reservations[id]; ok {
		return ErrInvalidRequest
	}
	if err := p.checkOvercommitLocked(size, pages); err != nil {
		return err
	}

	segments, err := p.planSegmentsLocked(size, pages, node)
	if err != nil {
		return err
	}
	p.reservations[id] = &reservationRecord{
		ID:        id,
		Size:      size,
		Pages:     pages,
		Node:      node,
		Segments:  segments,
		CreatedAt: p.currentNowLocked(),
	}
	return nil
}

// CancelReservation drops an unused reservation.
func (p *HugepagePoolAllocator) CancelReservation(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if _, ok := p.reservations[id]; !ok {
		return ErrUnknownReservation
	}
	delete(p.reservations, id)
	return nil
}

// Allocate turns a reservation into an allocation.
func (p *HugepagePoolAllocator) Allocate(reservationID, allocID string, size HugepageSize, pages, node int) (AllocResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if err := validateSize(size); err != nil {
		return AllocResult{}, err
	}
	if err := validatePages(pages); err != nil {
		return AllocResult{}, err
	}
	if !validID(allocID) {
		return AllocResult{}, ErrInvalidRequest
	}
	reservation, ok := p.reservations[reservationID]
	if !ok {
		return AllocResult{}, ErrUnknownReservation
	}
	if reservation.Size != size || reservation.Pages != pages || reservation.Node != node {
		return AllocResult{}, ErrInvalidRequest
	}
	if _, ok := p.allocations[allocID]; ok {
		return AllocResult{}, ErrInvalidRequest
	}
	if _, ok := p.released[allocID]; ok {
		return AllocResult{}, ErrDoubleRelease
	}

	resultNode, crossNode := resultOrigin(reservation.Node, reservation.Segments)
	allocation := &allocationRecord{
		ID:        allocID,
		Size:      reservation.Size,
		Pages:     reservation.Pages,
		Node:      resultNode,
		CrossNode: crossNode,
		Segments:  cloneSegments(reservation.Segments),
	}
	delete(p.reservations, reservationID)
	p.allocations[allocID] = allocation
	return AllocResult{
		AllocID:   allocID,
		Size:      allocation.Size,
		Pages:     allocation.Pages,
		Node:      allocation.Node,
		CrossNode: allocation.CrossNode,
	}, nil
}

// Release returns an allocation to its original pool and node.
func (p *HugepagePoolAllocator) Release(allocID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if _, ok := p.allocations[allocID]; !ok {
		if _, released := p.released[allocID]; released {
			return ErrDoubleRelease
		}
		return ErrUnknownReservation
	}
	delete(p.allocations, allocID)
	p.released[allocID] = struct{}{}
	return nil
}

// NodeFree returns the free page count of a node for one tier.
func (p *HugepagePoolAllocator) NodeFree(node int, size HugepageSize) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if err := validateSize(size); err != nil {
		return 0
	}
	if _, ok := p.nodes[node]; !ok {
		return 0
	}
	return p.freeOnNodeLocked(node, size)
}

// Defrag compacts free page slots on a node and returns the moved count.
func (p *HugepagePoolAllocator) Defrag(node int) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if _, ok := p.nodes[node]; !ok {
		return 0
	}

	// The allocator accounts for pages per node, not per physical address.
	// Free slots already require no relocation, so a defrag is a stable no-op
	// with respect to reservations, allocations and free counts.
	return 0
}

// SetOvercommit changes the overcommit percentage within the hard cap.
func (p *HugepagePoolAllocator) SetOvercommit(percent int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	if percent < minOvercommitPercent || percent > maxOvercommitPercent {
		return ErrOvercommitCap
	}
	if !p.fitsOvercommitLocked(percent) {
		return ErrOvercommitCap
	}
	p.cfg.OvercommitPercent = percent
	return nil
}

// AllocStats snapshots the pool counters.
func (p *HugepagePoolAllocator) AllocStats() PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	stats := PoolStats{OvercommitPercent: p.cfg.OvercommitPercent}
	for _, reservation := range p.reservations {
		if reservation.Size == Size2MB {
			stats.Reserved2MB += reservation.Pages
		} else {
			stats.Reserved1GB += reservation.Pages
		}
	}
	for _, allocation := range p.allocations {
		if allocation.Size == Size2MB {
			stats.InUse2MB += allocation.Pages
		} else {
			stats.InUse1GB += allocation.Pages
		}
	}
	return stats
}

const poolSnapshotVersion = 1

type snapshotNodeFree struct {
	Node    int `json:"node"`
	Free2MB int `json:"free_2mb"`
	Free1GB int `json:"free_1gb"`
}

type poolSnapshotState struct {
	Version      int                  `json:"version"`
	Config       PoolConfig           `json:"config"`
	ClockSet     bool                 `json:"clock_set"`
	Now          int64                `json:"now"`
	Reservations []*reservationRecord `json:"reservations"`
	Allocations  []*allocationRecord  `json:"allocations"`
	Released     []string             `json:"released"`
	NodeFree     []snapshotNodeFree   `json:"node_free"`
}

type poolSnapshotEnvelope struct {
	Version int             `json:"version"`
	Digest  string          `json:"digest"`
	State   json.RawMessage `json:"state"`
}

// Snapshot serialises the pool state.
func (p *HugepagePoolAllocator) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.expireLocked()
	state := poolSnapshotState{
		Version:      poolSnapshotVersion,
		Config:       cloneConfig(p.cfg),
		ClockSet:     p.clockSet,
		Now:          p.currentNowLocked(),
		Reservations: make([]*reservationRecord, 0, len(p.reservations)),
		Allocations:  make([]*allocationRecord, 0, len(p.allocations)),
		Released:     make([]string, 0, len(p.released)),
		NodeFree:     make([]snapshotNodeFree, 0, len(p.nodes)),
	}

	reservationIDs := make([]string, 0, len(p.reservations))
	for id := range p.reservations {
		reservationIDs = append(reservationIDs, id)
	}
	sort.Strings(reservationIDs)
	for _, id := range reservationIDs {
		reservation := p.reservations[id]
		state.Reservations = append(state.Reservations, cloneReservation(reservation))
	}

	allocationIDs := make([]string, 0, len(p.allocations))
	for id := range p.allocations {
		allocationIDs = append(allocationIDs, id)
	}
	sort.Strings(allocationIDs)
	for _, id := range allocationIDs {
		state.Allocations = append(state.Allocations, cloneAllocation(p.allocations[id]))
	}

	for id := range p.released {
		state.Released = append(state.Released, id)
	}
	sort.Strings(state.Released)

	for _, node := range p.cfg.Nodes {
		state.NodeFree = append(state.NodeFree, snapshotNodeFree{
			Node:    node.Node,
			Free2MB: p.freeOnNodeLocked(node.Node, Size2MB),
			Free1GB: p.freeOnNodeLocked(node.Node, Size1GB),
		})
	}

	stateData, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(stateData)
	envelope := poolSnapshotEnvelope{
		Version: poolSnapshotVersion,
		Digest:  hex.EncodeToString(digest[:]),
		State:   json.RawMessage(stateData),
	}
	return json.Marshal(envelope)
}

// Restore loads a previously captured pool state.
func (p *HugepagePoolAllocator) Restore(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope poolSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != poolSnapshotVersion || !validDigest(envelope.Digest) || len(envelope.State) == 0 {
		return ErrBadSnapshot
	}
	digest := sha256.Sum256(envelope.State)
	if !bytes.Equal([]byte(envelope.Digest), []byte(hex.EncodeToString(digest[:]))) {
		return ErrBadSnapshot
	}

	var state poolSnapshotState
	if err := json.Unmarshal(envelope.State, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Version != poolSnapshotVersion {
		return ErrBadSnapshot
	}

	restored, err := p.buildRestoredState(state)
	if err != nil {
		return ErrBadSnapshot
	}
	p.cfg = restored.cfg
	p.nodes = restored.nodes
	p.nodeIDs = restored.nodeIDs
	p.clockSet = restored.clockSet
	p.now = restored.now
	p.reservations = restored.reservations
	p.allocations = restored.allocations
	p.released = restored.released
	return nil
}

type restoredPoolState struct {
	cfg          PoolConfig
	nodes        map[int]NodeCapacity
	nodeIDs      []int
	clockSet     bool
	now          int64
	reservations map[string]*reservationRecord
	allocations  map[string]*allocationRecord
	released     map[string]struct{}
}

func (p *HugepagePoolAllocator) buildRestoredState(state poolSnapshotState) (restoredPoolState, error) {
	if state.Config.OvercommitPercent < minOvercommitPercent || state.Config.OvercommitPercent > maxOvercommitPercent {
		return restoredPoolState{}, ErrBadSnapshot
	}
	if len(state.NodeFree) != len(state.Config.Nodes) {
		return restoredPoolState{}, ErrBadSnapshot
	}

	cfg := cloneConfig(state.Config)
	nodes := make(map[int]NodeCapacity, len(cfg.Nodes))
	nodeIDs := make([]int, 0, len(cfg.Nodes))
	for _, node := range cfg.Nodes {
		if node.Pages2MB < 0 || node.Pages1GB < 0 {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := nodes[node.Node]; exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		nodes[node.Node] = node
		nodeIDs = append(nodeIDs, node.Node)
	}
	sort.Ints(nodeIDs)

	reservations := make(map[string]*reservationRecord, len(state.Reservations))
	for _, reservation := range state.Reservations {
		if reservation == nil || !validID(reservation.ID) || reservation.Pages <= 0 || !isSupportedSize(reservation.Size) {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := nodes[reservation.Node]; !exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := reservations[reservation.ID]; exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if !validSegments(reservation.Segments, reservation.Pages, nodes) {
			return restoredPoolState{}, ErrBadSnapshot
		}
		reservations[reservation.ID] = cloneReservation(reservation)
	}

	allocations := make(map[string]*allocationRecord, len(state.Allocations))
	for _, allocation := range state.Allocations {
		if allocation == nil || !validID(allocation.ID) || allocation.Pages <= 0 || !isSupportedSize(allocation.Size) {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := nodes[allocation.Node]; !exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := allocations[allocation.ID]; exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if !validSegments(allocation.Segments, allocation.Pages, nodes) {
			return restoredPoolState{}, ErrBadSnapshot
		}
		allocations[allocation.ID] = cloneAllocation(allocation)
	}

	released := make(map[string]struct{}, len(state.Released))
	for _, id := range state.Released {
		if !validID(id) {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := released[id]; exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, active := allocations[id]; active {
			return restoredPoolState{}, ErrBadSnapshot
		}
		released[id] = struct{}{}
	}

	seenNodeFree := make(map[int]struct{}, len(state.NodeFree))
	for _, nodeFree := range state.NodeFree {
		if _, exists := nodes[nodeFree.Node]; !exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		if _, exists := seenNodeFree[nodeFree.Node]; exists {
			return restoredPoolState{}, ErrBadSnapshot
		}
		seenNodeFree[nodeFree.Node] = struct{}{}
		if freeOnNode(nodeFree.Node, Size2MB, reservations, allocations, nodes) != nodeFree.Free2MB ||
			freeOnNode(nodeFree.Node, Size1GB, reservations, allocations, nodes) != nodeFree.Free1GB {
			return restoredPoolState{}, ErrBadSnapshot
		}
	}

	result := restoredPoolState{
		cfg:          cfg,
		nodes:        nodes,
		nodeIDs:      nodeIDs,
		clockSet:     state.ClockSet,
		now:          state.Now,
		reservations: reservations,
		allocations:  allocations,
		released:     released,
	}
	for _, size := range []HugepageSize{Size2MB, Size1GB} {
		if int64(committed(result.reservations, result.allocations, size)) > overcommitLimit(cfg, size) {
			return restoredPoolState{}, ErrBadSnapshot
		}
	}
	return result, nil
}

func normalizeConfig(cfg PoolConfig) PoolConfig {
	nodes := make(map[int]NodeCapacity)
	for _, node := range cfg.Nodes {
		if node.Pages2MB < 0 {
			node.Pages2MB = 0
		}
		if node.Pages1GB < 0 {
			node.Pages1GB = 0
		}
		if existing, ok := nodes[node.Node]; ok {
			node.Pages2MB += existing.Pages2MB
			node.Pages1GB += existing.Pages1GB
		}
		nodes[node.Node] = node
	}
	cfg.Nodes = make([]NodeCapacity, 0, len(nodes))
	for _, node := range nodes {
		cfg.Nodes = append(cfg.Nodes, node)
	}
	sort.Slice(cfg.Nodes, func(i, j int) bool { return cfg.Nodes[i].Node < cfg.Nodes[j].Node })
	if cfg.OvercommitPercent < minOvercommitPercent {
		cfg.OvercommitPercent = minOvercommitPercent
	}
	if cfg.OvercommitPercent > maxOvercommitPercent {
		cfg.OvercommitPercent = maxOvercommitPercent
	}
	return cfg
}

func cloneConfig(cfg PoolConfig) PoolConfig {
	cfg.Nodes = append([]NodeCapacity(nil), cfg.Nodes...)
	return cfg
}

func validateSize(size HugepageSize) error {
	if !isSupportedSize(size) {
		return ErrUnsupportedSize
	}
	return nil
}

func isSupportedSize(size HugepageSize) bool {
	return size == Size2MB || size == Size1GB
}

func validatePages(pages int) error {
	if pages <= 0 {
		return ErrInvalidRequest
	}
	return nil
}

func validID(id string) bool {
	return strings.TrimSpace(id) != ""
}

func validDigest(digest string) bool {
	if len(digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func (p *HugepagePoolAllocator) currentNowLocked() int64 {
	if p.clockSet {
		return p.now
	}
	return time.Now().Unix()
}

func (p *HugepagePoolAllocator) expireLocked() {
	if p.cfg.ReservationTTL <= 0 {
		return
	}
	now := p.currentNowLocked()
	for id, reservation := range p.reservations {
		if exceedsTTL(now, reservation.CreatedAt, p.cfg.ReservationTTL) {
			delete(p.reservations, id)
		}
	}
}

func exceedsTTL(now, createdAt, ttl int64) bool {
	if ttl <= 0 || now <= createdAt {
		return false
	}
	return uint64(now)-uint64(createdAt) > uint64(ttl)
}

func (p *HugepagePoolAllocator) checkOvercommitLocked(size HugepageSize, pages int) error {
	committedPages := int64(committed(p.reservations, p.allocations, size))
	limit := overcommitLimit(p.cfg, size)
	if committedPages > limit || int64(pages) > limit-committedPages {
		return ErrOvercommitCap
	}
	return nil
}

func (p *HugepagePoolAllocator) fitsOvercommitLocked(percent int) bool {
	for _, size := range []HugepageSize{Size2MB, Size1GB} {
		if int64(committed(p.reservations, p.allocations, size)) > overcommitLimitForPercent(p.cfg, percent, size) {
			return false
		}
	}
	return true
}

func (p *HugepagePoolAllocator) planSegmentsLocked(size HugepageSize, pages, node int) ([]pageSegment, error) {
	segments := make([]pageSegment, 0, 2)
	remaining := pages

	localFree := p.freeOnNodeLocked(node, size)
	if localFree > 0 {
		taken := min(localFree, remaining)
		segments = append(segments, pageSegment{Node: node, Pages: taken})
		remaining -= taken
	}
	if remaining == 0 {
		return segments, nil
	}
	if !p.cfg.CrossNodeFallback && p.cfg.OvercommitPercent <= minOvercommitPercent {
		return nil, ErrNoFreePages
	}

	if p.cfg.CrossNodeFallback {
		for _, candidate := range p.nodeIDs {
			if candidate == node {
				continue
			}
			candidateFree := p.freeOnNodeLocked(candidate, size)
			if candidateFree <= 0 || remaining == 0 {
				continue
			}
			taken := min(candidateFree, remaining)
			segments = append(segments, pageSegment{Node: candidate, Pages: taken})
			remaining -= taken
		}
	}
	if remaining > 0 && p.cfg.OvercommitPercent > minOvercommitPercent {
		// Pages beyond the physical layout are permitted only by the
		// configured overcommit quota. They remain attributable to the
		// requested node so release and cancellation stay symmetric.
		segments = append(segments, pageSegment{Node: node, Pages: remaining})
		remaining = 0
	}
	if remaining > 0 {
		return nil, ErrNoFreePages
	}
	return segments, nil
}

func (p *HugepagePoolAllocator) freeOnNodeLocked(node int, size HugepageSize) int {
	return freeOnNode(node, size, p.reservations, p.allocations, p.nodes)
}

func freeOnNode(node int, size HugepageSize, reservations map[string]*reservationRecord, allocations map[string]*allocationRecord, nodes map[int]NodeCapacity) int {
	capacity := nodeCapacity(nodes[node], size)
	used := 0
	for _, reservation := range reservations {
		if reservation.Size != size {
			continue
		}
		used += segmentPagesOnNode(reservation.Segments, node)
	}
	for _, allocation := range allocations {
		if allocation.Size != size {
			continue
		}
		used += segmentPagesOnNode(allocation.Segments, node)
	}
	return capacity - used
}

func nodeCapacity(node NodeCapacity, size HugepageSize) int {
	if size == Size2MB {
		return node.Pages2MB
	}
	return node.Pages1GB
}

func segmentPagesOnNode(segments []pageSegment, node int) int {
	pages := 0
	for _, segment := range segments {
		if segment.Node == node {
			pages += segment.Pages
		}
	}
	return pages
}

func committed(reservations map[string]*reservationRecord, allocations map[string]*allocationRecord, size HugepageSize) int {
	total := 0
	for _, reservation := range reservations {
		if reservation.Size == size {
			total += reservation.Pages
		}
	}
	for _, allocation := range allocations {
		if allocation.Size == size {
			total += allocation.Pages
		}
	}
	return total
}

func overcommitLimit(cfg PoolConfig, size HugepageSize) int64 {
	return overcommitLimitForPercent(cfg, cfg.OvercommitPercent, size)
}

func overcommitLimitForPercent(cfg PoolConfig, percent int, size HugepageSize) int64 {
	var capacity int64
	for _, node := range cfg.Nodes {
		if size == Size2MB {
			capacity += int64(node.Pages2MB)
		} else {
			capacity += int64(node.Pages1GB)
		}
	}
	return capacity * int64(percent) / int64(minOvercommitPercent)
}

func resultOrigin(requestedNode int, segments []pageSegment) (int, bool) {
	if len(segments) == 0 {
		return requestedNode, false
	}
	for _, segment := range segments {
		if segment.Node != requestedNode {
			return segment.Node, true
		}
	}
	return requestedNode, false
}

func cloneSegments(segments []pageSegment) []pageSegment {
	return append([]pageSegment(nil), segments...)
}

func cloneReservation(reservation *reservationRecord) *reservationRecord {
	if reservation == nil {
		return nil
	}
	out := *reservation
	out.Segments = cloneSegments(reservation.Segments)
	return &out
}

func cloneAllocation(allocation *allocationRecord) *allocationRecord {
	if allocation == nil {
		return nil
	}
	out := *allocation
	out.Segments = cloneSegments(allocation.Segments)
	return &out
}

func validSegments(segments []pageSegment, pages int, nodes map[int]NodeCapacity) bool {
	running := 0
	for _, segment := range segments {
		if segment.Pages <= 0 {
			return false
		}
		if _, exists := nodes[segment.Node]; !exists {
			return false
		}
		running += segment.Pages
	}
	return running == pages
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
