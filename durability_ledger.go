package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankIdentifier = errors.New("identifier is required")
	ErrInvalidMax      = errors.New("max durability must be positive")
	ErrItemExists      = errors.New("item already equipped")
	ErrItemLimit       = errors.New("item limit reached")
	ErrUnknownItem     = errors.New("item not found")
	ErrInvalidAmount   = errors.New("amount must be positive")
	ErrWearLimit       = errors.New("wear amount exceeds per-call limit")
	ErrRepairLimit     = errors.New("repair amount exceeds per-call limit")
	ErrInvalidCap      = errors.New("repair cap out of range")
	ErrBadSnapshot     = errors.New("invalid durability snapshot")
)

type State struct {
	PlayerID    string
	ItemID      string
	Current     int
	Max         int
	Broken      bool
	WearCount   int
	RepairCount int
}

type Cost struct {
	Repaired int
	Gold     int
}

type DurabilityConfig struct {
	MaxItemsPerPlayer int
	MaxWearPerCall    int
	MaxRepairPerCall  int
	DefaultRepairCap  int
	GoldPerPoint      int
}

type itemState struct {
	current       int
	max           int
	wearCount     int
	repairCount   int
	repairCap     int
	capOverridden bool
}

type DurabilityLedger struct {
	mu      sync.Mutex
	cfg     DurabilityConfig
	items   map[string]map[string]*itemState
	itemMax map[string]int
	caps    map[string]int
	order   map[string][]string
}

func NewDurabilityLedger(cfg DurabilityConfig) *DurabilityLedger {
	return &DurabilityLedger{cfg: cfg}
}

func (l *DurabilityLedger) Equip(playerID, itemID string, max int) error {
	return errNotImplemented
}

func (l *DurabilityLedger) Wear(playerID, itemID string, amount int) (State, error) {
	return State{}, errNotImplemented
}

func (l *DurabilityLedger) Repair(playerID, itemID string, amount int) (Cost, error) {
	return Cost{}, errNotImplemented
}

func (l *DurabilityLedger) State(playerID, itemID string) (State, error) {
	return State{}, errNotImplemented
}

func (l *DurabilityLedger) Broken(playerID string) []string {
	return nil
}

func (l *DurabilityLedger) SetRepairCap(itemID string, cap int) error {
	return errNotImplemented
}

func (l *DurabilityLedger) Sweep() int {
	return 0
}

func (l *DurabilityLedger) Equipped(playerID string) []State {
	return nil
}

func (l *DurabilityLedger) Power(playerID string) int {
	return 0
}

func (l *DurabilityLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *DurabilityLedger) Restore(data []byte) error {
	return errNotImplemented
}
