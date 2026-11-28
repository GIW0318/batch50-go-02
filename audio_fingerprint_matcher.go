package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBadSampleRate = errors.New("unsupported sample rate")
	ErrBadBandPlan   = errors.New("invalid band plan")
	ErrBadEntryID    = errors.New("entry id is empty")
	ErrEmptyInput    = errors.New("empty pcm input")
	ErrUnknownEntry  = errors.New("unknown entry")
	ErrNotFinalized  = errors.New("entry is not finalized")
	ErrQuotaExceeded = errors.New("quota exceeded")
	ErrBadQuota      = errors.New("invalid quota")
	ErrBadMinScore   = errors.New("negative minimum score")
	ErrBadSnapshot   = errors.New("invalid snapshot")
)

const (
	FrameSize     = 1024
	MaxPairWindow = 64
	MinBands      = 3
	MaxBands      = 8
)

// Hash is a paired peak fingerprint: anchor band, target band and frame delta.
type Hash struct {
	AnchorFreq int
	TargetFreq int
	Delta      int
}

// Match is one retrieval candidate with its offset and vote score.
type Match struct {
	ID     string
	Offset int
	Score  int
}

// Offset is one histogram bucket of the offset vote.
type Offset struct {
	Offset int
	Votes  int
}

// Quota caps the index size and per-entry cost.
type Quota struct {
	MaxEntries int
	MaxSeconds int
	MaxHashes  int
}

// Stats reports index counters.
type Stats struct {
	Entries int
	Hashes  int
	Queries int
}

// AudioFingerprintMatcher extracts paired peak hashes and votes by offset.
type AudioFingerprintMatcher struct {
	sampleRate int
	bandPlan   []int
	quota      Quota
}

func NewAudioFingerprintMatcher() *AudioFingerprintMatcher {
	return &AudioFingerprintMatcher{
		sampleRate: 8000,
		bandPlan:   []int{200, 800, 1600, 2400, 3200},
		quota:      Quota{MaxEntries: 16, MaxSeconds: 60, MaxHashes: 5000},
	}
}

func (m *AudioFingerprintMatcher) SetSampleRate(hz int) error { return errNotImplemented }

func (m *AudioFingerprintMatcher) SetBandPlan(edges []int) error { return errNotImplemented }

func (m *AudioFingerprintMatcher) Ingest(id string, pcm []float32) error {
	return errNotImplemented
}

func (m *AudioFingerprintMatcher) Finalize(id string) (int, error) {
	return 0, errNotImplemented
}

func (m *AudioFingerprintMatcher) Fingerprint(id string) ([]Hash, error) {
	return nil, errNotImplemented
}

func (m *AudioFingerprintMatcher) Query(pcm []float32) ([]Match, error) {
	return nil, errNotImplemented
}

func (m *AudioFingerprintMatcher) Vote(hashes []Hash) ([]Offset, error) {
	return nil, errNotImplemented
}

func (m *AudioFingerprintMatcher) Match(id string, minScore int) (Match, error) {
	return Match{}, errNotImplemented
}

func (m *AudioFingerprintMatcher) SetQuota(q Quota) error { return errNotImplemented }

func (m *AudioFingerprintMatcher) Stats() Stats { return Stats{} }

func (m *AudioFingerprintMatcher) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (m *AudioFingerprintMatcher) Restore(data []byte) error { return errNotImplemented }
