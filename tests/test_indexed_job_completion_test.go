package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-infra-cloud2-03"
)

func newJob(indices, threshold, retries, base int) *impl.IndexedJobCompletion {
	return impl.NewIndexedJobCompletion(impl.JobLimits{
		Indices:          indices,
		SuccessThreshold: threshold,
		MaxRetries:       retries,
		BackoffBase:      base,
	})
}

func TestStartRejectsOutOfRange(t *testing.T) {
	j := newJob(3, 1, 2, 100)
	if err := j.Start(-1); !errors.Is(err, impl.ErrInvalidIndex) {
		t.Fatalf("want ErrInvalidIndex for -1, got %v", err)
	}
	if err := j.Start(3); !errors.Is(err, impl.ErrInvalidIndex) {
		t.Fatalf("want ErrInvalidIndex for 3, got %v", err)
	}
	if err := j.Start(0); err != nil {
		t.Fatalf("start 0: %v", err)
	}
	if got := j.JobStatus().Started; got != 1 {
		t.Fatalf("want 1 started, got %d", got)
	}
}

func TestStartRecordsIndex(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Start(1); err != nil {
		t.Fatalf("start: %v", err)
	}
	state, err := j.Status(1)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Started != 1 || state.Index != 1 {
		t.Fatalf("unexpected index state %+v", state)
	}
	if state.Terminal {
		t.Fatalf("started index must not be terminal")
	}
}

func TestCompleteMarksIndexTerminal(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("complete: %v", err)
	}
	state, err := j.Status(0)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !state.Terminal || state.Succeeded != 1 {
		t.Fatalf("want terminal with 1 success, got %+v", state)
	}
	if got := j.JobStatus().Completed; got != 1 {
		t.Fatalf("want 1 completed index, got %d", got)
	}
}

func TestSuccessThresholdNeedsTwoCompletions(t *testing.T) {
	j := newJob(1, 2, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("first complete: %v", err)
	}
	state, err := j.Status(0)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Terminal || state.Succeeded != 1 {
		t.Fatalf("threshold not reached, got %+v", state)
	}
	if err := j.Complete(0); err != nil {
		t.Fatalf("second complete: %v", err)
	}
	state, err = j.Status(0)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !state.Terminal || state.Succeeded != 2 {
		t.Fatalf("want terminal with 2 successes, got %+v", state)
	}
}

func TestFailRecordsReason(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Fail(1, "image pull timeout"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	state, err := j.Status(1)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Failed != 1 || state.Reason != "image pull timeout" {
		t.Fatalf("unexpected index state %+v", state)
	}
	if state.Terminal {
		t.Fatalf("retryable failure must not be terminal")
	}
}

func TestFailRejectsBlankReason(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Fail(0, "  "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("want ErrBlankReason, got %v", err)
	}
	state, err := j.Status(0)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if state.Failed != 0 {
		t.Fatalf("rejected failure must not be counted, got %d", state.Failed)
	}
}

func TestRetryReducesRemainingBudget(t *testing.T) {
	j := newJob(1, 1, 3, 100)
	if err := j.Fail(0, "oom"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	first, err := j.Retry(0)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if first != 2 {
		t.Fatalf("want 2 remaining retries, got %d", first)
	}
	second, err := j.Retry(0)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if second != 1 {
		t.Fatalf("want 1 remaining retry, got %d", second)
	}
}

func TestRetryRejectsCompletedIndex(t *testing.T) {
	j := newJob(1, 1, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := j.Retry(0); !errors.Is(err, impl.ErrNotRetryable) {
		t.Fatalf("want ErrNotRetryable, got %v", err)
	}
}

func TestBackoffDoublesPerRetry(t *testing.T) {
	j := newJob(1, 1, 4, 100)
	initial, err := j.Backoff(0)
	if err != nil {
		t.Fatalf("backoff: %v", err)
	}
	if initial != 100 {
		t.Fatalf("want initial backoff 100, got %d", initial)
	}
	if err := j.Fail(0, "crash"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if _, err := j.Retry(0); err != nil {
		t.Fatalf("retry: %v", err)
	}
	afterFirst, err := j.Backoff(0)
	if err != nil {
		t.Fatalf("backoff: %v", err)
	}
	if afterFirst != 200 {
		t.Fatalf("want 200 after first retry, got %d", afterFirst)
	}
	if _, err := j.Retry(0); err != nil {
		t.Fatalf("retry: %v", err)
	}
	afterSecond, err := j.Backoff(0)
	if err != nil {
		t.Fatalf("backoff: %v", err)
	}
	if afterSecond != 400 {
		t.Fatalf("want 400 after second retry, got %d", afterSecond)
	}
}

func TestSetPolicyValidatesValue(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.SetPolicy("bogus"); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("want ErrInvalidPolicy, got %v", err)
	}
	if err := j.SetPolicy(impl.PolicyIgnore); err != nil {
		t.Fatalf("set ignore policy: %v", err)
	}
}

func TestJobFinishesWhenAllIndicesTerminal(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("complete 0: %v", err)
	}
	if j.JobStatus().Finished {
		t.Fatalf("job must keep waiting for index 1")
	}
	if err := j.Complete(1); err != nil {
		t.Fatalf("complete 1: %v", err)
	}
	state := j.JobStatus()
	if !state.Finished || state.Completed != 2 || state.Active != 0 {
		t.Fatalf("unexpected job state %+v", state)
	}
}

func TestActiveListsUnfinishedIndices(t *testing.T) {
	j := newJob(3, 1, 3, 100)
	if err := j.Start(0); err != nil {
		t.Fatalf("start 0: %v", err)
	}
	if err := j.Start(1); err != nil {
		t.Fatalf("start 1: %v", err)
	}
	if err := j.Start(2); err != nil {
		t.Fatalf("start 2: %v", err)
	}
	if err := j.Complete(1); err != nil {
		t.Fatalf("complete 1: %v", err)
	}
	active := j.Active()
	if len(active) != 2 || active[0] != 0 || active[1] != 2 {
		t.Fatalf("want [0 2], got %v", active)
	}
}

func TestTerminateRecordsLateEvents(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Terminate(); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if err := j.Fail(0, "arrived late"); err != nil {
		t.Fatalf("late fail must be recorded without error, got %v", err)
	}
	if err := j.Complete(1); err != nil {
		t.Fatalf("late complete must be recorded without error, got %v", err)
	}
	state := j.JobStatus()
	if !state.Terminated || !state.Finished {
		t.Fatalf("want terminated and finished, got %+v", state)
	}
	if state.Late != 2 {
		t.Fatalf("want 2 late events, got %d", state.Late)
	}
	if state.Completed != 0 || state.Failed != 0 {
		t.Fatalf("late events must not change results, got %+v", state)
	}
}

func TestSnapshotRestoreKeepsCounts(t *testing.T) {
	j := newJob(2, 1, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("complete: %v", err)
	}
	data, err := j.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newJob(2, 1, 3, 100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	state := restored.JobStatus()
	if state.Completed != 1 {
		t.Fatalf("want 1 completed index after restore, got %d", state.Completed)
	}
	index, err := restored.Status(0)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !index.Terminal || index.Succeeded != 1 {
		t.Fatalf("unexpected restored index state %+v", index)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	j := newJob(1, 1, 3, 100)
	if err := j.Complete(0); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := j.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	state := j.JobStatus()
	if state.Completed != 1 {
		t.Fatalf("failed restore must keep state, got %+v", state)
	}
}
