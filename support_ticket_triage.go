package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// ID identifies one support ticket.
type ID string

// Level is the triage priority of a ticket.
type Level int

const (
	LevelLow Level = iota + 1
	LevelNormal
	LevelHigh
	LevelCritical
)

// Ticket status values.
const (
	StatusOpen     = "open"
	StatusAssigned = "assigned"
	StatusMerged   = "merged"
	StatusResolved = "resolved"
	StatusOverflow = "overflow"
)

// QueueOverflow is the queue that receives tickets beyond capacity.
const QueueOverflow = "overflow"

var (
	ErrInvalidTicket   = errors.New("invalid ticket")
	ErrTicketNotFound  = errors.New("ticket not found")
	ErrSelfMerge       = errors.New("cannot merge a ticket with itself")
	ErrNotMergeable    = errors.New("ticket cannot be merged")
	ErrTicketMerged    = errors.New("ticket was merged into another one")
	ErrAlreadyResolved = errors.New("ticket is already resolved")
	ErrInvalidQueue    = errors.New("invalid queue name")
	ErrQueueFull       = errors.New("queue is full")
	ErrInvalidReason   = errors.New("reason is required")
	ErrInvalidNote     = errors.New("resolution note is required")
	ErrNotResolved     = errors.New("ticket is not resolved")
	ErrReopenLimit     = errors.New("reopen limit reached")
	ErrMaxLevel        = errors.New("ticket is already at the highest level")
	ErrInvalidLevel    = errors.New("invalid support level")
	ErrInvalidSLA      = errors.New("invalid sla duration")
	ErrBadSnapshot     = errors.New("invalid triage snapshot")
)

// Ticket is one player support case.
type Ticket struct {
	ID          ID     `json:"id"`
	PlayerID    string `json:"player_id"`
	MatchID     string `json:"match_id"`
	Category    string `json:"category"`
	Fingerprint string `json:"fingerprint"`
	SeasonPass  bool   `json:"season_pass"`
	Level       Level  `json:"level"`
	Impact      int    `json:"impact"`
	Queue       string `json:"queue"`
	Status      string `json:"status"`
	CreatedAt   int64  `json:"created_at"`
	Deadline    int64  `json:"deadline"`
	Reopens     int    `json:"reopens"`
	MergedInto  ID     `json:"merged_into,omitempty"`
}

// Stats counts tickets in one queue.
type Stats struct {
	Total    int `json:"total"`
	Open     int `json:"open"`
	Assigned int `json:"assigned"`
	Merged   int `json:"merged"`
	Resolved int `json:"resolved"`
	Overflow int `json:"overflow"`
	Reopened int `json:"reopened"`
}

// TriageConfig carries the hard limits of one triage desk.
type TriageConfig struct {
	QueueCapacity int
	MergeWindow   int64
	MaxReopens    int
	SeasonFloor   Level
	CategoryLevel map[string]Level
}

// SupportTicketTriage owns the ticket ledger and queue accounting.
type SupportTicketTriage struct {
	cfg TriageConfig
}

func NewSupportTicketTriage(cfg TriageConfig) *SupportTicketTriage {
	return &SupportTicketTriage{cfg: cfg}
}

func (s *SupportTicketTriage) Submit(t Ticket) (ID, error) {
	return "", errNotImplemented
}

func (s *SupportTicketTriage) Merge(primary, duplicate ID) error {
	return errNotImplemented
}

func (s *SupportTicketTriage) Assign(id ID, queue string) error {
	return errNotImplemented
}

func (s *SupportTicketTriage) Escalate(id ID, reason string) error {
	return errNotImplemented
}

func (s *SupportTicketTriage) Resolve(id ID, note string) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (s *SupportTicketTriage) Reopen(id ID, reason string) error {
	return errNotImplemented
}

func (s *SupportTicketTriage) QueueStats(queue string) Stats {
	return Stats{}
}

func (s *SupportTicketTriage) SetSLA(level Level, d time.Duration) error {
	return errNotImplemented
}

func (s *SupportTicketTriage) Lookup(id ID) (Ticket, bool) {
	return Ticket{}, false
}

func (s *SupportTicketTriage) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *SupportTicketTriage) Restore(data []byte) error {
	return errNotImplemented
}
