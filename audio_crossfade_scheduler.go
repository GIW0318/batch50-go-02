package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidConfig      = errors.New("invalid crossfade config")
	ErrInvalidClip        = errors.New("invalid clip")
	ErrDuplicateClip      = errors.New("clip already registered")
	ErrOverlapOutOfRange  = errors.New("overlap outside allowed range")
	ErrSameClip           = errors.New("from and to clips must differ")
	ErrNegativePosition   = errors.New("negative schedule position")
	ErrFadeNotFound       = errors.New("fade not found")
	ErrFadeConflict       = errors.New("fade conflicts with an existing fade")
	ErrFadeOverlap        = errors.New("fades overlap")
	ErrPositionOutOfRange = errors.New("fade position out of range")
	ErrBadSnapshot        = errors.New("invalid crossfade snapshot")
)

// CrossfadeConfig bounds the overlap length measured in samples.
type CrossfadeConfig struct {
	MinOverlapSamples     int
	DefaultOverlapSamples int
	MaxOverlapSamples     int
}

// Clip is one audio source taking part in a switch.
type Clip struct {
	ID            string
	SampleRate    int
	LengthSamples int
}

// Fade is a scheduled crossfade on the output sample timeline.
type Fade struct {
	ID             string
	From           string
	To             string
	StartSample    int64
	EndSample      int64
	OverlapSamples int
}

// GainPair is the equal power gain of the outgoing and incoming clip.
type GainPair struct {
	Out float64
	In  float64
}

// SpliceResult reports the usable crossfade window at splice time.
type SpliceResult struct {
	FadeID      string
	CrossStart  int64
	CrossEnd    int64
	Truncated   bool
	TailSamples int
}

// SchedulerStats summarises the active crossfade plan.
type SchedulerStats struct {
	Fades        int
	ActiveFades  int
	TotalOverlap int
	Truncated    int
}

// AudioCrossfadeScheduler plans crossfades between consecutive audio clips.
type AudioCrossfadeScheduler struct {
	mu        sync.Mutex
	cfg       CrossfadeConfig
	clips     map[string]Clip
	fades     map[string]Fade
	order     []string
	overlap   map[string]int
	canceled  map[string]bool
	truncated int
	seq       int
}

func NewAudioCrossfadeScheduler(cfg CrossfadeConfig) (*AudioCrossfadeScheduler, error) {
	return &AudioCrossfadeScheduler{
		cfg:      cfg,
		clips:    map[string]Clip{},
		fades:    map[string]Fade{},
		overlap:  map[string]int{},
		canceled: map[string]bool{},
	}, nil
}

func (s *AudioCrossfadeScheduler) RegisterClip(c Clip) error {
	return errNotImplemented
}

func (s *AudioCrossfadeScheduler) SetOverlap(from, to string, samples int) error {
	return errNotImplemented
}

func (s *AudioCrossfadeScheduler) Schedule(from, to string, atSample int64) (Fade, error) {
	return Fade{}, errNotImplemented
}

func (s *AudioCrossfadeScheduler) GainAt(fadeID string, position float64) (GainPair, error) {
	return GainPair{}, errNotImplemented
}

func (s *AudioCrossfadeScheduler) Splice(fadeID string) (SpliceResult, error) {
	return SpliceResult{}, errNotImplemented
}

func (s *AudioCrossfadeScheduler) Validate() error {
	return errNotImplemented
}

func (s *AudioCrossfadeScheduler) Cancel(fadeID string) error {
	return errNotImplemented
}

func (s *AudioCrossfadeScheduler) Stats() SchedulerStats {
	return SchedulerStats{}
}

func (s *AudioCrossfadeScheduler) Fades() []Fade {
	return nil
}

func (s *AudioCrossfadeScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *AudioCrossfadeScheduler) Restore(data []byte) error {
	return errNotImplemented
}
