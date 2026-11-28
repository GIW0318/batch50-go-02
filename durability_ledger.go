package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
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
}

func NewDurabilityLedger(cfg DurabilityConfig) *DurabilityLedger {
	return &DurabilityLedger{
		cfg:     cfg,
		items:   make(map[string]map[string]*itemState),
		itemMax: make(map[string]int),
		caps:    make(map[string]int),
	}
}

func (l *DurabilityLedger) Equip(playerID, itemID string, max int) error {
	if isBlank(playerID) || isBlank(itemID) {
		return ErrBlankIdentifier
	}
	if max <= 0 {
		return ErrInvalidMax
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.items == nil {
		l.items = make(map[string]map[string]*itemState)
	}
	if l.itemMax == nil {
		l.itemMax = make(map[string]int)
	}
	if l.caps == nil {
		l.caps = make(map[string]int)
	}

	playerItems := l.items[playerID]
	if playerItems == nil {
		playerItems = make(map[string]*itemState)
		l.items[playerID] = playerItems
	}
	if _, exists := playerItems[itemID]; exists {
		return ErrItemExists
	}
	if l.cfg.MaxItemsPerPlayer <= 0 || len(playerItems) >= l.cfg.MaxItemsPerPlayer {
		return ErrItemLimit
	}

	repairCap := max
	capOverridden := false
	if savedCap, ok := l.caps[itemID]; ok && savedCap > 0 && savedCap <= max {
		repairCap = savedCap
		capOverridden = true
	}

	playerItems[itemID] = &itemState{
		current:       max,
		max:           max,
		repairCap:     repairCap,
		capOverridden: capOverridden,
	}
	if knownMax, ok := l.itemMax[itemID]; !ok || max < knownMax {
		l.itemMax[itemID] = max
	}
	return nil
}

func (l *DurabilityLedger) Wear(playerID, itemID string, amount int) (State, error) {
	if isBlank(playerID) || isBlank(itemID) {
		return State{}, ErrBlankIdentifier
	}
	if amount <= 0 {
		return State{}, ErrInvalidAmount
	}
	if amount > l.cfg.MaxWearPerCall {
		return State{}, ErrWearLimit
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	item, ok := l.findItem(playerID, itemID)
	if !ok {
		return State{}, ErrUnknownItem
	}
	if item.current <= 0 {
		return makeState(playerID, itemID, item), nil
	}

	if amount > item.current {
		amount = item.current
	}
	item.current -= amount
	item.wearCount++
	return makeState(playerID, itemID, item), nil
}

func (l *DurabilityLedger) Repair(playerID, itemID string, amount int) (Cost, error) {
	if isBlank(playerID) || isBlank(itemID) {
		return Cost{}, ErrBlankIdentifier
	}
	if amount <= 0 {
		return Cost{}, ErrInvalidAmount
	}
	if amount > l.cfg.MaxRepairPerCall {
		return Cost{}, ErrRepairLimit
	}
	if l.cfg.GoldPerPoint < 0 {
		return Cost{}, ErrInvalidAmount
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	item, ok := l.findItem(playerID, itemID)
	if !ok {
		return Cost{}, ErrUnknownItem
	}

	repairCap := item.repairCap
	if repairCap <= 0 || repairCap > item.max {
		repairCap = item.max
	}
	missing := repairCap - item.current
	if missing < 0 {
		missing = 0
	}
	repaired := amount
	if repaired > missing {
		repaired = missing
	}

	maxInt := int(^uint(0) >> 1)
	if repaired > 0 && l.cfg.GoldPerPoint > maxInt/repaired {
		return Cost{}, ErrInvalidAmount
	}
	if repaired > 0 {
		item.current += repaired
		item.repairCount++
	}

	gold := repaired * l.cfg.GoldPerPoint
	return Cost{Repaired: repaired, Gold: gold}, nil
}

func (l *DurabilityLedger) State(playerID, itemID string) (State, error) {
	if isBlank(playerID) || isBlank(itemID) {
		return State{}, ErrBlankIdentifier
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	item, ok := l.findItem(playerID, itemID)
	if !ok {
		return State{}, ErrUnknownItem
	}
	return makeState(playerID, itemID, item), nil
}

func (l *DurabilityLedger) Broken(playerID string) []string {
	if isBlank(playerID) {
		return []string{}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	playerItems := l.items[playerID]
	broken := make([]string, 0)
	for itemID, item := range playerItems {
		if item.current <= 0 {
			broken = append(broken, itemID)
		}
	}
	sort.Strings(broken)
	return broken
}

func (l *DurabilityLedger) SetRepairCap(itemID string, cap int) error {
	if isBlank(itemID) {
		return ErrBlankIdentifier
	}
	if cap <= 0 {
		return ErrInvalidCap
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	itemMax := 0
	found := false
	for _, playerItems := range l.items {
		if item, ok := playerItems[itemID]; ok {
			if !found || item.max < itemMax {
				itemMax = item.max
			}
			found = true
		}
	}
	if !found {
		itemMax, found = l.itemMax[itemID]
	}
	if !found {
		return ErrUnknownItem
	}
	if cap > itemMax {
		return ErrInvalidCap
	}

	if l.caps == nil {
		l.caps = make(map[string]int)
	}
	l.caps[itemID] = cap
	for _, playerItems := range l.items {
		if item, ok := playerItems[itemID]; ok {
			item.repairCap = cap
			item.capOverridden = true
		}
	}
	return nil
}

func (l *DurabilityLedger) Sweep() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	removed := 0
	for playerID, playerItems := range l.items {
		for itemID, item := range playerItems {
			if item.current <= 0 {
				delete(playerItems, itemID)
				removed++
			}
		}
		if len(playerItems) == 0 {
			delete(l.items, playerID)
		}
	}
	return removed
}

func (l *DurabilityLedger) Equipped(playerID string) []State {
	if isBlank(playerID) {
		return []State{}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	playerItems := l.items[playerID]
	itemIDs := make([]string, 0, len(playerItems))
	for itemID := range playerItems {
		itemIDs = append(itemIDs, itemID)
	}
	sort.Strings(itemIDs)

	states := make([]State, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		states = append(states, makeState(playerID, itemID, playerItems[itemID]))
	}
	return states
}

func (l *DurabilityLedger) Power(playerID string) int {
	if isBlank(playerID) {
		return 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	power := 0
	for _, item := range l.items[playerID] {
		if item.current > 0 {
			power += item.current
		}
	}
	return power
}

func (l *DurabilityLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	playerIDs := make([]string, 0, len(l.items))
	for playerID := range l.items {
		playerIDs = append(playerIDs, playerID)
	}
	sort.Strings(playerIDs)

	snapshot := durabilitySnapshot{
		Version: durabilitySnapshotVersion,
		Players: make([]playerSnapshot, 0, len(playerIDs)),
	}
	for _, playerID := range playerIDs {
		playerItems := l.items[playerID]
		itemIDs := make([]string, 0, len(playerItems))
		for itemID := range playerItems {
			itemIDs = append(itemIDs, itemID)
		}
		sort.Strings(itemIDs)

		player := playerSnapshot{
			PlayerID: playerID,
			Items:    make([]itemSnapshot, 0, len(itemIDs)),
		}
		for _, itemID := range itemIDs {
			item := playerItems[itemID]
			repairCap := item.repairCap
			if repairCap <= 0 || repairCap > item.max {
				repairCap = item.max
			}
			player.Items = append(player.Items, itemSnapshot{
				ItemID:        itemID,
				Current:       item.current,
				Max:           item.max,
				WearCount:     item.wearCount,
				RepairCount:   item.repairCount,
				RepairCap:     repairCap,
				CapOverridden: item.capOverridden,
				Broken:        item.current <= 0,
			})
		}
		if len(player.Items) > 0 {
			snapshot.Players = append(snapshot.Players, player)
		}
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func (l *DurabilityLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot durabilitySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != durabilitySnapshotVersion {
		return ErrBadSnapshot
	}

	items := make(map[string]map[string]*itemState)
	itemMax := make(map[string]int)
	caps := make(map[string]int)
	for _, player := range snapshot.Players {
		if isBlank(player.PlayerID) {
			return ErrBadSnapshot
		}
		if len(player.Items) == 0 {
			return ErrBadSnapshot
		}
		if _, exists := items[player.PlayerID]; exists {
			return ErrBadSnapshot
		}
		itemLimit := l.cfg.MaxItemsPerPlayer
		if itemLimit < 0 {
			itemLimit = 0
		}
		if len(player.Items) > itemLimit {
			return ErrBadSnapshot
		}

		playerItems := make(map[string]*itemState, len(player.Items))
		for _, item := range player.Items {
			if isBlank(item.ItemID) || item.Max <= 0 {
				return ErrBadSnapshot
			}
			if _, exists := playerItems[item.ItemID]; exists {
				return ErrBadSnapshot
			}
			if item.Current < 0 || item.Current > item.Max {
				return ErrBadSnapshot
			}
			if item.WearCount < 0 || item.RepairCount < 0 {
				return ErrBadSnapshot
			}
			if item.Broken != (item.Current == 0) {
				return ErrBadSnapshot
			}
			if item.RepairCap <= 0 || item.RepairCap > item.Max {
				return ErrBadSnapshot
			}
			if !item.CapOverridden && item.RepairCap != item.Max {
				return ErrBadSnapshot
			}

			playerItems[item.ItemID] = &itemState{
				current:       item.Current,
				max:           item.Max,
				wearCount:     item.WearCount,
				repairCount:   item.RepairCount,
				repairCap:     item.RepairCap,
				capOverridden: item.CapOverridden,
			}
			if knownMax, ok := itemMax[item.ItemID]; !ok || item.Max < knownMax {
				itemMax[item.ItemID] = item.Max
			}
			if item.CapOverridden {
				if existingCap, ok := caps[item.ItemID]; !ok || item.RepairCap < existingCap {
					caps[item.ItemID] = item.RepairCap
				}
			}
		}
		items[player.PlayerID] = playerItems
	}

	l.mu.Lock()
	l.items = items
	l.itemMax = itemMax
	l.caps = caps
	l.mu.Unlock()
	return nil
}

const durabilitySnapshotVersion = 1

type durabilitySnapshot struct {
	Version int              `json:"version"`
	Players []playerSnapshot `json:"players"`
}

type playerSnapshot struct {
	PlayerID string         `json:"player_id"`
	Items    []itemSnapshot `json:"items"`
}

type itemSnapshot struct {
	ItemID        string `json:"item_id"`
	Current       int    `json:"current"`
	Max           int    `json:"max"`
	WearCount     int    `json:"wear_count"`
	RepairCount   int    `json:"repair_count"`
	RepairCap     int    `json:"repair_cap"`
	CapOverridden bool   `json:"cap_overridden"`
	Broken        bool   `json:"broken"`
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (l *DurabilityLedger) findItem(playerID, itemID string) (*itemState, bool) {
	playerItems := l.items[playerID]
	if playerItems == nil {
		return nil, false
	}
	item, ok := playerItems[itemID]
	return item, ok
}

func makeState(playerID, itemID string, item *itemState) State {
	return State{
		PlayerID:    playerID,
		ItemID:      itemID,
		Current:     item.current,
		Max:         item.max,
		Broken:      item.current <= 0,
		WearCount:   item.wearCount,
		RepairCount: item.repairCount,
	}
}
