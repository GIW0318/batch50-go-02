package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-game-otherfix-01"
)

var ledgerNow = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func ledgerConfig() impl.Config {
	return impl.Config{
		MinMentorLevel:          30,
		MaxApprenticesPerMentor: 2,
		MaxMentorsPerApprentice: 2,
		MaxTaskEntries:          3,
		TaskTarget:              5,
		RequiredTasks:           []string{"dungeon", "craft"},
		CooldownHours:           24,
		Players: map[string]impl.Player{
			"mentor-a":   {ID: "mentor-a", Server: "s1", Level: 60},
			"mentor-b":   {ID: "mentor-b", Server: "s1", Level: 55},
			"mentor-c":   {ID: "mentor-c", Server: "s1", Level: 50},
			"mentor-low": {ID: "mentor-low", Server: "s1", Level: 10},
			"app-1":      {ID: "app-1", Server: "s1", Level: 20},
			"app-2":      {ID: "app-2", Server: "s1", Level: 21},
			"app-3":      {ID: "app-3", Server: "s1", Level: 22},
			"app-x":      {ID: "app-x", Server: "s2", Level: 20},
			"app-high":   {ID: "app-high", Server: "s1", Level: 70},
		},
	}
}

func newLedger() *impl.MentorApprenticeshipLedger {
	l := impl.NewMentorApprenticeshipLedger(ledgerConfig())
	l.SetNow(ledgerNow)
	return l
}

func TestConfigValidateRejectsMissingPieces(t *testing.T) {
	if err := (impl.Config{}).Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty config error = %v, want ErrInvalidConfig", err)
	}
	negativeCooldown := ledgerConfig()
	negativeCooldown.CooldownHours = -1
	if err := negativeCooldown.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative cooldown error = %v, want ErrInvalidConfig", err)
	}
	noRoster := ledgerConfig()
	noRoster.Players = nil
	if err := noRoster.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty roster error = %v, want ErrInvalidConfig", err)
	}
	if err := ledgerConfig().Validate(); err != nil {
		t.Fatalf("valid config error = %v, want nil", err)
	}
}

func TestRegisterRejectsBlankOrSelfRelation(t *testing.T) {
	l := newLedger()

	if err := l.Register("  ", "app-1"); !errors.Is(err, impl.ErrBadRelation) {
		t.Fatalf("blank mentor error = %v, want ErrBadRelation", err)
	}
	if err := l.Register("mentor-a", ""); !errors.Is(err, impl.ErrBadRelation) {
		t.Fatalf("blank apprentice error = %v, want ErrBadRelation", err)
	}
	if err := l.Register("mentor-a", "mentor-a"); !errors.Is(err, impl.ErrBadRelation) {
		t.Fatalf("self relation error = %v, want ErrBadRelation", err)
	}
	if stats := l.Stats(); stats.Active != 0 {
		t.Fatalf("active relations after rejects = %d, want 0", stats.Active)
	}
}

func TestRegisterRejectsServerMismatchAndGhost(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-a", "app-x"); !errors.Is(err, impl.ErrServerMismatch) {
		t.Fatalf("cross server error = %v, want ErrServerMismatch", err)
	}
	if err := l.Register("ghost", "app-1"); !errors.Is(err, impl.ErrPlayerUnknown) {
		t.Fatalf("unknown mentor error = %v, want ErrPlayerUnknown", err)
	}
	if err := l.Register("mentor-a", "ghost"); !errors.Is(err, impl.ErrPlayerUnknown) {
		t.Fatalf("unknown apprentice error = %v, want ErrPlayerUnknown", err)
	}
}

func TestRegisterRejectsLowLevelMentor(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-low", "app-1"); !errors.Is(err, impl.ErrLevelTooLow) {
		t.Fatalf("low level mentor error = %v, want ErrLevelTooLow", err)
	}
	if err := l.Register("mentor-a", "app-high"); !errors.Is(err, impl.ErrLevelTooLow) {
		t.Fatalf("apprentice above mentor error = %v, want ErrLevelTooLow", err)
	}
}

func TestRegisterCreatesActiveRelation(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	rel, ok := l.Status("mentor-a", "app-1")
	if !ok {
		t.Fatal("Status did not find the new relation")
	}
	if rel.State != impl.RelationActive || rel.MentorID != "mentor-a" || rel.ApprenticeID != "app-1" {
		t.Fatalf("relation = %+v, want active mentor-a/app-1", rel)
	}
	if !rel.StartedAt.Equal(ledgerNow) {
		t.Fatalf("started at = %v, want %v", rel.StartedAt, ledgerNow)
	}
	if len(rel.Tasks) != 0 {
		t.Fatalf("fresh relation tasks = %v, want empty", rel.Tasks)
	}
	apprentices := l.Apprentices("mentor-a")
	if len(apprentices) != 1 || apprentices[0] != "app-1" {
		t.Fatalf("apprentices = %v, want [app-1]", apprentices)
	}
	if stats := l.Stats(); stats.Active != 1 {
		t.Fatalf("active counter = %d, want 1", stats.Active)
	}
}

func TestRegisterRejectsDuplicatePair(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := l.Register("mentor-a", "app-1"); !errors.Is(err, impl.ErrAlreadyBound) {
		t.Fatalf("duplicate Register error = %v, want ErrAlreadyBound", err)
	}
	if stats := l.Stats(); stats.Active != 1 {
		t.Fatalf("active counter = %d, want 1", stats.Active)
	}
	if apprentices := l.Apprentices("mentor-a"); len(apprentices) != 1 {
		t.Fatalf("apprentices = %v, want exactly one entry", apprentices)
	}
}

func TestRegisterEnforcesMentorCapacity(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := l.Register("mentor-a", "app-2"); err != nil {
		t.Fatalf("second Register failed: %v", err)
	}
	if err := l.Register("mentor-a", "app-3"); !errors.Is(err, impl.ErrMentorFull) {
		t.Fatalf("third Register error = %v, want ErrMentorFull", err)
	}
	if stats := l.Stats(); stats.Active != 2 {
		t.Fatalf("active counter = %d, want 2", stats.Active)
	}
	if apprentices := l.Apprentices("mentor-a"); len(apprentices) != 2 {
		t.Fatalf("apprentices = %v, want two entries", apprentices)
	}
}

func TestRegisterEnforcesApprenticeMentorLimit(t *testing.T) {
	l := newLedger()

	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("first mentor failed: %v", err)
	}
	if err := l.Register("mentor-b", "app-1"); err != nil {
		t.Fatalf("second mentor failed: %v", err)
	}
	if err := l.Register("mentor-c", "app-1"); !errors.Is(err, impl.ErrApprenticeBusy) {
		t.Fatalf("third mentor error = %v, want ErrApprenticeBusy", err)
	}
	if stats := l.Stats(); stats.Active != 2 {
		t.Fatalf("active counter = %d, want 2", stats.Active)
	}
}

func TestProgressRejectsBadInput(t *testing.T) {
	l := newLedger()
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if err := l.Progress("mentor-b", "app-2", "dungeon", 1); !errors.Is(err, impl.ErrRelationNotFound) {
		t.Fatalf("unknown relation error = %v, want ErrRelationNotFound", err)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", 0); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("zero delta error = %v, want ErrBadDelta", err)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", -2); !errors.Is(err, impl.ErrBadDelta) {
		t.Fatalf("negative delta error = %v, want ErrBadDelta", err)
	}
}

func TestProgressAccumulatesAndClampsToTarget(t *testing.T) {
	l := newLedger()
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if err := l.Progress("mentor-a", "app-1", "dungeon", 2); err != nil {
		t.Fatalf("first Progress failed: %v", err)
	}
	rel, ok := l.Status("mentor-a", "app-1")
	if !ok || rel.Tasks["dungeon"] != 2 {
		t.Fatalf("progress after first call = %+v ok=%v, want dungeon 2", rel, ok)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", 9); err != nil {
		t.Fatalf("second Progress failed: %v", err)
	}
	rel, ok = l.Status("mentor-a", "app-1")
	if !ok || rel.Tasks["dungeon"] != 5 {
		t.Fatalf("progress after overshoot = %+v ok=%v, want dungeon clamped to 5", rel, ok)
	}
	if rel.Tasks["craft"] != 0 {
		t.Fatalf("craft progress = %d, want 0", rel.Tasks["craft"])
	}
}

func TestProgressRejectsTaskEntryLimit(t *testing.T) {
	cfg := ledgerConfig()
	cfg.MaxTaskEntries = 2
	l := impl.NewMentorApprenticeshipLedger(cfg)
	l.SetNow(ledgerNow)
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if err := l.Progress("mentor-a", "app-1", "dungeon", 1); err != nil {
		t.Fatalf("dungeon Progress failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-1", "craft", 1); err != nil {
		t.Fatalf("craft Progress failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-1", "pvp", 1); !errors.Is(err, impl.ErrTaskLimit) {
		t.Fatalf("third task error = %v, want ErrTaskLimit", err)
	}
	if err := l.Progress("mentor-a", "app-1", "   ", 1); !errors.Is(err, impl.ErrBadRelation) {
		t.Fatalf("blank task error = %v, want ErrBadRelation", err)
	}
}

func TestGraduateSettlesRewardAndFreesSlot(t *testing.T) {
	l := newLedger()
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if _, err := l.Graduate("mentor-a", "app-1"); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("early Graduate error = %v, want ErrNotReady", err)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", 5); err != nil {
		t.Fatalf("dungeon Progress failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-1", "craft", 3); err != nil {
		t.Fatalf("craft Progress failed: %v", err)
	}
	if _, err := l.Graduate("mentor-a", "app-1"); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("half done Graduate error = %v, want ErrNotReady", err)
	}
	if err := l.Progress("mentor-a", "app-1", "craft", 2); err != nil {
		t.Fatalf("finishing Progress failed: %v", err)
	}

	reward, err := l.Graduate("mentor-a", "app-1")
	if err != nil {
		t.Fatalf("Graduate failed: %v", err)
	}
	if reward.MentorID != "mentor-a" || reward.ApprenticeID != "app-1" {
		t.Fatalf("reward identity = %+v, want mentor-a/app-1", reward)
	}
	if reward.ItemID == "" || reward.Amount <= 0 || reward.Experience <= 0 {
		t.Fatalf("reward payload = %+v, want item, amount and experience", reward)
	}
	if !reward.GrantedAt.Equal(ledgerNow) {
		t.Fatalf("reward granted at = %v, want %v", reward.GrantedAt, ledgerNow)
	}
	rel, ok := l.Status("mentor-a", "app-1")
	if !ok || rel.State != impl.RelationGraduated || rel.RewardID == "" {
		t.Fatalf("relation after graduation = %+v ok=%v", rel, ok)
	}
	stats := l.Stats()
	if stats.Rewards != 1 || stats.Graduated != 1 || stats.Active != 0 {
		t.Fatalf("stats after graduation = %+v, want 1 reward and 1 graduated", stats)
	}
	if err := l.Register("mentor-a", "app-2"); err != nil {
		t.Fatalf("Register after graduation error = %v, want freed slot", err)
	}
}

func TestTerminateClosesRelation(t *testing.T) {
	l := newLedger()
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if err := l.Terminate("mentor-a", "app-1", "   "); !errors.Is(err, impl.ErrBadReason) {
		t.Fatalf("blank reason error = %v, want ErrBadReason", err)
	}
	if err := l.Terminate("mentor-a", "app-1", "apprentice offline"); err != nil {
		t.Fatalf("Terminate failed: %v", err)
	}
	rel, ok := l.Status("mentor-a", "app-1")
	if !ok || rel.State != impl.RelationTerminated || !rel.ClosedAt.Equal(ledgerNow) {
		t.Fatalf("relation after terminate = %+v ok=%v", rel, ok)
	}
	stats := l.Stats()
	if stats.Terminated != 1 || stats.Active != 0 {
		t.Fatalf("stats after terminate = %+v, want 1 terminated and none active", stats)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", 1); !errors.Is(err, impl.ErrRelationClosed) {
		t.Fatalf("Progress after terminate error = %v, want ErrRelationClosed", err)
	}
	if _, err := l.Graduate("mentor-a", "app-1"); !errors.Is(err, impl.ErrRelationClosed) {
		t.Fatalf("Graduate after terminate error = %v, want ErrRelationClosed", err)
	}
	if apprentices := l.Apprentices("mentor-a"); len(apprentices) != 0 {
		t.Fatalf("apprentices after terminate = %v, want none", apprentices)
	}
}

func TestConcurrentRegisterSamePairOnlyOneWins(t *testing.T) {
	l := newLedger()

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	bound, duplicate, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := l.Register("mentor-a", "app-1")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				bound++
			case errors.Is(err, impl.ErrAlreadyBound):
				duplicate++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if bound != 1 || duplicate != workers-1 || other != 0 {
		t.Fatalf("bound=%d duplicate=%d other=%d, want 1/%d/0", bound, duplicate, other, workers-1)
	}
	if stats := l.Stats(); stats.Active != 1 {
		t.Fatalf("active counter = %d, want 1", stats.Active)
	}
	if apprentices := l.Apprentices("mentor-a"); len(apprentices) != 1 {
		t.Fatalf("apprentices = %v, want exactly one", apprentices)
	}
}

func TestSnapshotRestoreContinuesState(t *testing.T) {
	l := newLedger()
	if err := l.Register("mentor-a", "app-1"); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := l.Register("mentor-a", "app-2"); err != nil {
		t.Fatalf("second Register failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-1", "dungeon", 5); err != nil {
		t.Fatalf("dungeon Progress failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-1", "craft", 5); err != nil {
		t.Fatalf("craft Progress failed: %v", err)
	}
	if _, err := l.Graduate("mentor-a", "app-1"); err != nil {
		t.Fatalf("Graduate failed: %v", err)
	}
	if err := l.Progress("mentor-a", "app-2", "dungeon", 2); err != nil {
		t.Fatalf("apprentice-2 Progress failed: %v", err)
	}
	before := l.Stats()

	data, err := l.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot = %d bytes err=%v, want payload", len(data), err)
	}

	restored := impl.NewMentorApprenticeshipLedger(ledgerConfig())
	restored.SetNow(ledgerNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after restore = %+v, want %+v", after, before)
	}
	graduated, ok := restored.Status("mentor-a", "app-1")
	if !ok || graduated.State != impl.RelationGraduated || graduated.Tasks["dungeon"] != 5 {
		t.Fatalf("restored graduated relation = %+v ok=%v", graduated, ok)
	}
	active, ok := restored.Status("mentor-a", "app-2")
	if !ok || active.State != impl.RelationActive || active.Tasks["dungeon"] != 2 {
		t.Fatalf("restored active relation = %+v ok=%v", active, ok)
	}
	apprentices := restored.Apprentices("mentor-a")
	if len(apprentices) != 1 || apprentices[0] != "app-2" {
		t.Fatalf("restored apprentices = %v, want [app-2]", apprentices)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Status("mentor-a", "app-2"); !ok {
		t.Fatal("corrupt Restore dropped a live relation")
	}
}
