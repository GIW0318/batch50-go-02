package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

var roleOrder = []string{RoleTank, RoleHealer, RoleDPS}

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

type signupEntry struct {
	signup Signup
	seq    int
}

type RaidRosterPlanner struct {
	mu           sync.RWMutex
	cfg          RosterConfig
	signups      map[string]signupEntry
	order        []string
	closed       bool
	planned      bool
	roster       []string
	waitlist     []string
	batchID      string
	batchCounter int
	benchStreaks map[string]int
}

func NewRaidRosterPlanner(cfg RosterConfig) *RaidRosterPlanner {
	return &RaidRosterPlanner{
		cfg:          cfg,
		signups:      make(map[string]signupEntry),
		benchStreaks: make(map[string]int),
	}
}

func validRole(role string) bool {
	return role == RoleTank || role == RoleHealer || role == RoleDPS
}

func (p *RaidRosterPlanner) roleCap(role string) int {
	switch role {
	case RoleTank:
		return p.cfg.MaxTanks
	case RoleHealer:
		return p.cfg.MaxHealers
	case RoleDPS:
		return p.cfg.MaxDPS
	}
	return 0
}

func (p *RaidRosterPlanner) SignUp(s Signup) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if strings.TrimSpace(s.MemberID) == "" {
		return ErrBlankMember
	}
	if !validRole(s.Role) {
		return ErrUnknownRole
	}
	if len(s.Phases) == 0 {
		return ErrNoAvailability
	}
	if p.closed {
		return ErrSignupClosed
	}
	if _, exists := p.signups[s.MemberID]; exists {
		return ErrDuplicateSignup
	}
	if len(p.signups) >= p.cfg.RosterSize+p.cfg.MaxWaitlist {
		return ErrWaitlistFull
	}

	phases := make([]int, len(s.Phases))
	copy(phases, s.Phases)
	s.Phases = phases
	p.signups[s.MemberID] = signupEntry{signup: s, seq: len(p.order)}
	p.order = append(p.order, s.MemberID)
	return nil
}

func (p *RaidRosterPlanner) Withdraw(memberID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.signups[memberID]; !exists {
		return ErrUnknownMember
	}
	delete(p.signups, memberID)
	for i, id := range p.order {
		if id == memberID {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
	return nil
}

func (p *RaidRosterPlanner) CloseSignups() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	return nil
}

func coversAllPhases(s Signup, phases int) bool {
	if phases <= 0 {
		return true
	}
	available := make(map[int]bool, len(s.Phases))
	for _, phase := range s.Phases {
		available[phase] = true
	}
	for phase := 1; phase <= phases; phase++ {
		if !available[phase] {
			return false
		}
	}
	return true
}

func (p *RaidRosterPlanner) sortedRoleMembers(role string, phases int) []signupEntry {
	entries := make([]signupEntry, 0, len(p.order))
	for _, id := range p.order {
		entry := p.signups[id]
		if entry.signup.Role == role {
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.signup.Priority != b.signup.Priority {
			return a.signup.Priority > b.signup.Priority
		}
		aFull := coversAllPhases(a.signup, phases)
		bFull := coversAllPhases(b.signup, phases)
		if aFull != bFull {
			return aFull
		}
		aStreak := p.benchStreaks[a.signup.MemberID]
		bStreak := p.benchStreaks[b.signup.MemberID]
		if aStreak != bStreak {
			return aStreak > bStreak
		}
		return a.seq < b.seq
	})
	return entries
}

func (p *RaidRosterPlanner) Plan(phases int) (RosterResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.closed {
		return RosterResult{}, ErrSignupClosed
	}
	if p.planned {
		return RosterResult{
			BatchID:  p.batchID,
			Roster:   append([]string(nil), p.roster...),
			Waitlist: append([]string(nil), p.waitlist...),
		}, nil
	}

	roster := make([]string, 0, p.cfg.RosterSize)
	waitlist := make([]string, 0, p.cfg.MaxWaitlist)
	for _, role := range roleOrder {
		entries := p.sortedRoleMembers(role, phases)
		cap := p.roleCap(role)
		seated := 0
		for _, entry := range entries {
			if seated < cap && len(roster) < p.cfg.RosterSize {
				roster = append(roster, entry.signup.MemberID)
				seated++
			} else if len(waitlist) < p.cfg.MaxWaitlist {
				waitlist = append(waitlist, entry.signup.MemberID)
			}
		}
	}

	p.batchCounter++
	p.batchID = fmt.Sprintf("batch-%d", p.batchCounter)
	p.roster = roster
	p.waitlist = waitlist
	p.planned = true

	seatedSet := make(map[string]bool, len(roster))
	for _, id := range roster {
		seatedSet[id] = true
		p.benchStreaks[id] = 0
	}
	for _, id := range waitlist {
		if !seatedSet[id] {
			p.benchStreaks[id]++
		}
	}

	return RosterResult{
		BatchID:  p.batchID,
		Roster:   append([]string(nil), roster...),
		Waitlist: append([]string(nil), waitlist...),
	}, nil
}

func (p *RaidRosterPlanner) Roster() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]string(nil), p.roster...)
}

func (p *RaidRosterPlanner) Waitlist() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]string(nil), p.waitlist...)
}

func (p *RaidRosterPlanner) BenchStreak(memberID string) int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.benchStreaks[memberID]
}

func (p *RaidRosterPlanner) SignupCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.signups)
}

func (p *RaidRosterPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signups = make(map[string]signupEntry)
	p.order = nil
	p.closed = false
	p.planned = false
	p.roster = nil
	p.waitlist = nil
	p.batchID = ""
	return nil
}

const snapshotMagic = "raid-roster-planner/v1"

type snapshotSignup struct {
	MemberID string `json:"member_id"`
	Role     string `json:"role"`
	Phases   []int  `json:"phases"`
	Priority int    `json:"priority"`
	Seq      int    `json:"seq"`
}

type snapshotState struct {
	Magic        string           `json:"magic"`
	Signups      []snapshotSignup `json:"signups"`
	Closed       bool             `json:"closed"`
	Planned      bool             `json:"planned"`
	Roster       []string         `json:"roster"`
	Waitlist     []string         `json:"waitlist"`
	BatchID      string           `json:"batch_id"`
	BatchCounter int              `json:"batch_counter"`
	BenchStreaks map[string]int   `json:"bench_streaks"`
}

func (p *RaidRosterPlanner) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	state := snapshotState{
		Magic:        snapshotMagic,
		Closed:       p.closed,
		Planned:      p.planned,
		Roster:       append([]string(nil), p.roster...),
		Waitlist:     append([]string(nil), p.waitlist...),
		BatchID:      p.batchID,
		BatchCounter: p.batchCounter,
		BenchStreaks: make(map[string]int, len(p.benchStreaks)),
	}
	for id, streak := range p.benchStreaks {
		state.BenchStreaks[id] = streak
	}
	for _, id := range p.order {
		entry := p.signups[id]
		phases := append([]int(nil), entry.signup.Phases...)
		state.Signups = append(state.Signups, snapshotSignup{
			MemberID: entry.signup.MemberID,
			Role:     entry.signup.Role,
			Phases:   phases,
			Priority: entry.signup.Priority,
			Seq:      entry.seq,
		})
	}
	return json.Marshal(state)
}

func (p *RaidRosterPlanner) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Magic != snapshotMagic {
		return ErrBadSnapshot
	}

	signups := make(map[string]signupEntry, len(state.Signups))
	order := make([]string, 0, len(state.Signups))
	seenSeq := make(map[int]bool, len(state.Signups))
	for _, s := range state.Signups {
		if strings.TrimSpace(s.MemberID) == "" || !validRole(s.Role) || len(s.Phases) == 0 {
			return ErrBadSnapshot
		}
		if _, dup := signups[s.MemberID]; dup || seenSeq[s.Seq] {
			return ErrBadSnapshot
		}
		seenSeq[s.Seq] = true
		phases := append([]int(nil), s.Phases...)
		signups[s.MemberID] = signupEntry{
			signup: Signup{MemberID: s.MemberID, Role: s.Role, Phases: phases, Priority: s.Priority},
			seq:    s.Seq,
		}
		order = append(order, s.MemberID)
	}

	placed := make(map[string]bool, len(state.Roster)+len(state.Waitlist))
	for _, id := range state.Roster {
		if _, ok := signups[id]; !ok || placed[id] {
			return ErrBadSnapshot
		}
		placed[id] = true
	}
	for _, id := range state.Waitlist {
		if _, ok := signups[id]; !ok || placed[id] {
			return ErrBadSnapshot
		}
		placed[id] = true
	}

	streaks := make(map[string]int, len(state.BenchStreaks))
	for id, streak := range state.BenchStreaks {
		if streak < 0 {
			return ErrBadSnapshot
		}
		streaks[id] = streak
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.signups = signups
	p.order = order
	p.closed = state.Closed
	p.planned = state.Planned
	p.roster = append([]string(nil), state.Roster...)
	p.waitlist = append([]string(nil), state.Waitlist...)
	p.batchID = state.BatchID
	p.batchCounter = state.BatchCounter
	p.benchStreaks = streaks
	return nil
}
