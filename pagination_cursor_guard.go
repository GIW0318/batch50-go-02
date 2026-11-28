package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	ErrBlankDataset     = errors.New("dataset is required")
	ErrInvalidPageSize  = errors.New("page size must be positive")
	ErrInvalidVersion   = errors.New("dataset version must be positive")
	ErrInvalidPageLimit = errors.New("page limit must be positive")
	ErrUnknownCursor    = errors.New("cursor not found")
	ErrForeignDataset   = errors.New("cursor belongs to another dataset")
	ErrStaleSnapshot    = errors.New("cursor snapshot is no longer active")
	ErrCursorVersion    = errors.New("cursor version does not match")
	ErrCursorRegression = errors.New("cursor moved backwards")
	ErrCursorDuplicate  = errors.New("cursor was already advanced")
	ErrPageMismatch     = errors.New("page does not match the issued cursor")
	ErrPageSkip         = errors.New("page index skipped")
	ErrPageLimit        = errors.New("page limit reached")
	ErrItemLimit        = errors.New("item limit reached")
	ErrBlankItemKey     = errors.New("item key is required")
	ErrBadSnapshot      = errors.New("invalid cursor snapshot")
)

// Options 描述一次分页采集的版本与上限。
type Options struct {
	Version  int64
	Snapshot int64
	PageSize int
	MaxPages int
	MaxItems int
}

// Cursor 绑定数据集、版本与快照号。
type Cursor struct {
	ID       string
	Dataset  string
	Version  int64
	Snapshot int64
	Index    int
}

// Item 是采集到的一条记录。
type Item struct {
	Key   string
	Value string
}

// Page 是待确认的一页。
type Page struct {
	ID     string
	Cursor string
	Index  int
	Items  []Item
}

// Added 是一页的接收结果。
type Added struct {
	Page       int
	Items      int
	Duplicates int
}

// Stats 是当前采集任务的计数。
type Stats struct {
	Pages      int
	Items      int
	Duplicates int
	NextIndex  int
	Confirmed  int
}

type pageState struct {
	id       string
	cursor   string
	index    int
	pageSize int
}

type acceptedPage struct {
	id            string
	cursor        string
	index         int
	pageSize      int
	originalCount int
	items         []Item
}

type taskState struct {
	id       string
	dataset  string
	version  int64
	snapshot int64

	pageSize int
	maxPages int
	maxItems int

	pages      int
	items      int
	duplicates int
	confirmed  int
	nextIndex  int

	pending      *pageState
	accepted     map[int]*acceptedPage
	acceptedByID map[string]*acceptedPage
	itemPages    map[string]int
	pageSeq      int
}

// PaginationCursorGuard 是同一次分页采集的游标与已确认进度。
type PaginationCursorGuard struct {
	mu      sync.Mutex
	seq     int
	current *taskState
	tasks   map[string]*taskState
}

var cursorSequence atomic.Uint64

func NewPaginationCursorGuard() *PaginationCursorGuard {
	return &PaginationCursorGuard{tasks: make(map[string]*taskState)}
}

func (g *PaginationCursorGuard) Open(dataset string, opts Options) (Cursor, error) {
	dataset = strings.TrimSpace(dataset)
	if dataset == "" {
		return Cursor{}, ErrBlankDataset
	}
	if opts.PageSize <= 0 {
		return Cursor{}, ErrInvalidPageSize
	}
	if opts.Version <= 0 {
		return Cursor{}, ErrInvalidVersion
	}
	if opts.MaxPages <= 0 {
		return Cursor{}, ErrInvalidPageLimit
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.tasks == nil {
		g.tasks = make(map[string]*taskState)
	}
	g.seq++
	task := &taskState{
		id:           fmt.Sprintf("cursor-%d", cursorSequence.Add(1)),
		dataset:      dataset,
		version:      opts.Version,
		snapshot:     opts.Snapshot,
		pageSize:     opts.PageSize,
		maxPages:     opts.MaxPages,
		maxItems:     opts.MaxItems,
		nextIndex:    1,
		accepted:     make(map[int]*acceptedPage),
		acceptedByID: make(map[string]*acceptedPage),
		itemPages:    make(map[string]int),
	}
	if task.maxItems < 0 {
		task.maxItems = 0
	}

	g.tasks[task.id] = task
	g.current = task
	return Cursor{
		ID:       task.id,
		Dataset:  task.dataset,
		Version:  task.version,
		Snapshot: task.snapshot,
		Index:    0,
	}, nil
}

func (g *PaginationCursorGuard) Next(cursor string) (Page, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	task, err := g.activeTask(cursor)
	if err != nil {
		return Page{}, err
	}
	if task.pending != nil {
		return pageFromState(task.pending), nil
	}
	if task.nextIndex > task.maxPages {
		return Page{}, ErrPageLimit
	}

	task.pageSeq++
	pending := &pageState{
		id:       fmt.Sprintf("%s/page/%d/%d", task.id, task.nextIndex, task.pageSeq),
		cursor:   task.id,
		index:    task.nextIndex,
		pageSize: task.pageSize,
	}
	task.pending = pending
	return pageFromState(pending), nil
}

func (g *PaginationCursorGuard) Accept(page Page) (Added, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	task, err := g.activeTask(page.Cursor)
	if err != nil {
		return Added{}, err
	}

	if accepted := task.acceptedByID[page.ID]; accepted != nil {
		if page.Index != accepted.index || page.Cursor != accepted.cursor {
			return Added{}, ErrPageMismatch
		}
		return Added{
			Page:       accepted.index,
			Items:      0,
			Duplicates: len(page.Items),
		}, nil
	}

	expected := task.nextIndex
	if task.pending != nil {
		expected = task.pending.index
	}
	if page.Index > expected {
		return Added{}, ErrPageSkip
	}
	if page.Index < expected {
		if task.confirmed > 0 && page.Index == task.confirmed {
			return Added{}, ErrCursorDuplicate
		}
		return Added{}, ErrCursorRegression
	}
	if task.pending == nil || page.ID != task.pending.id || page.Cursor != task.pending.cursor {
		return Added{}, ErrPageMismatch
	}

	for _, item := range page.Items {
		if strings.TrimSpace(item.Key) == "" {
			return Added{}, ErrBlankItemKey
		}
	}

	seen := make(map[string]struct{}, len(page.Items))
	newKeys := make([]string, 0, len(page.Items))
	duplicates := 0
	for _, item := range page.Items {
		_, alreadyStored := task.itemPages[item.Key]
		_, alreadySeen := seen[item.Key]
		if alreadyStored || alreadySeen {
			duplicates++
			continue
		}
		seen[item.Key] = struct{}{}
		newKeys = append(newKeys, item.Key)
	}
	if task.maxItems > 0 && task.items+len(newKeys) > task.maxItems {
		return Added{}, ErrItemLimit
	}

	items := append([]Item(nil), page.Items...)
	for _, key := range newKeys {
		task.itemPages[key] = page.Index
	}
	task.items += len(newKeys)
	task.duplicates += duplicates

	accepted := &acceptedPage{
		id:            page.ID,
		cursor:        page.Cursor,
		index:         page.Index,
		pageSize:      task.pending.pageSize,
		originalCount: len(items),
		items:         items,
	}
	task.accepted[page.Index] = accepted
	task.acceptedByID[page.ID] = accepted
	task.pages++
	task.confirmed = page.Index
	task.nextIndex = task.confirmed + 1
	task.pending = nil

	return Added{
		Page:       page.Index,
		Items:      len(newKeys),
		Duplicates: duplicates,
	}, nil
}

func (g *PaginationCursorGuard) Validate(cursor string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := g.activeTask(cursor)
	return err
}

// Resume 丢弃未确认页，从最后已确认页之后继续。快照换代后可以把旧游标的
// 已确认进度迁移到当前世代，避免从第一页重新采集。
func (g *PaginationCursorGuard) Resume(cursor string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	source := g.tasks[cursor]
	if source == nil {
		return ErrUnknownCursor
	}
	target := g.current
	if target == nil || source.dataset != target.dataset {
		return ErrForeignDataset
	}
	if source.version != target.version {
		return ErrCursorVersion
	}
	if source == target && target.confirmed == 0 {
		source = g.previousGeneration(target)
	}

	if source != nil && source.confirmed > target.confirmed {
		copyProgress(target, source)
	}
	target.pending = nil
	target.nextIndex = target.confirmed + 1
	return nil
}

func (g *PaginationCursorGuard) previousGeneration(target *taskState) *taskState {
	var best *taskState
	for _, candidate := range g.tasks {
		if candidate == target || candidate.dataset != target.dataset ||
			candidate.version != target.version || candidate.snapshot == target.snapshot ||
			candidate.confirmed == 0 {
			continue
		}
		if best == nil || candidate.confirmed > best.confirmed ||
			candidate.confirmed == best.confirmed && candidate.snapshot > best.snapshot {
			best = candidate
		}
	}
	return best
}

func (g *PaginationCursorGuard) SetPageSize(n int) error {
	if n <= 0 {
		return ErrInvalidPageSize
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil {
		g.current.pageSize = n
	}
	return nil
}

func (g *PaginationCursorGuard) SetMaxPages(n int) error {
	if n <= 0 {
		return ErrInvalidPageLimit
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil {
		g.current.maxPages = n
	}
	return nil
}

func (g *PaginationCursorGuard) Complete() bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.current == nil || g.current.confirmed == 0 {
		return false
	}
	last := g.current.accepted[g.current.confirmed]
	return last != nil && last.originalCount < last.pageSize
}

func (g *PaginationCursorGuard) Stats() Stats {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.current == nil {
		return Stats{}
	}
	return Stats{
		Pages:      g.current.pages,
		Items:      g.current.items,
		Duplicates: g.current.duplicates,
		NextIndex:  g.current.nextIndex,
		Confirmed:  g.current.confirmed,
	}
}

const (
	snapshotMagic  = "gsb/batch50-go-data-crawl-03/pagination-cursor-guard"
	snapshotFormat = 1
)

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Format   int             `json:"format"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type diskState struct {
	Seq     int        `json:"seq"`
	Current string     `json:"current"`
	Tasks   []diskTask `json:"tasks"`
}

type diskTask struct {
	ID        string         `json:"id"`
	Dataset   string         `json:"dataset"`
	Version   int64          `json:"version"`
	Snapshot  int64          `json:"snapshot"`
	PageSize  int            `json:"page_size"`
	MaxPages  int            `json:"max_pages"`
	MaxItems  int            `json:"max_items"`
	Pages     int            `json:"pages"`
	Items     int            `json:"items"`
	Dups      int            `json:"duplicates"`
	Confirmed int            `json:"confirmed"`
	NextIndex int            `json:"next_index"`
	PageSeq   int            `json:"page_seq"`
	Pending   *diskPage      `json:"pending,omitempty"`
	Accepted  []diskPage     `json:"accepted"`
	ItemPages map[string]int `json:"item_pages"`
}

type diskPage struct {
	ID            string `json:"id"`
	Cursor        string `json:"cursor"`
	Index         int    `json:"index"`
	PageSize      int    `json:"page_size"`
	OriginalCount int    `json:"original_count"`
	Items         []Item `json:"items,omitempty"`
}

func (g *PaginationCursorGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state := diskState{Seq: g.seq, Tasks: make([]diskTask, 0, len(g.tasks))}
	if g.current != nil {
		state.Current = g.current.id
	}

	ids := make([]string, 0, len(g.tasks))
	for id := range g.tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		state.Tasks = append(state.Tasks, snapshotTask(g.tasks[id]))
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Format:   snapshotFormat,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payload,
	}
	return json.Marshal(envelope)
}

func (g *PaginationCursorGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	tasks, current, seq, err := restoreState(data)
	if err != nil {
		return ErrBadSnapshot
	}
	g.tasks = tasks
	g.current = current
	g.seq = seq
	return nil
}

func (g *PaginationCursorGuard) activeTask(cursor string) (*taskState, error) {
	task := g.tasks[cursor]
	if task == nil {
		return nil, ErrUnknownCursor
	}
	if g.current == nil {
		return nil, ErrUnknownCursor
	}
	if task.dataset != g.current.dataset {
		return nil, ErrForeignDataset
	}
	if task == g.current {
		return task, nil
	}
	if task.snapshot != g.current.snapshot {
		return nil, ErrStaleSnapshot
	}
	if task.version != g.current.version {
		return nil, ErrCursorVersion
	}
	return nil, ErrStaleSnapshot
}

func pageFromState(state *pageState) Page {
	return Page{ID: state.id, Cursor: state.cursor, Index: state.index}
}

func copyProgress(target, source *taskState) {
	target.accepted = make(map[int]*acceptedPage, len(source.accepted))
	target.acceptedByID = make(map[string]*acceptedPage, len(source.accepted))
	for index, page := range source.accepted {
		copied := &acceptedPage{
			id:            page.id,
			cursor:        target.id,
			index:         page.index,
			pageSize:      page.pageSize,
			originalCount: page.originalCount,
			items:         append([]Item(nil), page.items...),
		}
		target.accepted[index] = copied
		target.acceptedByID[copied.id] = copied
	}
	target.itemPages = make(map[string]int, len(source.itemPages))
	for key, index := range source.itemPages {
		target.itemPages[key] = index
	}
	target.pages = source.pages
	target.items = source.items
	target.duplicates = source.duplicates
	target.confirmed = source.confirmed
	target.nextIndex = source.confirmed + 1
	if source.pageSeq > target.pageSeq {
		target.pageSeq = source.pageSeq
	}
}

func snapshotTask(task *taskState) diskTask {
	result := diskTask{
		ID:        task.id,
		Dataset:   task.dataset,
		Version:   task.version,
		Snapshot:  task.snapshot,
		PageSize:  task.pageSize,
		MaxPages:  task.maxPages,
		MaxItems:  task.maxItems,
		Pages:     task.pages,
		Items:     task.items,
		Dups:      task.duplicates,
		Confirmed: task.confirmed,
		NextIndex: task.nextIndex,
		PageSeq:   task.pageSeq,
		Accepted:  make([]diskPage, 0, len(task.accepted)),
		ItemPages: make(map[string]int, len(task.itemPages)),
	}
	if task.pending != nil {
		result.Pending = &diskPage{
			ID:       task.pending.id,
			Cursor:   task.pending.cursor,
			Index:    task.pending.index,
			PageSize: task.pending.pageSize,
		}
	}
	indexes := make([]int, 0, len(task.accepted))
	for index := range task.accepted {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		page := task.accepted[index]
		result.Accepted = append(result.Accepted, diskPage{
			ID:            page.id,
			Cursor:        page.cursor,
			Index:         page.index,
			PageSize:      page.pageSize,
			OriginalCount: page.originalCount,
			Items:         append([]Item(nil), page.items...),
		})
	}
	for key, index := range task.itemPages {
		result.ItemPages[key] = index
	}
	return result
}

func restoreState(data []byte) (map[string]*taskState, *taskState, int, error) {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, nil, 0, ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Format != snapshotFormat || len(envelope.Payload) == 0 {
		return nil, nil, 0, ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return nil, nil, 0, ErrBadSnapshot
	}

	var state diskState
	if err := json.Unmarshal(envelope.Payload, &state); err != nil {
		return nil, nil, 0, ErrBadSnapshot
	}
	if state.Seq < 0 || len(state.Tasks) == 0 && state.Current != "" {
		return nil, nil, 0, ErrBadSnapshot
	}
	if len(state.Tasks) == 0 {
		return make(map[string]*taskState), nil, state.Seq, nil
	}
	if state.Current == "" {
		return nil, nil, 0, ErrBadSnapshot
	}

	tasks := make(map[string]*taskState, len(state.Tasks))
	for _, disk := range state.Tasks {
		task, err := restoreTask(disk)
		if err != nil {
			return nil, nil, 0, ErrBadSnapshot
		}
		if _, exists := tasks[task.id]; exists {
			return nil, nil, 0, ErrBadSnapshot
		}
		tasks[task.id] = task
	}
	current := tasks[state.Current]
	if current == nil {
		return nil, nil, 0, ErrBadSnapshot
	}
	return tasks, current, state.Seq, nil
}

func restoreTask(disk diskTask) (*taskState, error) {
	if strings.TrimSpace(disk.ID) == "" || strings.TrimSpace(disk.Dataset) == "" ||
		disk.Version <= 0 || disk.PageSize <= 0 || disk.MaxPages <= 0 || disk.MaxItems < 0 ||
		disk.Pages < 0 || disk.Items < 0 || disk.Dups < 0 || disk.Confirmed < 0 ||
		disk.NextIndex != disk.Confirmed+1 || disk.PageSeq < 0 {
		return nil, ErrBadSnapshot
	}

	task := &taskState{
		id:           disk.ID,
		dataset:      disk.Dataset,
		version:      disk.Version,
		snapshot:     disk.Snapshot,
		pageSize:     disk.PageSize,
		maxPages:     disk.MaxPages,
		maxItems:     disk.MaxItems,
		pages:        disk.Pages,
		items:        disk.Items,
		duplicates:   disk.Dups,
		confirmed:    disk.Confirmed,
		nextIndex:    disk.NextIndex,
		accepted:     make(map[int]*acceptedPage, len(disk.Accepted)),
		acceptedByID: make(map[string]*acceptedPage, len(disk.Accepted)),
		itemPages:    make(map[string]int, len(disk.ItemPages)),
		pageSeq:      disk.PageSeq,
	}

	pages := append([]diskPage(nil), disk.Accepted...)
	sort.Slice(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })
	if len(pages) != disk.Pages || disk.Confirmed != len(pages) {
		return nil, ErrBadSnapshot
	}
	for offset, page := range pages {
		if page.Index != offset+1 || strings.TrimSpace(page.ID) == "" ||
			page.Cursor != task.id || page.PageSize <= 0 ||
			page.OriginalCount < 0 || page.OriginalCount != len(page.Items) {
			return nil, ErrBadSnapshot
		}
		if task.acceptedByID[page.ID] != nil {
			return nil, ErrBadSnapshot
		}
		for _, item := range page.Items {
			if strings.TrimSpace(item.Key) == "" {
				return nil, ErrBadSnapshot
			}
		}
		accepted := &acceptedPage{
			id:            page.ID,
			cursor:        page.Cursor,
			index:         page.Index,
			pageSize:      page.PageSize,
			originalCount: page.OriginalCount,
			items:         append([]Item(nil), page.Items...),
		}
		task.accepted[page.Index] = accepted
		task.acceptedByID[page.ID] = accepted
	}

	if disk.Pending != nil {
		pending := disk.Pending
		if pending.Index != disk.Confirmed+1 || strings.TrimSpace(pending.ID) == "" ||
			pending.Cursor != task.id || pending.PageSize <= 0 ||
			task.acceptedByID[pending.ID] != nil {
			return nil, ErrBadSnapshot
		}
		task.pending = &pageState{
			id:       pending.ID,
			cursor:   pending.Cursor,
			index:    pending.Index,
			pageSize: pending.PageSize,
		}
	}

	expectedItems := make(map[string]int)
	expectedDuplicates := 0
	for index := 1; index <= task.confirmed; index++ {
		page := task.accepted[index]
		for _, item := range page.items {
			if _, exists := expectedItems[item.Key]; !exists {
				expectedItems[item.Key] = index
			} else {
				expectedDuplicates++
			}
		}
	}
	if len(expectedItems) != task.items || expectedDuplicates != task.duplicates ||
		len(disk.ItemPages) != task.items {
		return nil, ErrBadSnapshot
	}
	for key, index := range disk.ItemPages {
		if strings.TrimSpace(key) == "" || expectedItems[key] != index {
			return nil, ErrBadSnapshot
		}
		task.itemPages[key] = index
	}

	return task, nil
}
