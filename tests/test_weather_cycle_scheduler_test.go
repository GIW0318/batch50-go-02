package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other2-05"
)

func weatherRegions() []string {
	return []string{"alpha", "beta", "gamma", "delta"}
}

func weatherAdjacency() [][]int {
	return [][]int{
		{1, 3},
		{0, 2},
		{1, 3},
		{0, 2},
	}
}

func weatherConfig() impl.WeatherConfig {
	return impl.WeatherConfig{
		TicksPerPhase: 2,
		MaxRegions:    8,
		MaxFronts:     6,
		MaxSpread:     2,
		AutoSpawn:     false,
		Seed:          777,
	}
}

func newWeatherScheduler(t *testing.T, cfg impl.WeatherConfig) *impl.WeatherCycleScheduler {
	t.Helper()
	scheduler, err := impl.NewWeatherCycleScheduler(cfg, weatherRegions(), weatherAdjacency())
	if err != nil {
		t.Fatalf("NewWeatherCycleScheduler: %v", err)
	}
	if scheduler == nil {
		t.Fatal("NewWeatherCycleScheduler returned nil")
	}
	return scheduler
}

func TestNewRejectsEmptyRegions(t *testing.T) {
	if _, err := impl.NewWeatherCycleScheduler(weatherConfig(), nil, nil); !errors.Is(err, impl.ErrNoRegions) {
		t.Fatalf("empty region error = %v, want ErrNoRegions", err)
	}
}

func TestNewRejectsAsymmetricAdjacency(t *testing.T) {
	adjacency := [][]int{
		{1},
		{0, 2},
		{1, 3},
		{},
	}
	if _, err := impl.NewWeatherCycleScheduler(weatherConfig(), weatherRegions(), adjacency); !errors.Is(err, impl.ErrBadAdjacency) {
		t.Fatalf("asymmetric adjacency error = %v, want ErrBadAdjacency", err)
	}
}

func TestNewRejectsAdjacencySizeMismatch(t *testing.T) {
	adjacency := [][]int{
		{1},
		{0, 2},
		{1},
	}
	if _, err := impl.NewWeatherCycleScheduler(weatherConfig(), weatherRegions(), adjacency); !errors.Is(err, impl.ErrBadAdjacency) {
		t.Fatalf("short adjacency error = %v, want ErrBadAdjacency", err)
	}
}

func TestTickZeroStartsDayPhase(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if got := scheduler.TickCount(); got != 0 {
		t.Fatalf("tick count = %d, want 0", got)
	}
	if got := scheduler.Phase(); got != impl.PhaseDay {
		t.Fatalf("phase = %q, want %q", got, impl.PhaseDay)
	}
	if _, ok := scheduler.RegionState(99); ok {
		t.Fatal("RegionState(99) reported an unknown region as present")
	}
}

func TestPhaseFlipsAtTickBoundary(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("first Tick: %v", err)
	}
	if got := scheduler.Phase(); got != impl.PhaseDay {
		t.Fatalf("phase after one tick = %q, want %q", got, impl.PhaseDay)
	}
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("second Tick: %v", err)
	}
	if got := scheduler.Phase(); got != impl.PhaseNight {
		t.Fatalf("phase after two ticks = %q, want %q", got, impl.PhaseNight)
	}
	if got := scheduler.TickCount(); got != 2 {
		t.Fatalf("tick count = %d, want 2", got)
	}
}

func TestSameSeedProducesSameWeather(t *testing.T) {
	cfg := weatherConfig()
	cfg.AutoSpawn = true
	cfg.Seed = 4242
	left := newWeatherScheduler(t, cfg)
	right := newWeatherScheduler(t, cfg)
	for i := 0; i < 6; i++ {
		if _, err := left.Tick(); err != nil {
			t.Fatalf("left tick %d: %v", i, err)
		}
		if _, err := right.Tick(); err != nil {
			t.Fatalf("right tick %d: %v", i, err)
		}
	}
	for region := 0; region < 4; region++ {
		leftState, ok := left.RegionState(region)
		if !ok {
			t.Fatalf("left region %d missing", region)
		}
		rightState, ok := right.RegionState(region)
		if !ok {
			t.Fatalf("right region %d missing", region)
		}
		if leftState.Weather != rightState.Weather {
			t.Fatalf("region %d weather %q vs %q", region, leftState.Weather, rightState.Weather)
		}
		if leftState.Remaining != rightState.Remaining {
			t.Fatalf("region %d remaining %d vs %d", region, leftState.Remaining, rightState.Remaining)
		}
	}
	if left.ActiveFronts() != right.ActiveFronts() {
		t.Fatalf("active fronts %d vs %d", left.ActiveFronts(), right.ActiveFronts())
	}
}

func TestInjectFrontMarksRegionWeather(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if err := scheduler.InjectFront("rain", 0, 5); err != nil {
		t.Fatalf("InjectFront: %v", err)
	}
	state, ok := scheduler.RegionState(0)
	if !ok {
		t.Fatal("RegionState(0) missing")
	}
	if state.Weather != "rain" {
		t.Fatalf("region 0 weather = %q, want rain", state.Weather)
	}
	if state.Remaining != 5 {
		t.Fatalf("region 0 remaining = %d, want 5", state.Remaining)
	}
	if state.Hazard == "" {
		t.Fatal("rain front produced an empty hazard hint")
	}
}

func TestInjectFrontRejectsBadRegionAndDuration(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if err := scheduler.InjectFront("snow", 9, 3); !errors.Is(err, impl.ErrUnknownRegion) {
		t.Fatalf("unknown region error = %v, want ErrUnknownRegion", err)
	}
	if err := scheduler.InjectFront("snow", 1, 0); !errors.Is(err, impl.ErrBadDuration) {
		t.Fatalf("zero duration error = %v, want ErrBadDuration", err)
	}
	if got := scheduler.ActiveFronts(); got != 0 {
		t.Fatalf("active fronts = %d, want 0", got)
	}
}

func TestFrontSpreadsToNeighbor(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if err := scheduler.InjectFront("rain", 0, 5); err != nil {
		t.Fatalf("InjectFront: %v", err)
	}
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	state, ok := scheduler.RegionState(1)
	if !ok {
		t.Fatal("RegionState(1) missing")
	}
	if state.Weather != "rain" {
		t.Fatalf("neighbour weather = %q, want rain", state.Weather)
	}
}

func TestFrontDoesNotReachNonAdjacentRegion(t *testing.T) {
	cfg := weatherConfig()
	cfg.MaxSpread = 1
	scheduler := newWeatherScheduler(t, cfg)
	if err := scheduler.InjectFront("rain", 0, 5); err != nil {
		t.Fatalf("InjectFront: %v", err)
	}
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	state, ok := scheduler.RegionState(2)
	if !ok {
		t.Fatal("RegionState(2) missing")
	}
	if state.Weather == "rain" {
		t.Fatal("front crossed two hops in one tick")
	}
}

func TestFrontDissolvesAfterDuration(t *testing.T) {
	cfg := weatherConfig()
	cfg.MaxSpread = 1
	scheduler := newWeatherScheduler(t, cfg)
	if err := scheduler.InjectFront("fog", 0, 2); err != nil {
		t.Fatalf("InjectFront: %v", err)
	}
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("first tick: %v", err)
	}
	second, err := scheduler.Tick()
	if err != nil {
		t.Fatalf("second tick: %v", err)
	}
	if second.Dissolved < 1 {
		t.Fatalf("dissolved fronts = %d, want at least 1", second.Dissolved)
	}
	state, ok := scheduler.RegionState(0)
	if !ok {
		t.Fatal("RegionState(0) missing")
	}
	if state.Weather == "fog" {
		t.Fatal("expired fog front still reported on region 0")
	}
	if state.Remaining != 0 {
		t.Fatalf("region 0 remaining = %d, want 0 after expiry", state.Remaining)
	}
}

func TestFrontLimitEnforced(t *testing.T) {
	cfg := weatherConfig()
	cfg.MaxFronts = 2
	scheduler := newWeatherScheduler(t, cfg)
	if err := scheduler.InjectFront("rain", 0, 4); err != nil {
		t.Fatalf("first InjectFront: %v", err)
	}
	if err := scheduler.InjectFront("snow", 1, 4); err != nil {
		t.Fatalf("second InjectFront: %v", err)
	}
	if err := scheduler.InjectFront("fog", 2, 4); !errors.Is(err, impl.ErrFrontLimit) {
		t.Fatalf("third InjectFront error = %v, want ErrFrontLimit", err)
	}
	if got := scheduler.ActiveFronts(); got != 2 {
		t.Fatalf("active fronts = %d, want 2", got)
	}
}

func TestAdvanceToEqualsSequentialTicks(t *testing.T) {
	cfg := weatherConfig()
	bulk := newWeatherScheduler(t, cfg)
	step := newWeatherScheduler(t, cfg)
	for _, scheduler := range []*impl.WeatherCycleScheduler{bulk, step} {
		if err := scheduler.InjectFront("snow", 0, 6); err != nil {
			t.Fatalf("InjectFront: %v", err)
		}
	}
	if _, err := bulk.AdvanceTo(3); err != nil {
		t.Fatalf("AdvanceTo: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := step.Tick(); err != nil {
			t.Fatalf("step tick %d: %v", i, err)
		}
	}
	if bulk.TickCount() != step.TickCount() {
		t.Fatalf("tick counts %d vs %d", bulk.TickCount(), step.TickCount())
	}
	if bulk.Phase() != step.Phase() {
		t.Fatalf("phases %q vs %q", bulk.Phase(), step.Phase())
	}
	if bulk.ActiveFronts() != step.ActiveFronts() {
		t.Fatalf("active fronts %d vs %d", bulk.ActiveFronts(), step.ActiveFronts())
	}
	for region := 0; region < 4; region++ {
		bulkState, ok := bulk.RegionState(region)
		if !ok {
			t.Fatalf("bulk region %d missing", region)
		}
		stepState, ok := step.RegionState(region)
		if !ok {
			t.Fatalf("step region %d missing", region)
		}
		if bulkState.Weather != stepState.Weather || bulkState.Remaining != stepState.Remaining {
			t.Fatalf("region %d differs: %+v vs %+v", region, bulkState, stepState)
		}
	}
}

func TestSnapshotRestoreKeepsPhaseAndFronts(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if err := scheduler.InjectFront("storm", 0, 6); err != nil {
		t.Fatalf("InjectFront: %v", err)
	}
	if _, err := scheduler.Tick(); err != nil {
		t.Fatalf("first Tick: %v", err)
	}
	data, err := scheduler.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := scheduler.Tick(); err != nil {
			t.Fatalf("extra tick %d: %v", i, err)
		}
	}
	if err := scheduler.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := scheduler.TickCount(); got != 1 {
		t.Fatalf("tick count after restore = %d, want 1", got)
	}
	state, ok := scheduler.RegionState(0)
	if !ok {
		t.Fatal("RegionState(0) missing")
	}
	if state.Weather != "storm" {
		t.Fatalf("region 0 weather after restore = %q, want storm", state.Weather)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	scheduler := newWeatherScheduler(t, weatherConfig())
	if err := scheduler.Restore([]byte("not-a-weather-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if got := scheduler.TickCount(); got != 0 {
		t.Fatalf("tick count after failed restore = %d, want 0", got)
	}
	if got := scheduler.Phase(); got != impl.PhaseDay {
		t.Fatalf("phase after failed restore = %q, want %q", got, impl.PhaseDay)
	}
}
