package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-infra-sre2-03"
)

var timelineBase = time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)

func timelineConfig() impl.TimelineConfig {
	return impl.TimelineConfig{
		MaxEvents:    64,
		MaxSources:   8,
		MaxExport:    3,
		GapThreshold: 10 * time.Minute,
	}
}

func addSource(t *testing.T, b *impl.IncidentTimelineBuilder, id string, priority int) {
	t.Helper()
	if err := b.AddSource(impl.Source{ID: id, Priority: priority}); err != nil {
		t.Fatalf("AddSource(%s): %v", id, err)
	}
}

func ingestEvent(t *testing.T, b *impl.IncidentTimelineBuilder, id, batchID, sourceID string, at time.Time) {
	t.Helper()
	event := impl.Event{ID: id, BatchID: batchID, SourceID: sourceID, Observed: at, Payload: "event " + id}
	if err := b.Ingest(event); err != nil {
		t.Fatalf("Ingest(%s): %v", id, err)
	}
}

func TestAddSourceThenIngestCounts(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	ingestEvent(t, builder, "ev-1", "batch-1", "api-gw", timelineBase)
	if got := builder.Count("batch-1"); got != 1 {
		t.Fatalf("Count = %d, want 1", got)
	}
}

func TestAddSourceRejectsDuplicate(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if err := builder.AddSource(impl.Source{ID: "api-gw", Priority: 2}); !errors.Is(err, impl.ErrSourceExists) {
		t.Fatalf("duplicate source error = %v, want ErrSourceExists", err)
	}
}

func TestAddSourceRejectsBlankID(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	if err := builder.AddSource(impl.Source{ID: "  ", Priority: 1}); !errors.Is(err, impl.ErrSourceRequired) {
		t.Fatalf("blank source error = %v, want ErrSourceRequired", err)
	}
}

func TestAddSourceEnforcesLimit(t *testing.T) {
	cfg := timelineConfig()
	cfg.MaxSources = 1
	builder := impl.NewIncidentTimelineBuilder(cfg)
	addSource(t, builder, "api-gw", 1)
	if err := builder.AddSource(impl.Source{ID: "db", Priority: 2}); !errors.Is(err, impl.ErrSourceLimit) {
		t.Fatalf("over-limit source error = %v, want ErrSourceLimit", err)
	}
}

func TestIngestRejectsUnknownSource(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if err := builder.Ingest(impl.Event{ID: "ev-x", BatchID: "batch-1", SourceID: "ghost", Observed: timelineBase}); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source error = %v, want ErrSourceUnknown", err)
	}
}

func TestIngestDeduplicatesEventID(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	ingestEvent(t, builder, "ev-1", "batch-1", "api-gw", timelineBase)
	ingestEvent(t, builder, "ev-1", "batch-1", "api-gw", timelineBase.Add(time.Minute))
	if got := builder.Count("batch-1"); got != 1 {
		t.Fatalf("Count after duplicate = %d, want 1", got)
	}
}

func TestIngestEnforcesEventLimit(t *testing.T) {
	cfg := timelineConfig()
	cfg.MaxEvents = 1
	builder := impl.NewIncidentTimelineBuilder(cfg)
	addSource(t, builder, "api-gw", 1)
	ingestEvent(t, builder, "ev-1", "batch-1", "api-gw", timelineBase)
	if err := builder.Ingest(impl.Event{ID: "ev-2", BatchID: "batch-1", SourceID: "api-gw", Observed: timelineBase}); !errors.Is(err, impl.ErrEventLimit) {
		t.Fatalf("over-limit event error = %v, want ErrEventLimit", err)
	}
}

func TestOffsetUsesAnchor(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	offset, err := builder.RecordAnchor(impl.Anchor{
		ID:       "anchor-1",
		SourceID: "api-gw",
		Observed: timelineBase.Add(5 * time.Minute),
		Actual:   timelineBase,
	})
	if err != nil {
		t.Fatalf("RecordAnchor: %v", err)
	}
	if offset != 5*time.Minute {
		t.Fatalf("RecordAnchor offset = %v, want 5m", offset)
	}
	stored, err := builder.Offset("api-gw")
	if err != nil {
		t.Fatalf("Offset: %v", err)
	}
	if stored != 5*time.Minute {
		t.Fatalf("Offset = %v, want 5m", stored)
	}
}

func TestBuildCorrectsObservedTimes(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	addSource(t, builder, "db", 2)
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-api", SourceID: "api-gw", Observed: timelineBase, Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor api: %v", err)
	}
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-db", SourceID: "db", Observed: timelineBase.Add(10 * time.Minute), Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor db: %v", err)
	}
	ingestEvent(t, builder, "ev-api", "batch-2", "api-gw", timelineBase.Add(time.Minute))
	ingestEvent(t, builder, "ev-db", "batch-2", "db", timelineBase.Add(2*time.Minute))
	timeline, err := builder.Build("batch-2")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(timeline.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(timeline.Entries))
	}
	if timeline.Entries[0].EventID != "ev-db" || timeline.Entries[1].EventID != "ev-api" {
		t.Fatalf("entry order = [%s %s], want [ev-db ev-api]", timeline.Entries[0].EventID, timeline.Entries[1].EventID)
	}
	wantDB := timelineBase.Add(-8 * time.Minute)
	if !timeline.Entries[0].Corrected.Equal(wantDB) {
		t.Fatalf("db corrected = %v, want %v", timeline.Entries[0].Corrected, wantDB)
	}
}

func TestBuildMarksUntrustedSource(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "legacy", 3)
	ingestEvent(t, builder, "ev-legacy", "batch-3", "legacy", timelineBase.Add(time.Minute))
	timeline, err := builder.Build("batch-3")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(timeline.Untrusted) != 1 || timeline.Untrusted[0] != "legacy" {
		t.Fatalf("untrusted = %v, want [legacy]", timeline.Untrusted)
	}
	if len(timeline.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(timeline.Entries))
	}
	if !timeline.Entries[0].Corrected.Equal(timelineBase.Add(time.Minute)) {
		t.Fatalf("untrusted corrected = %v, want raw observed time", timeline.Entries[0].Corrected)
	}
}

func TestBuildIsIdempotent(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-1", SourceID: "api-gw", Observed: timelineBase, Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor: %v", err)
	}
	ingestEvent(t, builder, "ev-1", "batch-4", "api-gw", timelineBase.Add(time.Minute))
	ingestEvent(t, builder, "ev-2", "batch-4", "api-gw", timelineBase.Add(3*time.Minute))
	first, err := builder.Build("batch-4")
	if err != nil {
		t.Fatalf("first Build: %v", err)
	}
	second, err := builder.Build("batch-4")
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if !reflect.DeepEqual(first.Entries, second.Entries) {
		t.Fatalf("Build is not idempotent: %+v vs %+v", first.Entries, second.Entries)
	}
}

func TestExportEnforcesLimit(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-1", SourceID: "api-gw", Observed: timelineBase, Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor: %v", err)
	}
	ingestEvent(t, builder, "ev-1", "batch-5", "api-gw", timelineBase.Add(time.Minute))
	if _, err := builder.Export("batch-5", 0); !errors.Is(err, impl.ErrExportLimit) {
		t.Fatalf("zero export limit error = %v, want ErrExportLimit", err)
	}
	if _, err := builder.Export("batch-5", 4); !errors.Is(err, impl.ErrExportLimit) {
		t.Fatalf("export limit above cap error = %v, want ErrExportLimit", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-1", SourceID: "api-gw", Observed: timelineBase.Add(5 * time.Minute), Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor: %v", err)
	}
	ingestEvent(t, builder, "ev-1", "batch-6", "api-gw", timelineBase.Add(6*time.Minute))
	data, err := builder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}
	restored := impl.NewIncidentTimelineBuilder(timelineConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := restored.Count("batch-6"); got != 1 {
		t.Fatalf("Count after Restore = %d, want 1", got)
	}
	offset, err := restored.Offset("api-gw")
	if err != nil {
		t.Fatalf("Offset after Restore: %v", err)
	}
	if offset != 5*time.Minute {
		t.Fatalf("restored offset = %v, want 5m", offset)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	if err := builder.Restore([]byte("broken-timeline")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
}

func TestConcurrentIngestCountsAll(t *testing.T) {
	builder := impl.NewIncidentTimelineBuilder(timelineConfig())
	addSource(t, builder, "api-gw", 1)
	if _, err := builder.RecordAnchor(impl.Anchor{ID: "a-1", SourceID: "api-gw", Observed: timelineBase, Actual: timelineBase}); err != nil {
		t.Fatalf("RecordAnchor: %v", err)
	}
	const workers = 8
	const perWorker = 5
	var wg sync.WaitGroup
	errCh := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				id := "ev-" + string(rune('a'+worker)) + "-" + string(rune('0'+i))
				err := builder.Ingest(impl.Event{ID: id, BatchID: "batch-7", SourceID: "api-gw", Observed: timelineBase})
				if err != nil {
					errCh <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent Ingest error: %v", err)
	}
	if got := builder.Count("batch-7"); got != workers*perWorker {
		t.Fatalf("Count = %d, want %d", got, workers*perWorker)
	}
}
