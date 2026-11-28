package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-data-crawl2-02"
)

func frontierLimits() impl.FrontierLimits {
	return impl.FrontierLimits{
		MaxQueue:        32,
		HostConcurrency: 1,
		StarvationTicks: 100,
		MaxAttempts:     3,
	}
}

func crawlTask(id, host string, priority int) impl.CrawlTask {
	return impl.CrawlTask{
		ID:       id,
		Host:     host,
		URL:      "https://" + host + "/page/" + id,
		Priority: priority,
	}
}

func mustPush(t *testing.T, s *impl.CrawlFrontierScheduler, task impl.CrawlTask) {
	t.Helper()
	if err := s.Push(task); err != nil {
		t.Fatalf("push %s failed: %v", task.ID, err)
	}
}

func mustNext(t *testing.T, s *impl.CrawlFrontierScheduler) impl.CrawlTask {
	t.Helper()
	task, ok := s.Next()
	if !ok {
		t.Fatal("next returned no task, want one")
	}
	return task
}

func TestPushRejectsInvalidTask(t *testing.T) {
	s := impl.NewCrawlFrontierScheduler(frontierLimits())

	blankID := crawlTask("", "shop.example", 3)
	if err := s.Push(blankID); !errors.Is(err, impl.ErrInvalidTask) {
		t.Fatalf("blank id error = %v, want ErrInvalidTask", err)
	}
	blankHost := crawlTask("t1", "  ", 3)
	if err := s.Push(blankHost); !errors.Is(err, impl.ErrInvalidTask) {
		t.Fatalf("blank host error = %v, want ErrInvalidTask", err)
	}
	blankURL := crawlTask("t2", "shop.example", 3)
	blankURL.URL = ""
	if err := s.Push(blankURL); !errors.Is(err, impl.ErrInvalidTask) {
		t.Fatalf("blank url error = %v, want ErrInvalidTask", err)
	}
	if got := s.QueueLen(); got != 0 {
		t.Fatalf("queue length = %d, want 0", got)
	}
}

func TestPushRejectsDuplicateTask(t *testing.T) {
	s := impl.NewCrawlFrontierScheduler(frontierLimits())
	mustPush(t, s, crawlTask("t1", "shop.example", 3))

	if err := s.Push(crawlTask("t1", "other.example", 5)); !errors.Is(err, impl.ErrDuplicateTask) {
		t.Fatalf("duplicate task error = %v, want ErrDuplicateTask", err)
	}
	if got := s.QueueLen(); got != 1 {
		t.Fatalf("queue length = %d, want 1", got)
	}
}

func TestPushRejectsInvalidPriority(t *testing.T) {
	s := impl.NewCrawlFrontierScheduler(frontierLimits())

	if err := s.Push(crawlTask("t1", "shop.example", 0)); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("priority 0 error = %v, want ErrInvalidPriority", err)
	}
	if err := s.Push(crawlTask("t2", "shop.example", 10)); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("priority 10 error = %v, want ErrInvalidPriority", err)
	}
}

func TestNextOnEmptyQueueReturnsFalse(t *testing.T) {
	s := impl.NewCrawlFrontierScheduler(frontierLimits())

	task, ok := s.Next()
	if ok {
		t.Fatalf("next on empty queue returned %s, want no task", task.ID)
	}
	if task.ID != "" {
		t.Fatalf("next on empty queue returned id %q, want empty", task.ID)
	}
	mustPush(t, s, crawlTask("t1", "shop.example", 3))
	if got := mustNext(t, s).ID; got != "t1" {
		t.Fatalf("dequeue after push = %q, want t1", got)
	}
}

func TestHostConcurrencyGate(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 1
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "shop.example", 3))
	mustPush(t, s, crawlTask("t2", "shop.example", 3))

	if got := mustNext(t, s).ID; got != "t1" {
		t.Fatalf("first dequeue = %q, want t1", got)
	}
	if task, ok := s.Next(); ok {
		t.Fatalf("second dequeue returned %q while host gate is full", task.ID)
	}
	inFlight, limit := s.HostGate("shop.example")
	if inFlight != 1 || limit != 1 {
		t.Fatalf("host gate = %d/%d, want 1/1", inFlight, limit)
	}
	if err := s.Done("t1"); err != nil {
		t.Fatalf("done t1 failed: %v", err)
	}
	if got := mustNext(t, s).ID; got != "t2" {
		t.Fatalf("dequeue after release = %q, want t2", got)
	}
}

func TestDifferentHostsDequeueIndependently(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 1
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "a.example", 4))
	mustPush(t, s, crawlTask("t2", "b.example", 4))

	seen := map[string]bool{}
	seen[mustNext(t, s).ID] = true
	seen[mustNext(t, s).ID] = true
	if !seen["t1"] || !seen["t2"] || len(seen) != 2 {
		t.Fatalf("dequeued tasks = %v, want both t1 and t2", seen)
	}
	if inFlight, limit := s.HostGate("a.example"); inFlight != 1 || limit != 1 {
		t.Fatalf("host a gate = %d/%d, want 1/1", inFlight, limit)
	}
	if inFlight, limit := s.HostGate("b.example"); inFlight != 1 || limit != 1 {
		t.Fatalf("host b gate = %d/%d, want 1/1", inFlight, limit)
	}
}

func TestNextPicksHighestPriority(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 5
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("low", "shop.example", 2))
	mustPush(t, s, crawlTask("high", "shop.example", 6))

	if got := mustNext(t, s).ID; got != "high" {
		t.Fatalf("first dequeue = %q, want high", got)
	}
}

func TestNextUsesFIFOOnTie(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 5
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("first", "shop.example", 3))
	mustPush(t, s, crawlTask("second", "shop.example", 3))

	if got := mustNext(t, s).ID; got != "first" {
		t.Fatalf("first dequeue = %q, want first", got)
	}
	if got := mustNext(t, s).ID; got != "second" {
		t.Fatalf("second dequeue = %q, want second", got)
	}
}

func TestHostGateCountsInFlight(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 2
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "shop.example", 3))

	inFlight, limit := s.HostGate("shop.example")
	if inFlight != 0 || limit != 2 {
		t.Fatalf("gate before dequeue = %d/%d, want 0/2", inFlight, limit)
	}
	mustNext(t, s)
	inFlight, limit = s.HostGate("shop.example")
	if inFlight != 1 || limit != 2 {
		t.Fatalf("gate after dequeue = %d/%d, want 1/2", inFlight, limit)
	}
	if err := s.Done("t1"); err != nil {
		t.Fatalf("done t1 failed: %v", err)
	}
	inFlight, limit = s.HostGate("shop.example")
	if inFlight != 0 || limit != 2 {
		t.Fatalf("gate after done = %d/%d, want 0/2", inFlight, limit)
	}
	if got := s.Stats().Completed; got != 1 {
		t.Fatalf("completed = %d, want 1", got)
	}
}

func TestDoneUnknownTask(t *testing.T) {
	s := impl.NewCrawlFrontierScheduler(frontierLimits())

	if err := s.Done("ghost"); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("done unknown error = %v, want ErrUnknownTask", err)
	}
	mustPush(t, s, crawlTask("t1", "shop.example", 3))
	mustNext(t, s)
	if err := s.Done("t1"); err != nil {
		t.Fatalf("first done failed: %v", err)
	}
	if err := s.Done("t1"); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("second done error = %v, want ErrUnknownTask", err)
	}
}

func TestFailDegradesPriorityAndDelays(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 2
	limits.MaxAttempts = 3
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "shop.example", 5))
	mustNext(t, s)

	if err := s.Fail("t1"); err != nil {
		t.Fatalf("fail t1 failed: %v", err)
	}
	view, ok := s.Task("t1")
	if !ok {
		t.Fatal("task t1 disappeared after one failure")
	}
	if view.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", view.Attempts)
	}
	if !view.Delayed {
		t.Fatal("failed task should be delayed")
	}
	if view.InFlight {
		t.Fatal("failed task should not be in flight")
	}
	if view.EffectivePriority != 4 {
		t.Fatalf("effective priority = %d, want 4", view.EffectivePriority)
	}
	if task, ok := s.Next(); ok {
		t.Fatalf("delayed task %q was dequeued before a tick", task.ID)
	}
	if got := s.Tick(); got != 1 {
		t.Fatalf("tick = %d, want 1", got)
	}
	if got := mustNext(t, s).ID; got != "t1" {
		t.Fatalf("dequeue after tick = %q, want t1", got)
	}
}

func TestFailDropsAfterMaxAttempts(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 1
	limits.MaxAttempts = 2
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "shop.example", 5))

	mustNext(t, s)
	if err := s.Fail("t1"); err != nil {
		t.Fatalf("first fail failed: %v", err)
	}
	s.Tick()
	mustNext(t, s)
	if err := s.Fail("t1"); err != nil {
		t.Fatalf("second fail failed: %v", err)
	}
	if _, ok := s.Task("t1"); ok {
		t.Fatal("task survived the maximum failure count")
	}
	if got := s.Stats().Failures; got != 1 {
		t.Fatalf("failure count = %d, want 1", got)
	}
	s.Tick()
	if task, ok := s.Next(); ok {
		t.Fatalf("dropped task %q became available again", task.ID)
	}
}

func TestSetPriorityReordersQueue(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 5
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("early", "shop.example", 3))
	mustPush(t, s, crawlTask("late", "shop.example", 3))

	if err := s.SetPriority("ghost", 5); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("set priority unknown error = %v, want ErrUnknownTask", err)
	}
	if err := s.SetPriority("early", 0); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("set priority zero error = %v, want ErrInvalidPriority", err)
	}
	if err := s.SetPriority("late", 7); err != nil {
		t.Fatalf("raise priority failed: %v", err)
	}
	if got := mustNext(t, s).ID; got != "late" {
		t.Fatalf("dequeue after raise = %q, want late", got)
	}
}

func TestStarvationUpliftPromotesWaitingTask(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 5
	limits.StarvationTicks = 2
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("old-low", "shop.example", 4))
	mustPush(t, s, crawlTask("new-high", "shop.example", 5))

	if got := s.Tick(); got != 1 {
		t.Fatalf("first tick = %d, want 1", got)
	}
	if got := s.Tick(); got != 2 {
		t.Fatalf("second tick = %d, want 2", got)
	}
	if got := mustNext(t, s).ID; got != "old-low" {
		t.Fatalf("dequeue = %q, want old-low after starvation uplift", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	limits := frontierLimits()
	limits.HostConcurrency = 2
	s := impl.NewCrawlFrontierScheduler(limits)
	mustPush(t, s, crawlTask("t1", "shop.example", 4))
	mustPush(t, s, crawlTask("t2", "shop.example", 4))
	mustNext(t, s)

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewCrawlFrontierScheduler(impl.FrontierLimits{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if inFlight, limit := restored.HostGate("shop.example"); inFlight != 1 || limit != 2 {
		t.Fatalf("restored gate = %d/%d, want 1/2", inFlight, limit)
	}
	stats := restored.Stats()
	if stats.InFlight != 1 || stats.Queued != 1 {
		t.Fatalf("restored stats in flight/queued = %d/%d, want 1/1", stats.InFlight, stats.Queued)
	}
	if got := mustNext(t, restored).ID; got != "t2" {
		t.Fatalf("restored dequeue = %q, want t2", got)
	}

	if err := restored.Restore([]byte("not-a-frontier-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if stats := restored.Stats(); stats.InFlight != 2 {
		t.Fatalf("in flight after corrupt restore = %d, want 2", stats.InFlight)
	}
}
