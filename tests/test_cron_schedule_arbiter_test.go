package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-cloud-05"
)

var cronNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

func cronLimits() impl.Limits {
	return impl.Limits{
		MaxMissed:   20,
		MaxDeadline: 4 * time.Hour,
	}
}

func newArbiter(t *testing.T) *impl.CronScheduleArbiter {
	t.Helper()
	arbiter := impl.NewCronScheduleArbiter(cronLimits())
	arbiter.SetClock(cronNow)
	return arbiter
}

func TestSetScheduleRejectsInvalidExpression(t *testing.T) {
	arbiter := newArbiter(t)

	for _, expr := range []string{"* * * *", "*/0 * * * *", "60 * * * *", "a b c d e", "0 0 * * 8"} {
		if err := arbiter.SetSchedule(expr); !errors.Is(err, impl.ErrInvalidExpression) {
			t.Fatalf("expression %q error = %v, want ErrInvalidExpression", expr, err)
		}
	}
	if err := arbiter.SetSchedule("*/5 * * * *"); err != nil {
		t.Fatalf("SetSchedule(valid) failed: %v", err)
	}
}

func TestConcurrencyRejectsUnknownPolicy(t *testing.T) {
	arbiter := newArbiter(t)

	for _, policy := range []string{"", "sometimes"} {
		if err := arbiter.Concurrency(policy); !errors.Is(err, impl.ErrInvalidPolicy) {
			t.Fatalf("policy %q error = %v, want ErrInvalidPolicy", policy, err)
		}
	}
	for _, policy := range []string{impl.PolicyAllow, impl.PolicyForbid, impl.PolicyReplace} {
		if err := arbiter.Concurrency(policy); err != nil {
			t.Fatalf("Concurrency(%q) failed: %v", policy, err)
		}
	}
}

func TestNextAdvancesByOneMinute(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	after := time.Date(2026, 11, 27, 12, 0, 30, 0, time.UTC)
	got, err := arbiter.Next(after)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	want := time.Date(2026, 11, 27, 12, 1, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next slot = %v, want %v", got, want)
	}
}

func TestNextRespectsFixedHourField(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("15 3 * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	after := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	got, err := arbiter.Next(after)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	want := time.Date(2026, 11, 28, 3, 15, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next slot = %v, want %v", got, want)
	}
}

func TestNextHandlesMonthRollover(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("0 0 1 * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	after := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	got, err := arbiter.Next(after)
	if err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	want := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("next slot = %v, want %v", got, want)
	}
}

func TestQueriesRejectBeforeScheduleIsSet(t *testing.T) {
	arbiter := newArbiter(t)

	if _, err := arbiter.Next(cronNow); !errors.Is(err, impl.ErrScheduleNotSet) {
		t.Fatalf("Next before schedule error = %v, want ErrScheduleNotSet", err)
	}
	if _, err := arbiter.Due(cronNow); !errors.Is(err, impl.ErrScheduleNotSet) {
		t.Fatalf("Due before schedule error = %v, want ErrScheduleNotSet", err)
	}
}

func TestDueReturnsScheduledSlots(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	now := time.Date(2026, 11, 27, 12, 3, 20, 0, time.UTC)
	slots, err := arbiter.Due(now)
	if err != nil {
		t.Fatalf("Due failed: %v", err)
	}
	if len(slots) != 3 {
		t.Fatalf("due slots = %d, want 3", len(slots))
	}
	if want := time.Date(2026, 11, 27, 12, 1, 0, 0, time.UTC); !slots[0].Equal(want) {
		t.Fatalf("first due slot = %v, want %v", slots[0], want)
	}
	if want := time.Date(2026, 11, 27, 12, 3, 0, 0, time.UTC); !slots[2].Equal(want) {
		t.Fatalf("last due slot = %v, want %v", slots[2], want)
	}

	slots, err = arbiter.Due(time.Date(2026, 11, 27, 12, 3, 50, 0, time.UTC))
	if err != nil {
		t.Fatalf("second Due failed: %v", err)
	}
	if len(slots) != 0 {
		t.Fatalf("second Due returned %d slots, want none", len(slots))
	}
}

func TestMissedReturnsOccurrencesWithinWindow(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	from := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 27, 12, 5, 0, 0, time.UTC)
	got := arbiter.Missed(from, to, 10)
	if len(got) != 5 {
		t.Fatalf("missed slots = %d, want 5", len(got))
	}
	if want := time.Date(2026, 11, 27, 12, 1, 0, 0, time.UTC); !got[0].Equal(want) {
		t.Fatalf("first missed slot = %v, want %v", got[0], want)
	}
	if want := time.Date(2026, 11, 27, 12, 5, 0, 0, time.UTC); !got[4].Equal(want) {
		t.Fatalf("last missed slot = %v, want %v", got[4], want)
	}
}

func TestForbidPolicySkipsNewTrigger(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}
	if err := arbiter.Concurrency(impl.PolicyForbid); err != nil {
		t.Fatalf("Concurrency failed: %v", err)
	}
	if err := arbiter.Start("job-a", cronNow); err != nil {
		t.Fatalf("first Start failed: %v", err)
	}
	if err := arbiter.Start("job-b", cronNow.Add(time.Minute)); !errors.Is(err, impl.ErrTriggerSkipped) {
		t.Fatalf("second Start error = %v, want ErrTriggerSkipped", err)
	}

	state, err := arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Running != 1 {
		t.Fatalf("running jobs = %d, want 1", state.Running)
	}
	if state.Skipped != 1 {
		t.Fatalf("skipped triggers = %d, want 1", state.Skipped)
	}
	if state.Policy != impl.PolicyForbid {
		t.Fatalf("policy = %q, want %q", state.Policy, impl.PolicyForbid)
	}
}

func TestReplacePolicyReplacesRunningJob(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}
	if err := arbiter.Concurrency(impl.PolicyReplace); err != nil {
		t.Fatalf("Concurrency failed: %v", err)
	}
	if err := arbiter.Start("job-a", cronNow); err != nil {
		t.Fatalf("first Start failed: %v", err)
	}
	if err := arbiter.Start("job-b", cronNow.Add(time.Minute)); err != nil {
		t.Fatalf("replacing Start failed: %v", err)
	}

	state, err := arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Running != 1 {
		t.Fatalf("running jobs = %d, want 1 after replacement", state.Running)
	}
	if state.Replaced != 1 {
		t.Fatalf("replaced jobs = %d, want 1", state.Replaced)
	}
	if err := arbiter.Finish("job-a", cronNow.Add(2*time.Minute)); !errors.Is(err, impl.ErrJobUnknown) {
		t.Fatalf("finish replaced job error = %v, want ErrJobUnknown", err)
	}
}

func TestFinishReleasesRunningJob(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}
	if err := arbiter.Concurrency(impl.PolicyAllow); err != nil {
		t.Fatalf("Concurrency failed: %v", err)
	}
	if err := arbiter.Start("job-a", cronNow); err != nil {
		t.Fatalf("first Start failed: %v", err)
	}
	if err := arbiter.Start("job-a", cronNow); !errors.Is(err, impl.ErrJobRunning) {
		t.Fatalf("duplicate Start error = %v, want ErrJobRunning", err)
	}
	if err := arbiter.Start("job-b", cronNow); err != nil {
		t.Fatalf("second job Start failed: %v", err)
	}
	state, err := arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Running != 2 {
		t.Fatalf("running jobs = %d, want 2 under allow policy", state.Running)
	}

	if err := arbiter.Finish("job-a", cronNow.Add(time.Minute)); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	state, err = arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Running != 1 {
		t.Fatalf("running jobs after finish = %d, want 1", state.Running)
	}
	if state.Completed != 1 {
		t.Fatalf("completed jobs = %d, want 1", state.Completed)
	}
	if err := arbiter.Finish("job-a", cronNow.Add(2*time.Minute)); !errors.Is(err, impl.ErrJobUnknown) {
		t.Fatalf("finish removed job error = %v, want ErrJobUnknown", err)
	}
}

func TestStartRejectsBlankJobID(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.SetSchedule("* * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}

	if err := arbiter.Start("  ", cronNow); !errors.Is(err, impl.ErrBlankJob) {
		t.Fatalf("blank start job error = %v, want ErrBlankJob", err)
	}
	if err := arbiter.Finish("", cronNow); !errors.Is(err, impl.ErrBlankJob) {
		t.Fatalf("blank finish job error = %v, want ErrBlankJob", err)
	}
}

func TestSetDeadlineRejectsInvalidDuration(t *testing.T) {
	arbiter := newArbiter(t)

	if err := arbiter.SetDeadline(-time.Second); !errors.Is(err, impl.ErrInvalidDeadline) {
		t.Fatalf("negative deadline error = %v, want ErrInvalidDeadline", err)
	}
	if err := arbiter.SetDeadline(5 * time.Hour); !errors.Is(err, impl.ErrInvalidDeadline) {
		t.Fatalf("deadline above ceiling error = %v, want ErrInvalidDeadline", err)
	}
	if err := arbiter.SetDeadline(2 * time.Hour); err != nil {
		t.Fatalf("SetDeadline(2h) failed: %v", err)
	}
	state, err := arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Deadline != 2*time.Hour {
		t.Fatalf("deadline = %v, want 2h", state.Deadline)
	}
}

func TestStateReportsCounts(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.Concurrency(impl.PolicyAllow); err != nil {
		t.Fatalf("Concurrency failed: %v", err)
	}
	if err := arbiter.SetSchedule("*/10 * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}
	if err := arbiter.SetDeadline(time.Hour); err != nil {
		t.Fatalf("SetDeadline failed: %v", err)
	}
	now := time.Date(2026, 11, 27, 12, 25, 0, 0, time.UTC)
	slots, err := arbiter.Due(now)
	if err != nil {
		t.Fatalf("Due failed: %v", err)
	}
	if len(slots) != 2 {
		t.Fatalf("due slots = %d, want 2", len(slots))
	}
	if err := arbiter.Start("job-a", slots[0]); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	state, err := arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Expression != "*/10 * * * *" {
		t.Fatalf("expression = %q, want */10 * * * *", state.Expression)
	}
	if !state.LastDue.Equal(now) {
		t.Fatalf("last due = %v, want %v", state.LastDue, now)
	}
	if state.Running != 1 || state.Completed != 0 || state.Skipped != 0 {
		t.Fatalf("state = %+v, want one running job and no completions", state)
	}
	if err := arbiter.Finish("job-a", now.Add(time.Minute)); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	state, err = arbiter.State()
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Running != 0 || state.Completed != 1 {
		t.Fatalf("state = %+v, want one completed job", state)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	arbiter := newArbiter(t)
	if err := arbiter.Concurrency(impl.PolicyReplace); err != nil {
		t.Fatalf("Concurrency failed: %v", err)
	}
	if err := arbiter.SetSchedule("0 * * * *"); err != nil {
		t.Fatalf("SetSchedule failed: %v", err)
	}
	if err := arbiter.SetDeadline(time.Hour); err != nil {
		t.Fatalf("SetDeadline failed: %v", err)
	}
	if err := arbiter.Start("job-a", cronNow); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	blob, err := arbiter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(blob) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewCronScheduleArbiter(cronLimits())
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := restored.State()
	if err != nil {
		t.Fatalf("State after restore failed: %v", err)
	}
	if state.Expression != "0 * * * *" || state.Policy != impl.PolicyReplace {
		t.Fatalf("restored state = %+v, want expression and replace policy", state)
	}
	if state.Running != 1 || state.Deadline != time.Hour {
		t.Fatalf("restored state = %+v, want one running job and 1h deadline", state)
	}
	next, err := restored.Next(cronNow)
	if err != nil {
		t.Fatalf("Next after restore failed: %v", err)
	}
	if want := time.Date(2026, 11, 27, 13, 0, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("next slot after restore = %v, want %v", next, want)
	}

	if err := restored.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	state, err = restored.State()
	if err != nil {
		t.Fatalf("State after corrupt restore failed: %v", err)
	}
	if state.Running != 1 {
		t.Fatalf("running jobs after corrupt restore = %d, want 1", state.Running)
	}
}
