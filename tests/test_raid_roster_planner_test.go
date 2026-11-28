package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-game-other2-04"
)

func rosterConfig() impl.RosterConfig {
	return impl.RosterConfig{
		RosterSize:  4,
		MaxTanks:    2,
		MaxHealers:  2,
		MaxDPS:      2,
		MaxWaitlist: 2,
	}
}

func raidSignup(memberID, role string, priority int) impl.Signup {
	return impl.Signup{
		MemberID: memberID,
		Role:     role,
		Phases:   []int{1, 2},
		Priority: priority,
	}
}

func newRaidPlanner(t *testing.T, cfg impl.RosterConfig) *impl.RaidRosterPlanner {
	t.Helper()
	planner := impl.NewRaidRosterPlanner(cfg)
	if planner == nil {
		t.Fatal("NewRaidRosterPlanner returned nil")
	}
	return planner
}

func mustSignUp(t *testing.T, planner *impl.RaidRosterPlanner, signups ...impl.Signup) {
	t.Helper()
	for _, signup := range signups {
		if err := planner.SignUp(signup); err != nil {
			t.Fatalf("SignUp(%s): %v", signup.MemberID, err)
		}
	}
}

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

func rosterFixture(t *testing.T) (*impl.RaidRosterPlanner, impl.RosterResult) {
	t.Helper()
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner,
		raidSignup("tank-a", impl.RoleTank, 1),
		raidSignup("tank-b", impl.RoleTank, 1),
		raidSignup("healer-a", impl.RoleHealer, 1),
		raidSignup("healer-b", impl.RoleHealer, 1),
		raidSignup("dps-a", impl.RoleDPS, 1),
		raidSignup("dps-b", impl.RoleDPS, 1),
	)
	if err := planner.CloseSignups(); err != nil {
		t.Fatalf("CloseSignups: %v", err)
	}
	result, err := planner.Plan(2)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	return planner, result
}

func TestSignUpRejectsBlankMember(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	if err := planner.SignUp(raidSignup("  ", impl.RoleTank, 1)); !errors.Is(err, impl.ErrBlankMember) {
		t.Fatalf("blank member error = %v, want ErrBlankMember", err)
	}
	if got := planner.SignupCount(); got != 0 {
		t.Fatalf("signup count = %d, want 0", got)
	}
}

func TestSignUpRejectsUnknownRole(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	if err := planner.SignUp(raidSignup("m1", "bard", 1)); !errors.Is(err, impl.ErrUnknownRole) {
		t.Fatalf("unknown role error = %v, want ErrUnknownRole", err)
	}
}

func TestSignUpRejectsDuplicateMember(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner, raidSignup("m1", impl.RoleDPS, 1))
	if err := planner.SignUp(raidSignup("m1", impl.RoleTank, 9)); !errors.Is(err, impl.ErrDuplicateSignup) {
		t.Fatalf("duplicate signup error = %v, want ErrDuplicateSignup", err)
	}
	if got := planner.SignupCount(); got != 1 {
		t.Fatalf("signup count = %d, want 1", got)
	}
}

func TestSignUpAfterCloseRejected(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner, raidSignup("m1", impl.RoleTank, 1))
	if err := planner.CloseSignups(); err != nil {
		t.Fatalf("CloseSignups: %v", err)
	}
	if err := planner.CloseSignups(); err != nil {
		t.Fatalf("second CloseSignups = %v, want nil", err)
	}
	if err := planner.SignUp(raidSignup("m2", impl.RoleDPS, 1)); !errors.Is(err, impl.ErrSignupClosed) {
		t.Fatalf("late signup error = %v, want ErrSignupClosed", err)
	}
	if got := planner.SignupCount(); got != 1 {
		t.Fatalf("signup count = %d, want 1", got)
	}
}

func TestSignUpRejectsNoAvailability(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	signup := impl.Signup{MemberID: "m1", Role: impl.RoleHealer, Priority: 1}
	if err := planner.SignUp(signup); !errors.Is(err, impl.ErrNoAvailability) {
		t.Fatalf("no availability error = %v, want ErrNoAvailability", err)
	}
}

func TestWithdrawRemovesSignup(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner,
		raidSignup("m1", impl.RoleTank, 1),
		raidSignup("m2", impl.RoleHealer, 1),
	)
	if err := planner.Withdraw("m1"); err != nil {
		t.Fatalf("Withdraw m1: %v", err)
	}
	if got := planner.SignupCount(); got != 1 {
		t.Fatalf("signup count = %d, want 1", got)
	}
	if err := planner.Withdraw("m1"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("second withdraw error = %v, want ErrUnknownMember", err)
	}
}

func TestWithdrawUnknownMemberReturnsError(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	if err := planner.Withdraw("ghost"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("withdraw ghost error = %v, want ErrUnknownMember", err)
	}
}

func TestPlanRequiresClosedSignups(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner, raidSignup("m1", impl.RoleTank, 1))
	if _, err := planner.Plan(2); !errors.Is(err, impl.ErrSignupClosed) {
		t.Fatalf("early plan error = %v, want ErrSignupClosed", err)
	}
	if got := len(planner.Roster()); got != 0 {
		t.Fatalf("roster length after early plan = %d, want 0", got)
	}
}

func TestPlanFillsExactRosterSize(t *testing.T) {
	_, result := rosterFixture(t)
	if got := len(result.Roster); got != 4 {
		t.Fatalf("roster size = %d, want 4", got)
	}
	if got := len(result.Waitlist); got != 2 {
		t.Fatalf("waitlist size = %d, want 2", got)
	}
	if result.BatchID == "" {
		t.Fatal("batch id is empty")
	}
}

func TestPlanSeatsEachMemberOnce(t *testing.T) {
	_, result := rosterFixture(t)
	seen := make(map[string]bool, len(result.Roster)+len(result.Waitlist))
	for _, name := range result.Roster {
		if seen[name] {
			t.Fatalf("member %s appears twice", name)
		}
		seen[name] = true
	}
	for _, name := range result.Waitlist {
		if seen[name] {
			t.Fatalf("member %s appears in roster and waitlist", name)
		}
		seen[name] = true
	}
	if len(seen) != 6 {
		t.Fatalf("distinct members = %d, want 6", len(seen))
	}
}

func TestPlanSeatsHigherPriorityFirst(t *testing.T) {
	cfg := impl.RosterConfig{
		RosterSize:  2,
		MaxTanks:    1,
		MaxHealers:  1,
		MaxDPS:      1,
		MaxWaitlist: 2,
	}
	planner := newRaidPlanner(t, cfg)
	mustSignUp(t, planner,
		raidSignup("tank-low", impl.RoleTank, 1),
		raidSignup("tank-high", impl.RoleTank, 5),
		raidSignup("healer-a", impl.RoleHealer, 1),
	)
	if err := planner.CloseSignups(); err != nil {
		t.Fatalf("CloseSignups: %v", err)
	}
	result, err := planner.Plan(2)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !containsName(result.Roster, "tank-high") {
		t.Fatalf("roster %v missing tank-high", result.Roster)
	}
	if containsName(result.Roster, "tank-low") {
		t.Fatalf("roster %v seated lower priority tank", result.Roster)
	}
	if !containsName(result.Waitlist, "tank-low") {
		t.Fatalf("waitlist %v missing tank-low", result.Waitlist)
	}
}

func TestPlanIsRepeatable(t *testing.T) {
	planner, first := rosterFixture(t)
	second, err := planner.Plan(2)
	if err != nil {
		t.Fatalf("second Plan: %v", err)
	}
	if len(first.Roster) != len(second.Roster) {
		t.Fatalf("roster sizes differ: %d vs %d", len(first.Roster), len(second.Roster))
	}
	for i := range first.Roster {
		if first.Roster[i] != second.Roster[i] {
			t.Fatalf("roster position %d = %s, want %s", i, second.Roster[i], first.Roster[i])
		}
	}
	for i := range first.Waitlist {
		if first.Waitlist[i] != second.Waitlist[i] {
			t.Fatalf("waitlist position %d = %s, want %s", i, second.Waitlist[i], first.Waitlist[i])
		}
	}
}

func TestWaitlistCapEnforced(t *testing.T) {
	cfg := impl.RosterConfig{
		RosterSize:  1,
		MaxTanks:    1,
		MaxHealers:  1,
		MaxDPS:      1,
		MaxWaitlist: 1,
	}
	planner := newRaidPlanner(t, cfg)
	mustSignUp(t, planner,
		raidSignup("dps-a", impl.RoleDPS, 1),
		raidSignup("dps-b", impl.RoleDPS, 1),
	)
	if err := planner.SignUp(raidSignup("dps-c", impl.RoleDPS, 1)); !errors.Is(err, impl.ErrWaitlistFull) {
		t.Fatalf("overflow signup error = %v, want ErrWaitlistFull", err)
	}
	if got := planner.SignupCount(); got != 2 {
		t.Fatalf("signup count = %d, want 2", got)
	}
}

func TestSnapshotRestoreKeepsSignups(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner,
		raidSignup("m1", impl.RoleTank, 1),
		raidSignup("m2", impl.RoleHealer, 2),
	)
	data, err := planner.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	mustSignUp(t, planner, raidSignup("m3", impl.RoleDPS, 3))
	if err := planner.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := planner.SignupCount(); got != 2 {
		t.Fatalf("signup count after restore = %d, want 2", got)
	}
	if err := planner.SignUp(raidSignup("m2", impl.RoleHealer, 9)); !errors.Is(err, impl.ErrDuplicateSignup) {
		t.Fatalf("restored duplicate error = %v, want ErrDuplicateSignup", err)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	planner := newRaidPlanner(t, rosterConfig())
	mustSignUp(t, planner, raidSignup("m1", impl.RoleTank, 1))
	if err := planner.Restore([]byte("broken-roster")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if got := planner.SignupCount(); got != 1 {
		t.Fatalf("signup count after failed restore = %d, want 1", got)
	}
}
