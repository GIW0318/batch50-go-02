package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	RelationActive     = "active"
	RelationGraduated  = "graduated"
	RelationTerminated = "terminated"
)

var (
	ErrInvalidConfig    = errors.New("invalid ledger config")
	ErrBadRelation      = errors.New("invalid apprenticeship relation")
	ErrPlayerUnknown    = errors.New("player not found")
	ErrServerMismatch   = errors.New("players are on different servers")
	ErrLevelTooLow      = errors.New("mentor level below requirement")
	ErrMentorFull       = errors.New("mentor apprentice slots are full")
	ErrApprenticeBusy   = errors.New("apprentice already has too many mentors")
	ErrAlreadyBound     = errors.New("relation already exists")
	ErrAlreadyGraduated = errors.New("apprentice already graduated with this mentor")
	ErrRelationNotFound = errors.New("relation not found")
	ErrRelationClosed   = errors.New("relation is closed")
	ErrBadDelta         = errors.New("task delta must be positive")
	ErrTaskLimit        = errors.New("task entries limit reached")
	ErrNotReady         = errors.New("required tasks not completed")
	ErrBadReason        = errors.New("termination reason is required")
	ErrCooldown         = errors.New("apprenticeship cooldown is still active")
	ErrRewardClaimed    = errors.New("graduation reward already claimed")
	ErrBadSnapshot      = errors.New("invalid ledger snapshot")
)

// Player is the roster record used for the level and server gates.
type Player struct {
	ID     string `json:"id"`
	Server string `json:"server"`
	Level  int    `json:"level"`
}

// Config holds the apprenticeship limits and the player roster.
type Config struct {
	MinMentorLevel          int               `json:"min_mentor_level"`
	MaxApprenticesPerMentor int               `json:"max_apprentices_per_mentor"`
	MaxMentorsPerApprentice int               `json:"max_mentors_per_apprentice"`
	MaxTaskEntries          int               `json:"max_task_entries"`
	TaskTarget              int               `json:"task_target"`
	RequiredTasks           []string          `json:"required_tasks"`
	CooldownHours           int               `json:"cooldown_hours"`
	Players                 map[string]Player `json:"players"`
}

// Reward is the settlement handed out once per graduated relation.
type Reward struct {
	MentorID     string    `json:"mentor_id"`
	ApprenticeID string    `json:"apprentice_id"`
	ItemID       string    `json:"item_id"`
	Amount       int       `json:"amount"`
	Experience   int       `json:"experience"`
	GrantedAt    time.Time `json:"granted_at"`
}

// Relation is the observable apprenticeship record.
type Relation struct {
	MentorID      string         `json:"mentor_id"`
	ApprenticeID  string         `json:"apprentice_id"`
	State         string         `json:"state"`
	Tasks         map[string]int `json:"tasks"`
	StartedAt     time.Time      `json:"started_at"`
	ClosedAt      time.Time      `json:"closed_at"`
	CooldownUntil time.Time      `json:"cooldown_until"`
	RewardID      string         `json:"reward_id"`
}

// Stats is the ledger wide counter set.
type Stats struct {
	Active     int `json:"active"`
	Graduated  int `json:"graduated"`
	Terminated int `json:"terminated"`
	Rewards    int `json:"rewards"`
}

// MentorApprenticeshipLedger tracks mentor and apprentice relations.
type MentorApprenticeshipLedger struct {
	mu        sync.Mutex
	cfg       Config
	now       time.Time
	relations map[string]*Relation
	rewards   map[string]struct{}
	totals    Stats
}

// NewMentorApprenticeshipLedger returns an empty ledger bound to cfg.
func NewMentorApprenticeshipLedger(cfg Config) *MentorApprenticeshipLedger {
	return &MentorApprenticeshipLedger{cfg: cfg}
}

// Validate reports whether the limits and roster are usable together.
func (c Config) Validate() error {
	return errNotImplemented
}

// SetNow sets the ledger clock used for starts, closures and cooldowns.
func (l *MentorApprenticeshipLedger) SetNow(now time.Time) {
}

// Register binds one apprentice to one mentor after the gates pass.
func (l *MentorApprenticeshipLedger) Register(mentorID, apprenticeID string) error {
	return errNotImplemented
}

// Progress records task progress for an active relation.
func (l *MentorApprenticeshipLedger) Progress(mentorID, apprenticeID, task string, delta int) error {
	return errNotImplemented
}

// Graduate settles the relation and returns its reward once.
func (l *MentorApprenticeshipLedger) Graduate(mentorID, apprenticeID string) (Reward, error) {
	return Reward{}, errNotImplemented
}

// Terminate closes an active relation and starts its cooldown.
func (l *MentorApprenticeshipLedger) Terminate(mentorID, apprenticeID, reason string) error {
	return errNotImplemented
}

// Status returns a copy of one relation.
func (l *MentorApprenticeshipLedger) Status(mentorID, apprenticeID string) (Relation, bool) {
	return Relation{}, false
}

// Apprentices lists the active apprentices of a mentor.
func (l *MentorApprenticeshipLedger) Apprentices(mentorID string) []string {
	return nil
}

// CooldownUntil returns the re-bind deadline of a closed relation.
func (l *MentorApprenticeshipLedger) CooldownUntil(mentorID, apprenticeID string) (time.Time, bool) {
	return time.Time{}, false
}

// Snapshot serialises relations, rewards and counters.
func (l *MentorApprenticeshipLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces relations, rewards and counters from a snapshot.
func (l *MentorApprenticeshipLedger) Restore(data []byte) error {
	return errNotImplemented
}

// Stats returns the ledger wide counters.
func (l *MentorApprenticeshipLedger) Stats() Stats {
	return Stats{}
}
