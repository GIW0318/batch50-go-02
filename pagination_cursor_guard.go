package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

type PaginationCursorGuard struct {
	mu sync.Mutex
}

func NewPaginationCursorGuard() *PaginationCursorGuard {
	return &PaginationCursorGuard{}
}

func (g *PaginationCursorGuard) Open(dataset string, opts Options) (Cursor, error) {
	return Cursor{}, errNotImplemented
}

func (g *PaginationCursorGuard) Next(cursor string) (Page, error) {
	return Page{}, errNotImplemented
}

func (g *PaginationCursorGuard) Accept(page Page) (Added, error) {
	return Added{}, errNotImplemented
}

func (g *PaginationCursorGuard) Validate(cursor string) error {
	return errNotImplemented
}

func (g *PaginationCursorGuard) Resume(cursor string) error {
	return errNotImplemented
}

func (g *PaginationCursorGuard) SetPageSize(n int) error {
	return errNotImplemented
}

func (g *PaginationCursorGuard) SetMaxPages(n int) error {
	return errNotImplemented
}

func (g *PaginationCursorGuard) Complete() bool {
	return false
}

func (g *PaginationCursorGuard) Stats() Stats {
	return Stats{}
}

func (g *PaginationCursorGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *PaginationCursorGuard) Restore(data []byte) error {
	return errNotImplemented
}
