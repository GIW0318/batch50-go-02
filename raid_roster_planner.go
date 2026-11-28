package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	RoleTank   = "tank"
	RoleHealer = "healer"
	RoleDPS    = "dps"
)

var (
	ErrBlankMember     = errors.New("member id is required")
	ErrUnknownRole     = errors.New("unknown role")
	ErrNoAvailability  = errors.New("member has no available phase")
	ErrDuplicateSignup = errors.New("member already signed up")
	ErrUnknownMember   = errors.New("unknown member")
	ErrSignupClosed    = errors.New("signups are closed")
	ErrWaitlistFull    = errors.New("roster and waitlist are full")
	ErrBadSnapshot     = errors.New("invalid roster snapshot")
)

type RosterConfig struct {
	RosterSize  int
	MaxTanks    int
	MaxHealers  int
	MaxDPS      int
	MaxWaitlist int
}

type Signup struct {
	MemberID string
	Role     string
	Phases   []int
	Priority int
}

type RosterResult struct {
	BatchID  string
	Roster   []string
	Waitlist []string
}

type RaidRosterPlanner struct {
	cfg RosterConfig
}

func NewRaidRosterPlanner(cfg RosterConfig) *RaidRosterPlanner {
	return &RaidRosterPlanner{cfg: cfg}
}

func (p *RaidRosterPlanner) SignUp(s Signup) error { return errNotImplemented }

func (p *RaidRosterPlanner) Withdraw(memberID string) error { return errNotImplemented }

func (p *RaidRosterPlanner) CloseSignups() error { return errNotImplemented }

func (p *RaidRosterPlanner) Plan(phases int) (RosterResult, error) {
	return RosterResult{}, errNotImplemented
}

func (p *RaidRosterPlanner) Roster() []string { return nil }

func (p *RaidRosterPlanner) Waitlist() []string { return nil }

func (p *RaidRosterPlanner) BenchStreak(memberID string) int { return 0 }

func (p *RaidRosterPlanner) SignupCount() int { return 0 }

func (p *RaidRosterPlanner) Reset() error { return errNotImplemented }

func (p *RaidRosterPlanner) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (p *RaidRosterPlanner) Restore(data []byte) error { return errNotImplemented }
