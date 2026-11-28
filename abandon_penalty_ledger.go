package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrInvalidTime     = errors.New("invalid timestamp")
	ErrLadderInvalid   = errors.New("invalid penalty ladder")
	ErrLadderLimit     = errors.New("penalty ladder exceeds the tier limit")
	ErrRecordLimit     = errors.New("player abandon records exceed the limit")
	ErrNoActivePenalty = errors.New("no active penalty")
	ErrPlayerNotFound  = errors.New("player not found")
	ErrInvalidReason   = errors.New("reason is required")
	ErrInvalidParty    = errors.New("invalid party roster")
	ErrBadSnapshot     = errors.New("invalid ledger snapshot")
)

// Tier is one rung of the abandon penalty ladder.
type Tier struct {
	Abandons    int   `json:"abandons"`
	CooldownSec int64 `json:"cooldown_sec"`
}

// Penalty is the externally visible penalty of one player.
type Penalty struct {
	Player   string `json:"player"`
	Tier     int    `json:"tier"`
	Abandons int    `json:"abandons"`
	Cooldown int64  `json:"cooldown_sec"`
	Until    int64  `json:"until"`
	Captain  bool   `json:"captain"`
	Forgiven bool   `json:"forgiven"`
}

// Stats summarizes the whole ledger.
type Stats struct {
	Players   int `json:"players"`
	Abandons  int `json:"abandons"`
	Completes int `json:"completes"`
	Forgiven  int `json:"forgiven"`
}

// LedgerConfig carries the hard limits of one ledger instance.
type LedgerConfig struct {
	WindowSec  int64
	MaxTiers   int
	MaxRecords int
}

// AbandonPenaltyLedger records abandons, completions and party fallout.
type AbandonPenaltyLedger struct {
	cfg LedgerConfig
}

func NewAbandonPenaltyLedger(cfg LedgerConfig) *AbandonPenaltyLedger {
	return &AbandonPenaltyLedger{cfg: cfg}
}

func (l *AbandonPenaltyLedger) RecordAbandon(matchID, player string, at int64) (Penalty, error) {
	return Penalty{}, errNotImplemented
}

func (l *AbandonPenaltyLedger) RecordComplete(matchID, player string, at int64) (Penalty, error) {
	return Penalty{}, errNotImplemented
}

func (l *AbandonPenaltyLedger) Current(player string, at int64) (Penalty, error) {
	return Penalty{}, errNotImplemented
}

func (l *AbandonPenaltyLedger) Decay(player string, at int64) int {
	return 0
}

func (l *AbandonPenaltyLedger) SetLadder(tiers []Tier) error {
	return errNotImplemented
}

func (l *AbandonPenaltyLedger) SetParty(matchID string, players []string, captain string) error {
	return errNotImplemented
}

func (l *AbandonPenaltyLedger) PartyPenalty(matchID string) []Penalty {
	return nil
}

func (l *AbandonPenaltyLedger) Forgive(player, reason string) error {
	return errNotImplemented
}

func (l *AbandonPenaltyLedger) Stats() Stats {
	return Stats{}
}

func (l *AbandonPenaltyLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *AbandonPenaltyLedger) Restore(data []byte) error {
	return errNotImplemented
}
