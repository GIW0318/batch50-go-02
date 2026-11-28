package task

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-av-04"
)

func testTone(sampleRate int, seconds float64, freqs []float64) []float32 {
	n := int(float64(sampleRate) * seconds)
	pcm := make([]float32, n)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(sampleRate)
		var v float64
		for k, f := range freqs {
			v += 0.2 * math.Sin(2*math.Pi*f*t+float64(k))
		}
		pcm[i] = float32(v)
	}
	return pcm
}

func matcherAt(t *testing.T, sampleRate int, edges []int) *impl.AudioFingerprintMatcher {
	t.Helper()
	m := impl.NewAudioFingerprintMatcher()
	if err := m.SetSampleRate(sampleRate); err != nil {
		t.Fatalf("SetSampleRate(%d) = %v, want nil", sampleRate, err)
	}
	if err := m.SetBandPlan(edges); err != nil {
		t.Fatalf("SetBandPlan(%v) = %v, want nil", edges, err)
	}
	return m
}

func TestSetSampleRateRejectsOutOfRange(t *testing.T) {
	m := impl.NewAudioFingerprintMatcher()
	for _, bad := range []int{-1, 0, 4000, 7999, 192001} {
		if err := m.SetSampleRate(bad); !errors.Is(err, impl.ErrBadSampleRate) {
			t.Fatalf("SetSampleRate(%d) = %v, want ErrBadSampleRate", bad, err)
		}
	}
	for _, good := range []int{8000, 44100, 192000} {
		if err := m.SetSampleRate(good); err != nil {
			t.Fatalf("SetSampleRate(%d) = %v, want nil", good, err)
		}
	}
}

func TestSetBandPlanRejectsInvalidEdges(t *testing.T) {
	m := impl.NewAudioFingerprintMatcher()
	if err := m.SetSampleRate(8000); err != nil {
		t.Fatalf("SetSampleRate(8000) = %v, want nil", err)
	}
	cases := [][]int{
		{2000, 1000, 3000},
		{1000},
		{},
		{200, 200, 3000},
		{100, 200, 5000},
	}
	for _, edges := range cases {
		if err := m.SetBandPlan(edges); !errors.Is(err, impl.ErrBadBandPlan) {
			t.Fatalf("SetBandPlan(%v) = %v, want ErrBadBandPlan", edges, err)
		}
	}
	if err := m.SetBandPlan([]int{200, 800, 1600, 2400, 3200}); err != nil {
		t.Fatalf("SetBandPlan(valid) = %v, want nil", err)
	}
}

func TestIngestRejectsBadInput(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	pcm := testTone(8000, 0.5, []float64{400, 1200, 2000})
	if err := m.Ingest("", pcm); !errors.Is(err, impl.ErrBadEntryID) {
		t.Fatalf("Ingest(empty id) = %v, want ErrBadEntryID", err)
	}
	if err := m.Ingest("   ", pcm); !errors.Is(err, impl.ErrBadEntryID) {
		t.Fatalf("Ingest(blank id) = %v, want ErrBadEntryID", err)
	}
	if err := m.Ingest("clip-a", nil); !errors.Is(err, impl.ErrEmptyInput) {
		t.Fatalf("Ingest(nil pcm) = %v, want ErrEmptyInput", err)
	}
}

func TestFinalizeRejectsUnknownEntry(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	if _, err := m.Finalize("ghost"); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("Finalize(ghost) = %v, want ErrUnknownEntry", err)
	}
}

func TestFingerprintRequiresFinalize(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	if err := m.Ingest("clip-a", testTone(8000, 0.5, []float64{400, 1200, 2000})); err != nil {
		t.Fatalf("Ingest = %v, want nil", err)
	}
	if _, err := m.Fingerprint("clip-a"); !errors.Is(err, impl.ErrNotFinalized) {
		t.Fatalf("Fingerprint before Finalize = %v, want ErrNotFinalized", err)
	}
}

func TestFingerprintRejectsUnknownEntry(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	if _, err := m.Fingerprint("ghost"); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("Fingerprint(ghost) = %v, want ErrUnknownEntry", err)
	}
}

func TestFinalizeReportsHashCount(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	pcm := testTone(8000, 1.0, []float64{400, 1200, 2000, 2800})
	if err := m.Ingest("clip-a", pcm); err != nil {
		t.Fatalf("Ingest = %v, want nil", err)
	}
	n, err := m.Finalize("clip-a")
	if err != nil {
		t.Fatalf("Finalize = %v, want nil", err)
	}
	hashes, err := m.Fingerprint("clip-a")
	if err != nil {
		t.Fatalf("Fingerprint = %v, want nil", err)
	}
	if len(hashes) != n {
		t.Fatalf("Fingerprint length = %d, want %d to match Finalize", len(hashes), n)
	}
	for i, h := range hashes {
		if h.Delta < 1 || h.Delta > impl.MaxPairWindow {
			t.Fatalf("hashes[%d].Delta = %d, want within 1..%d", i, h.Delta, impl.MaxPairWindow)
		}
		if h.AnchorFreq < 200 || h.AnchorFreq > 3200 || h.TargetFreq < 200 || h.TargetFreq > 3200 {
			t.Fatalf("hashes[%d] frequencies = %d/%d, want within 200..3200", i, h.AnchorFreq, h.TargetFreq)
		}
	}
	if got := m.Stats().Hashes; got != n {
		t.Fatalf("Stats().Hashes = %d, want %d", got, n)
	}
}

func TestQueryFindsIngestedClip(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	pcm := testTone(8000, 2.0, []float64{400, 1200, 2000, 2800})
	if err := m.Ingest("clip-a", pcm); err != nil {
		t.Fatalf("Ingest = %v, want nil", err)
	}
	if _, err := m.Finalize("clip-a"); err != nil {
		t.Fatalf("Finalize = %v, want nil", err)
	}
	matches, err := m.Query(pcm)
	if err != nil {
		t.Fatalf("Query = %v, want nil", err)
	}
	if len(matches) == 0 {
		t.Fatal("Query returned no matches for the ingested clip")
	}
	if matches[0].ID != "clip-a" {
		t.Fatalf("top match ID = %q, want clip-a", matches[0].ID)
	}
	if matches[0].Score <= 0 {
		t.Fatalf("top match score = %d, want positive", matches[0].Score)
	}
}

func TestVoteBuildsOffsetHistogram(t *testing.T) {
	m := impl.NewAudioFingerprintMatcher()
	hashes := []impl.Hash{
		{AnchorFreq: 400, TargetFreq: 1200, Delta: 5},
		{AnchorFreq: 450, TargetFreq: 1300, Delta: 5},
		{AnchorFreq: 500, TargetFreq: 1400, Delta: 7},
	}
	offsets, err := m.Vote(hashes)
	if err != nil {
		t.Fatalf("Vote = %v, want nil", err)
	}
	if len(offsets) != 2 {
		t.Fatalf("Vote returned %d offsets, want 2", len(offsets))
	}
	if offsets[0].Offset != 5 || offsets[0].Votes != 2 {
		t.Fatalf("offsets[0] = %+v, want offset 5 votes 2", offsets[0])
	}
	if offsets[1].Offset != 7 || offsets[1].Votes != 1 {
		t.Fatalf("offsets[1] = %+v, want offset 7 votes 1", offsets[1])
	}
}

func TestVoteRejectsEmptyHashes(t *testing.T) {
	m := impl.NewAudioFingerprintMatcher()
	if _, err := m.Vote(nil); !errors.Is(err, impl.ErrEmptyInput) {
		t.Fatalf("Vote(nil) = %v, want ErrEmptyInput", err)
	}
	if _, err := m.Vote([]impl.Hash{}); !errors.Is(err, impl.ErrEmptyInput) {
		t.Fatalf("Vote(empty) = %v, want ErrEmptyInput", err)
	}
}

func TestMatchRejectsNegativeMinScore(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	pcm := testTone(8000, 0.5, []float64{400, 1200, 2000})
	if err := m.Ingest("clip-a", pcm); err != nil {
		t.Fatalf("Ingest = %v, want nil", err)
	}
	if _, err := m.Finalize("clip-a"); err != nil {
		t.Fatalf("Finalize = %v, want nil", err)
	}
	if _, err := m.Match("clip-a", -1); !errors.Is(err, impl.ErrBadMinScore) {
		t.Fatalf("Match with negative minScore = %v, want ErrBadMinScore", err)
	}
	if _, err := m.Match("ghost", 1); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("Match(ghost) = %v, want ErrUnknownEntry", err)
	}
}

func TestSetQuotaRejectsNonPositive(t *testing.T) {
	m := impl.NewAudioFingerprintMatcher()
	cases := []impl.Quota{
		{MaxEntries: 0, MaxSeconds: 60, MaxHashes: 100},
		{MaxEntries: 4, MaxSeconds: 0, MaxHashes: 100},
		{MaxEntries: 4, MaxSeconds: 60, MaxHashes: -1},
	}
	for _, q := range cases {
		if err := m.SetQuota(q); !errors.Is(err, impl.ErrBadQuota) {
			t.Fatalf("SetQuota(%+v) = %v, want ErrBadQuota", q, err)
		}
	}
	if err := m.SetQuota(impl.Quota{MaxEntries: 4, MaxSeconds: 30, MaxHashes: 2000}); err != nil {
		t.Fatalf("SetQuota(valid) = %v, want nil", err)
	}
}

func TestQuotaRejectsSecondEntryAndCountsStats(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	if err := m.SetQuota(impl.Quota{MaxEntries: 1, MaxSeconds: 60, MaxHashes: 5000}); err != nil {
		t.Fatalf("SetQuota = %v, want nil", err)
	}
	if err := m.Ingest("clip-a", testTone(8000, 0.5, []float64{400, 1200, 2000})); err != nil {
		t.Fatalf("Ingest(clip-a) = %v, want nil", err)
	}
	if _, err := m.Finalize("clip-a"); err != nil {
		t.Fatalf("Finalize(clip-a) = %v, want nil", err)
	}
	if err := m.Ingest("clip-b", testTone(8000, 0.5, []float64{500, 1500, 2500})); err != nil {
		t.Fatalf("Ingest(clip-b) = %v, want nil", err)
	}
	if _, err := m.Finalize("clip-b"); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("Finalize(clip-b) = %v, want ErrQuotaExceeded", err)
	}
	if got := m.Stats().Entries; got != 1 {
		t.Fatalf("Stats().Entries = %d, want 1 after quota rejection", got)
	}
}

func TestSnapshotRestoreKeepsIndex(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	pcm := testTone(8000, 1.0, []float64{400, 1200, 2000, 2800})
	if err := m.Ingest("clip-a", pcm); err != nil {
		t.Fatalf("Ingest = %v, want nil", err)
	}
	if _, err := m.Finalize("clip-a"); err != nil {
		t.Fatalf("Finalize = %v, want nil", err)
	}
	before, err := m.Fingerprint("clip-a")
	if err != nil {
		t.Fatalf("Fingerprint = %v, want nil", err)
	}
	snap, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot = %v, want nil", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}
	restored := impl.NewAudioFingerprintMatcher()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore = %v, want nil", err)
	}
	after, err := restored.Fingerprint("clip-a")
	if err != nil {
		t.Fatalf("restored Fingerprint = %v, want nil", err)
	}
	if len(after) != len(before) {
		t.Fatalf("restored hash count = %d, want %d", len(after), len(before))
	}
	for i := range before {
		if after[i] != before[i] {
			t.Fatalf("restored hashes[%d] = %+v, want %+v", i, after[i], before[i])
		}
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
}

func TestConcurrentIngestDistinctIDs(t *testing.T) {
	m := matcherAt(t, 8000, []int{200, 800, 1600, 2400, 3200})
	if err := m.SetQuota(impl.Quota{MaxEntries: 8, MaxSeconds: 60, MaxHashes: 40000}); err != nil {
		t.Fatalf("SetQuota = %v, want nil", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("clip-%d", idx)
			pcm := testTone(8000, 0.5, []float64{300 + 100*float64(idx), 1100 + 100*float64(idx), 2100 + 100*float64(idx)})
			if err := m.Ingest(id, pcm); err != nil {
				t.Errorf("Ingest(%s) = %v, want nil", id, err)
				return
			}
			if _, err := m.Finalize(id); err != nil {
				t.Errorf("Finalize(%s) = %v, want nil", id, err)
			}
		}(i)
	}
	wg.Wait()
	if got := m.Stats().Entries; got != 8 {
		t.Fatalf("Stats().Entries = %d, want 8", got)
	}
}
