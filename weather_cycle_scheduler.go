package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	PhaseDay   = "day"
	PhaseNight = "night"
)

var (
	ErrNoRegions     = errors.New("no regions configured")
	ErrBadAdjacency  = errors.New("adjacency must be symmetric and match region count")
	ErrRegionLimit   = errors.New("region limit reached")
	ErrFrontLimit    = errors.New("active front limit reached")
	ErrUnknownRegion = errors.New("unknown region")
	ErrBadDuration   = errors.New("front duration must be positive")
	ErrBackwardTick  = errors.New("target tick is not ahead of current tick")
	ErrBadSnapshot   = errors.New("invalid weather snapshot")
)

type WeatherConfig struct {
	TicksPerPhase int
	MaxRegions    int
	MaxFronts     int
	MaxSpread     int
	AutoSpawn     bool
	Seed          uint64
}

type Front struct {
	ID        int
	Kind      string
	Region    int
	Remaining int
	Depth     int
}

type RegionState struct {
	RegionID  int
	Name      string
	Weather   string
	Remaining int
	Hazard    string
	Phase     string
}

type AdvanceResult struct {
	Tick      int64
	Phase     string
	Spread    int
	Dissolved int
}

type WeatherCycleScheduler struct {
	cfg WeatherConfig
}

func NewWeatherCycleScheduler(cfg WeatherConfig, regions []string, adjacency [][]int) (*WeatherCycleScheduler, error) {
	return &WeatherCycleScheduler{cfg: cfg}, nil
}

func (s *WeatherCycleScheduler) Tick() (AdvanceResult, error) {
	return AdvanceResult{}, errNotImplemented
}

func (s *WeatherCycleScheduler) AdvanceTo(tick int64) (AdvanceResult, error) {
	return AdvanceResult{}, errNotImplemented
}

func (s *WeatherCycleScheduler) TickCount() int64 { return 0 }

func (s *WeatherCycleScheduler) Phase() string { return "" }

func (s *WeatherCycleScheduler) RegionState(id int) (RegionState, bool) {
	return RegionState{}, false
}

func (s *WeatherCycleScheduler) Regions() []RegionState { return nil }

func (s *WeatherCycleScheduler) ActiveFronts() int { return 0 }

func (s *WeatherCycleScheduler) InjectFront(kind string, region int, duration int) error {
	return errNotImplemented
}

func (s *WeatherCycleScheduler) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (s *WeatherCycleScheduler) Restore(data []byte) error { return errNotImplemented }
