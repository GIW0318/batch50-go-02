package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-data-analysis-01"
)

func newLedger(maxHistograms, maxBuckets int) *impl.HistogramMergeLedger {
	return impl.NewHistogramMergeLedger(impl.Limits{
		MaxHistograms: maxHistograms,
		MaxBuckets:    maxBuckets,
	})
}

func defineLatency(t *testing.T, ledger *impl.HistogramMergeLedger) {
	t.Helper()
	if err := ledger.Define("latency", []float64{10, 20}); err != nil {
		t.Fatalf("Define latency failed: %v", err)
	}
}

func TestDefineRejectsBlankName(t *testing.T) {
	ledger := newLedger(4, 8)
	if err := ledger.Define("   ", []float64{1, 2}); !errors.Is(err, impl.ErrBlankName) {
		t.Fatalf("blank name error = %v, want ErrBlankName", err)
	}
}

func TestDefineRejectsUnsortedBounds(t *testing.T) {
	ledger := newLedger(4, 8)
	if err := ledger.Define("latency", []float64{5, 5, 10}); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("duplicate bound error = %v, want ErrInvalidBounds", err)
	}
	if err := ledger.Define("latency", []float64{10, 2}); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("descending bound error = %v, want ErrInvalidBounds", err)
	}
	if err := ledger.Define("latency", []float64{10}); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("single bound error = %v, want ErrInvalidBounds", err)
	}
}

func TestDefineRejectsNonFiniteBounds(t *testing.T) {
	ledger := newLedger(4, 8)
	if err := ledger.Define("latency", []float64{1, math.Inf(1)}); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("infinite bound error = %v, want ErrInvalidBounds", err)
	}
	if err := ledger.Define("latency", []float64{1, math.NaN()}); !errors.Is(err, impl.ErrInvalidBounds) {
		t.Fatalf("NaN bound error = %v, want ErrInvalidBounds", err)
	}
}

func TestDefineEnforcesBucketLimit(t *testing.T) {
	ledger := newLedger(4, 2)
	if err := ledger.Define("latency", []float64{1, 2, 3}); !errors.Is(err, impl.ErrBucketLimit) {
		t.Fatalf("three bounds with MaxBuckets two error = %v, want ErrBucketLimit", err)
	}
	if err := ledger.Define("latency", []float64{1, 2}); err != nil {
		t.Fatalf("two bounds with MaxBuckets two failed: %v", err)
	}
}

func TestDefineEnforcesHistogramLimit(t *testing.T) {
	ledger := newLedger(1, 4)
	if err := ledger.Define("latency", []float64{1, 2}); err != nil {
		t.Fatalf("first Define failed: %v", err)
	}
	if err := ledger.Define("errors", []float64{1, 2}); !errors.Is(err, impl.ErrHistogramLimit) {
		t.Fatalf("second histogram error = %v, want ErrHistogramLimit", err)
	}
}

func TestObserveRejectsUnknownHistogram(t *testing.T) {
	ledger := newLedger(2, 4)
	if err := ledger.Observe("latency", 3); !errors.Is(err, impl.ErrUnknownHistogram) {
		t.Fatalf("observe unknown error = %v, want ErrUnknownHistogram", err)
	}
}

func TestObserveRejectsValueBelowFirstBound(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	if err := ledger.Observe("latency", 9.5); !errors.Is(err, impl.ErrValueOutOfRange) {
		t.Fatalf("below range error = %v, want ErrValueOutOfRange", err)
	}
	if err := ledger.Observe("latency", math.Inf(-1)); !errors.Is(err, impl.ErrInvalidValue) {
		t.Fatalf("infinite value error = %v, want ErrInvalidValue", err)
	}
}

func TestObserveUpdatesCountAndSum(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	for _, v := range []float64{10, 15, 25} {
		if err := ledger.Observe("latency", v); err != nil {
			t.Fatalf("Observe(%v) failed: %v", v, err)
		}
	}
	if got := ledger.Count("latency"); got != 3 {
		t.Fatalf("Count = %d, want 3", got)
	}
	if got := ledger.Sum("latency"); got != 50 {
		t.Fatalf("Sum = %v, want 50", got)
	}
}

func TestBucketsUseLeftClosedRightOpenIntervals(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	for _, v := range []float64{10, 19.5, 20, 40} {
		if err := ledger.Observe("latency", v); err != nil {
			t.Fatalf("Observe(%v) failed: %v", v, err)
		}
	}
	buckets := ledger.Buckets("latency")
	if len(buckets) != 2 {
		t.Fatalf("bucket count = %d, want 2", len(buckets))
	}
	if buckets[0].Lower != 10 || buckets[0].Upper != 20 || buckets[0].Count != 2 {
		t.Fatalf("first bucket = %+v, want [10,20) with 2 observations", buckets[0])
	}
	if buckets[1].Lower != 20 || !math.IsInf(buckets[1].Upper, 1) || buckets[1].Count != 2 {
		t.Fatalf("last bucket = %+v, want [20,+Inf) with 2 observations", buckets[1])
	}
}

func TestQuantileInterpolatesInsideBucket(t *testing.T) {
	ledger := newLedger(2, 4)
	if err := ledger.Define("latency", []float64{0, 10}); err != nil {
		t.Fatalf("Define latency failed: %v", err)
	}
	for _, v := range []float64{2, 4, 6, 8} {
		if err := ledger.Observe("latency", v); err != nil {
			t.Fatalf("Observe(%v) failed: %v", v, err)
		}
	}
	q, err := ledger.Quantile("latency", 0.5)
	if err != nil {
		t.Fatalf("Quantile(0.5) failed: %v", err)
	}
	if q != 5 {
		t.Fatalf("Quantile(0.5) = %v, want 5", q)
	}
}

func TestQuantileRejectsBadFraction(t *testing.T) {
	ledger := newLedger(2, 4)
	if err := ledger.Define("latency", []float64{0, 10}); err != nil {
		t.Fatalf("Define latency failed: %v", err)
	}
	if err := ledger.Observe("latency", 4); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if _, err := ledger.Quantile("latency", 1.2); !errors.Is(err, impl.ErrInvalidQuantile) {
		t.Fatalf("q=1.2 error = %v, want ErrInvalidQuantile", err)
	}
	if _, err := ledger.Quantile("latency", -0.1); !errors.Is(err, impl.ErrInvalidQuantile) {
		t.Fatalf("q=-0.1 error = %v, want ErrInvalidQuantile", err)
	}
}

func TestMergeRejectsBoundsMismatch(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	other := impl.Snapshot{
		Name:   "latency",
		Bounds: []float64{10, 30},
		Counts: []int64{1, 1},
		Total:  2,
	}
	if err := ledger.Merge("latency", other); !errors.Is(err, impl.ErrBucketMismatch) {
		t.Fatalf("mismatched bounds error = %v, want ErrBucketMismatch", err)
	}
}

func TestMergeAddsCountsFromSnapshot(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	other := impl.Snapshot{
		Name:   "latency",
		Bounds: []float64{10, 20},
		Counts: []int64{2, 3},
		Total:  5,
		Sum:    40,
	}
	if err := ledger.Merge("latency", other); err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if got := ledger.Count("latency"); got != 5 {
		t.Fatalf("Count after merge = %d, want 5", got)
	}
	if got := ledger.Sum("latency"); got != 40 {
		t.Fatalf("Sum after merge = %v, want 40", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	if err := ledger.Observe("latency", 12); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if err := ledger.Observe("latency", 22); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(2, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Count("latency"); got != 2 {
		t.Fatalf("restored Count = %d, want 2", got)
	}
	if got := restored.Sum("latency"); got != 34 {
		t.Fatalf("restored Sum = %v, want 34", got)
	}
}

func TestConcurrentObserveKeepsTotal(t *testing.T) {
	ledger := newLedger(2, 4)
	defineLatency(t, ledger)
	const workers = 8
	const perWorker = 25
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := ledger.Observe("latency", 15); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Observe failed: %v", err)
	}
	if got := ledger.Count("latency"); got != workers*perWorker {
		t.Fatalf("Count after concurrent observes = %d, want %d", got, workers*perWorker)
	}
}
