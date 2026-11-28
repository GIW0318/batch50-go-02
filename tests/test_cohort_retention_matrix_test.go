package task

import (
	"errors"
	"math"
	"testing"
	"time"

	impl "gsb/batch50-go-data-analysis-04"
)

func newCohortMatrix() *impl.CohortRetentionMatrix {
	return impl.NewCohortRetentionMatrix(impl.Limits{
		MaxUsers:   100,
		MaxEvents:  1000,
		MaxPeriods: 24,
	})
}

func january(t *testing.T, day int) time.Time {
	t.Helper()
	return time.Date(2026, time.January, day, 10, 0, 0, 0, time.UTC)
}

func TestIngestRejectsBlankUser(t *testing.T) {
	tracker := newCohortMatrix()
	err := tracker.Ingest(impl.Event{User: "  ", At: january(t, 5)})
	if !errors.Is(err, impl.ErrBlankUser) {
		t.Fatalf("blank user error = %v, want ErrBlankUser", err)
	}
}

func TestIngestRejectsZeroTime(t *testing.T) {
	tracker := newCohortMatrix()
	err := tracker.Ingest(impl.Event{User: "u1"})
	if !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("zero time error = %v, want ErrInvalidEvent", err)
	}
}

func TestIngestAssignsCohortFromFirstPeriod(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: time.Date(2026, time.January, 9, 8, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	cohort, ok := tracker.Cohort("u1")
	if !ok {
		t.Fatal("Cohort(u1) was not found")
	}
	if cohort != "2026-01" {
		t.Fatalf("cohort = %q, want 2026-01", cohort)
	}
}

func TestIngestKeepsFirstCohortOnLaterEvent(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("first Ingest failed: %v", err)
	}
	if err := tracker.Ingest(impl.Event{User: "u1", At: time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatalf("second Ingest failed: %v", err)
	}
	cohort, ok := tracker.Cohort("u1")
	if !ok {
		t.Fatal("Cohort(u1) was not found")
	}
	if cohort != "2026-01" {
		t.Fatalf("cohort after later event = %q, want 2026-01", cohort)
	}
}

func TestSetPeriodRejectsUnknownUnit(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.SetPeriod(impl.Period{Unit: "quarter"}); !errors.Is(err, impl.ErrInvalidPeriodUnit) {
		t.Fatalf("unknown unit error = %v, want ErrInvalidPeriodUnit", err)
	}
}

func TestWeekLabelsUseISOWeek(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.SetPeriod(impl.Period{Unit: impl.PeriodWeek}); err != nil {
		t.Fatalf("SetPeriod failed: %v", err)
	}
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	cohort, ok := tracker.Cohort("u1")
	if !ok {
		t.Fatal("Cohort(u1) was not found")
	}
	if cohort != "2026-W02" {
		t.Fatalf("week cohort = %q, want 2026-W02", cohort)
	}
}

func TestRetentionCountsActiveUsers(t *testing.T) {
	tracker := newCohortMatrix()
	for i, user := range []string{"u1", "u2", "u3"} {
		if err := tracker.Ingest(impl.Event{User: user, At: january(t, 5+i)}); err != nil {
			t.Fatalf("Ingest(%s) failed: %v", user, err)
		}
	}
	for i, user := range []string{"u1", "u2"} {
		at := time.Date(2026, time.February, 10+i, 11, 0, 0, 0, time.UTC)
		if err := tracker.Ingest(impl.Event{User: user, At: at}); err != nil {
			t.Fatalf("Ingest(%s) in February failed: %v", user, err)
		}
	}
	rate, err := tracker.Retention("2026-01", "2026-02")
	if err != nil {
		t.Fatalf("Retention failed: %v", err)
	}
	if rate.Total != 3 || rate.Kept != 2 {
		t.Fatalf("rate = %+v, want Kept=2 Total=3", rate)
	}
	if math.Abs(rate.Ratio-2.0/3.0) > 1e-9 {
		t.Fatalf("ratio = %v, want %v", rate.Ratio, 2.0/3.0)
	}
}

func TestRetentionUnknownCohort(t *testing.T) {
	tracker := newCohortMatrix()
	if _, err := tracker.Retention("2026-01", "2026-02"); !errors.Is(err, impl.ErrUnknownCohort) {
		t.Fatalf("unknown cohort error = %v, want ErrUnknownCohort", err)
	}
}

func TestRetentionRejectsBlankPeriod(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	if _, err := tracker.Retention("2026-01", "  "); !errors.Is(err, impl.ErrBlankPeriod) {
		t.Fatalf("blank period error = %v, want ErrBlankPeriod", err)
	}
}

func TestMatrixListsCohortsAndPeriods(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest(u1) failed: %v", err)
	}
	if err := tracker.Ingest(impl.Event{User: "u2", At: time.Date(2026, time.February, 3, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatalf("Ingest(u2) failed: %v", err)
	}
	matrix, err := tracker.Matrix("2026-01", "2026-03")
	if err != nil {
		t.Fatalf("Matrix failed: %v", err)
	}
	if len(matrix.Cohorts) != 2 || matrix.Cohorts[0] != "2026-01" || matrix.Cohorts[1] != "2026-02" {
		t.Fatalf("cohorts = %v, want [2026-01 2026-02]", matrix.Cohorts)
	}
	if len(matrix.Periods) != 3 || matrix.Periods[0] != "2026-01" || matrix.Periods[2] != "2026-03" {
		t.Fatalf("periods = %v, want three months from 2026-01 to 2026-03", matrix.Periods)
	}
	if len(matrix.Cells) != 6 {
		t.Fatalf("cells = %d, want 6", len(matrix.Cells))
	}
	if matrix.Cells[0].Kept != 1 || matrix.Cells[0].Total != 1 {
		t.Fatalf("first cell = %+v, want Kept=1 Total=1", matrix.Cells[0])
	}
}

func TestMatrixRejectsReversedRange(t *testing.T) {
	tracker := newCohortMatrix()
	if _, err := tracker.Matrix("2026-03", "2026-01"); !errors.Is(err, impl.ErrBadRange) {
		t.Fatalf("reversed range error = %v, want ErrBadRange", err)
	}
}

func TestStatsCountsUsersAndEvents(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest(u1) failed: %v", err)
	}
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 20)}); err != nil {
		t.Fatalf("second Ingest(u1) failed: %v", err)
	}
	if err := tracker.Ingest(impl.Event{User: "u2", At: time.Date(2026, time.February, 3, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatalf("Ingest(u2) failed: %v", err)
	}
	stats := tracker.Stats()
	if stats.Users != 2 || stats.Events != 3 || stats.Cohorts != 2 {
		t.Fatalf("stats = %+v, want Users=2 Events=3 Cohorts=2", stats)
	}
}

func TestBackfillAddsActivityInLaterPeriod(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	late := impl.Event{User: "u1", At: time.Date(2026, time.February, 10, 15, 0, 0, 0, time.UTC), Kind: "replay"}
	if err := tracker.Backfill(late); err != nil {
		t.Fatalf("Backfill failed: %v", err)
	}
	rate, err := tracker.Retention("2026-01", "2026-02")
	if err != nil {
		t.Fatalf("Retention failed: %v", err)
	}
	if rate.Kept != 1 || rate.Total != 1 {
		t.Fatalf("rate after backfill = %+v, want Kept=1 Total=1", rate)
	}
}

func TestCohortLookupReportsPresence(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	if _, ok := tracker.Cohort("ghost"); ok {
		t.Fatal("Cohort(ghost) reported presence")
	}
	cohort, ok := tracker.Cohort("u1")
	if !ok || cohort != "2026-01" {
		t.Fatalf("Cohort(u1) = %q ok=%v, want 2026-01 and true", cohort, ok)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tracker := newCohortMatrix()
	if err := tracker.Ingest(impl.Event{User: "u1", At: january(t, 5)}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	data, err := tracker.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCohortMatrix()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cohort, ok := restored.Cohort("u1")
	if !ok || cohort != "2026-01" {
		t.Fatalf("restored cohort = %q ok=%v, want 2026-01 and true", cohort, ok)
	}
	rate, err := restored.Retention("2026-01", "2026-01")
	if err != nil {
		t.Fatalf("Retention after restore failed: %v", err)
	}
	if rate.Kept != 1 || rate.Total != 1 {
		t.Fatalf("restored rate = %+v, want Kept=1 Total=1", rate)
	}
}
