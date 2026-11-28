package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidTask     = errors.New("invalid crawl task")
	ErrInvalidPriority = errors.New("invalid priority")
	ErrDuplicateTask   = errors.New("crawl task already queued")
	ErrQueueFull       = errors.New("crawl queue is full")
	ErrUnknownTask     = errors.New("crawl task not found")
	ErrBadSnapshot     = errors.New("invalid frontier snapshot")
)

// FrontierLimits carries the hard caps of the crawl frontier.
type FrontierLimits struct {
	MaxQueue        int
	HostConcurrency int
	StarvationTicks int
	MaxAttempts     int
}

// CrawlTask is one unit of crawl work. Priority grows with urgency and is
// limited to the 1..9 range.
type CrawlTask struct {
	ID       string
	Host     string
	URL      string
	Priority int
}

// TaskView exposes the scheduling state of one crawl task.
type TaskView struct {
	Task              CrawlTask
	EffectivePriority int
	Attempts          int
	Delayed           bool
	InFlight          bool
}

// FrontierStats is a point in time counter snapshot.
type FrontierStats struct {
	Queued    int
	InFlight  int
	Delayed   int
	Completed int
	Failures  int
}

type CrawlFrontierScheduler struct {
	mu sync.Mutex
}

func NewCrawlFrontierScheduler(limits FrontierLimits) *CrawlFrontierScheduler {
	return &CrawlFrontierScheduler{}
}

func (s *CrawlFrontierScheduler) Push(task CrawlTask) error {
	return errNotImplemented
}

func (s *CrawlFrontierScheduler) Next() (CrawlTask, bool) {
	return CrawlTask{}, false
}

func (s *CrawlFrontierScheduler) Done(id string) error {
	return errNotImplemented
}

func (s *CrawlFrontierScheduler) Fail(id string) error {
	return errNotImplemented
}

func (s *CrawlFrontierScheduler) HostGate(host string) (int, int) {
	return 0, 0
}

func (s *CrawlFrontierScheduler) SetPriority(id string, priority int) error {
	return errNotImplemented
}

func (s *CrawlFrontierScheduler) Stats() FrontierStats {
	return FrontierStats{}
}

func (s *CrawlFrontierScheduler) Tick() int {
	return 0
}

func (s *CrawlFrontierScheduler) Task(id string) (TaskView, bool) {
	return TaskView{}, false
}

func (s *CrawlFrontierScheduler) Delayed() []string {
	return nil
}

func (s *CrawlFrontierScheduler) QueueLen() int {
	return 0
}

func (s *CrawlFrontierScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *CrawlFrontierScheduler) Restore(data []byte) error {
	return errNotImplemented
}
