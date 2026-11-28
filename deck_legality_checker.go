package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// 卡牌区域。
const (
	ZoneMain = "main"
	ZoneSide = "side"
)

// 稀有度。
const (
	RarityCommon    = "common"
	RarityRare      = "rare"
	RarityLegendary = "legendary"
)

// 卡牌类型。
const (
	CardHero   = "hero"
	CardSpell  = "spell"
	CardMinion = "minion"
)

// 裁定代码，同时用作 Report.Fatal 的取值。
const (
	RuleBanned         = "banned"
	RuleRestricted     = "restricted"
	RuleOutOfPool      = "out_of_pool"
	RuleOverCopies     = "over_copies"
	RuleLegendary      = "legendary_copies"
	RuleHeroCount      = "hero_count"
	RuleFaction        = "faction_mismatch"
	RuleDeckSize       = "deck_size"
	RuleSideboard      = "sideboard_limit"
	RuleFormatRequired = "format_required"
	RuleInvalidDeck    = "invalid_deck"
)

const (
	SeverityFatal = "fatal"
	SeverityWarn  = "warn"
)

var (
	ErrInvalidDeck    = errors.New("invalid deck id")
	ErrInvalidCard    = errors.New("invalid card")
	ErrInvalidCount   = errors.New("invalid card count")
	ErrDeckFull       = errors.New("deck card limit reached")
	ErrPoolLimit      = errors.New("card pool limit reached")
	ErrUnknownFormat  = errors.New("unknown format")
	ErrFormatRequired = errors.New("format not selected")
	ErrCardNotFound   = errors.New("card not found in deck")
	ErrSideboardLimit = errors.New("sideboard limit reached")
	ErrBadSnapshot    = errors.New("invalid deck snapshot")
)

type Card struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Printing string   `json:"printing"`
	Rarity   string   `json:"rarity"`
	Type     string   `json:"type"`
	Faction  string   `json:"faction"`
	Sets     []string `json:"sets"`
	Zone     string   `json:"zone"`
}

type FormatSpec struct {
	Name          string    `json:"name"`
	Sets          []string  `json:"sets"`
	EffectiveFrom time.Time `json:"effective_from"`
	Banned        []string  `json:"banned"`
	Restricted    []string  `json:"restricted"`
}

type DeckConfig struct {
	MaxDeckCards      int          `json:"max_deck_cards"`
	MaxSideboardCards int          `json:"max_sideboard_cards"`
	MaxCopiesPerCard  int          `json:"max_copies_per_card"`
	MaxPoolCards      int          `json:"max_pool_cards"`
	MaxRuleHits       int          `json:"max_rule_hits"`
	Formats           []FormatSpec `json:"formats"`
}

type RuleHit struct {
	Code     string `json:"code"`
	CardID   string `json:"card_id"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type Report struct {
	Deck  string    `json:"deck"`
	Legal bool      `json:"legal"`
	Fatal string    `json:"fatal"`
	Hits  []RuleHit `json:"hits"`
}

type deckCard struct {
	card  Card
	count int
	side  int
}

type DeckLegalityChecker struct {
	mu     sync.Mutex
	cfg    DeckConfig
	now    time.Time
	format string
	decks  map[string]map[string]*deckCard
	pool   map[string]Card
}

type cardState struct {
	id    string
	card  Card
	count int
	side  int
}

func NewDeckLegalityChecker(cfg DeckConfig) *DeckLegalityChecker {
	return &DeckLegalityChecker{
		cfg:   cloneConfig(cfg),
		decks: make(map[string]map[string]*deckCard),
		pool:  make(map[string]Card),
	}
}

func (c *DeckLegalityChecker) SetNow(now time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

func (c *DeckLegalityChecker) AddCard(deck string, card Card, count int) error {
	deckID := strings.TrimSpace(deck)
	if deckID == "" {
		return ErrInvalidDeck
	}

	card = normalizeCard(card)
	if card.ID == "" {
		return ErrInvalidCard
	}
	if count < 1 {
		return ErrInvalidCount
	}

	zone, ok := normalizeZone(card.Zone)
	if !ok {
		return ErrInvalidCard
	}
	card.Zone = zone

	c.mu.Lock()
	defer c.mu.Unlock()

	var deckCards map[string]*deckCard
	if c.decks != nil {
		deckCards = c.decks[deckID]
	}

	deckTotal := 0
	for _, item := range deckCards {
		deckTotal += item.count
	}
	if exceedsLimit(deckTotal, count, c.cfg.MaxDeckCards) {
		return ErrDeckFull
	}

	poolCard, inPool := c.pool[card.ID]
	if !inPool && c.cfg.MaxPoolCards > 0 && len(c.pool) >= c.cfg.MaxPoolCards {
		return ErrPoolLimit
	}

	if c.pool == nil {
		c.pool = make(map[string]Card)
	}
	if c.decks == nil {
		c.decks = make(map[string]map[string]*deckCard)
	}
	if deckCards == nil {
		deckCards = make(map[string]*deckCard)
		c.decks[deckID] = deckCards
	}

	existing := deckCards[card.ID]
	if existing == nil {
		existing = &deckCard{card: cloneCard(card)}
		deckCards[card.ID] = existing
	} else {
		existing.card = mergeCards(existing.card, card)
	}
	existing.count += count
	if zone == ZoneSide {
		existing.side += count
	}
	if inPool {
		c.pool[card.ID] = mergeCards(poolCard, card)
	} else {
		c.pool[card.ID] = cloneCard(card)
	}

	return nil
}

func (c *DeckLegalityChecker) RemoveCard(deck, cardID string) error {
	deckID := strings.TrimSpace(deck)
	if deckID == "" {
		return ErrInvalidDeck
	}
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return ErrInvalidCard
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	deckCards := c.decks[deckID]
	if deckCards == nil {
		return ErrCardNotFound
	}
	if _, ok := deckCards[cardID]; !ok {
		return ErrCardNotFound
	}
	delete(deckCards, cardID)
	if len(deckCards) == 0 {
		delete(c.decks, deckID)
	}
	return nil
}

func (c *DeckLegalityChecker) Count(deck, cardID string) int {
	deckID := strings.TrimSpace(deck)
	cardID = strings.TrimSpace(cardID)
	if deckID == "" || cardID == "" {
		return 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	item := c.decks[deckID][cardID]
	if item == nil {
		return 0
	}
	return item.count
}

func (c *DeckLegalityChecker) SetFormat(format string) error {
	format = strings.TrimSpace(format)
	if format == "" {
		return ErrUnknownFormat
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, spec := range c.cfg.Formats {
		if strings.TrimSpace(spec.Name) == format {
			c.format = format
			return nil
		}
	}
	return ErrUnknownFormat
}

func (c *DeckLegalityChecker) Format() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.format
}

func (c *DeckLegalityChecker) Validate(deck string) Report {
	deckID := strings.TrimSpace(deck)

	c.mu.Lock()
	defer c.mu.Unlock()

	report := Report{Deck: deck, Hits: []RuleHit{}}
	if deckID == "" {
		report.Fatal = RuleInvalidDeck
		report.Hits = append(report.Hits, RuleHit{
			Code:     RuleInvalidDeck,
			Severity: SeverityFatal,
			Message:  ErrInvalidDeck.Error(),
		})
		return report
	}
	if c.format == "" {
		report.Fatal = RuleFormatRequired
		report.Hits = append(report.Hits, RuleHit{
			Code:     RuleFormatRequired,
			Severity: SeverityFatal,
			Message:  ErrFormatRequired.Error(),
		})
		return report
	}

	spec, ok := c.activeFormatLocked(c.format)
	if !ok {
		report.Fatal = RuleFormatRequired
		report.Hits = append(report.Hits, RuleHit{
			Code:     RuleFormatRequired,
			Severity: SeverityFatal,
			Message:  ErrFormatRequired.Error(),
		})
		return report
	}

	hits, fatal := c.validateLocked(deckID, spec)
	if c.cfg.MaxRuleHits > 0 && len(hits) > c.cfg.MaxRuleHits {
		hits = hits[:c.cfg.MaxRuleHits]
	}
	report.Hits = hits
	report.Fatal = fatal
	report.Legal = len(hits) == 0 && fatal == ""
	return report
}

func (c *DeckLegalityChecker) Explain(deck, cardID string) (RuleHit, bool) {
	deckID := strings.TrimSpace(deck)
	cardID = strings.TrimSpace(cardID)
	if deckID == "" || cardID == "" {
		return RuleHit{}, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.format == "" {
		return RuleHit{}, false
	}
	spec, ok := c.activeFormatLocked(c.format)
	if !ok {
		return RuleHit{}, false
	}
	hits, _ := c.validateLocked(deckID, spec)
	for _, hit := range hits {
		if hit.CardID == cardID {
			return hit, true
		}
	}
	return RuleHit{}, false
}

func (c *DeckLegalityChecker) BannedList(format string) []string {
	format = strings.TrimSpace(format)
	if format == "" {
		return []string{}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	spec, ok := c.activeFormatLocked(format)
	if !ok {
		spec, ok = c.latestFormatLocked(format)
	}
	if !ok {
		return []string{}
	}
	seen := make(map[string]struct{}, len(spec.Banned))
	for _, id := range spec.Banned {
		id = strings.TrimSpace(id)
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (c *DeckLegalityChecker) Sideboard(deck string) error {
	deckID := strings.TrimSpace(deck)
	if deckID == "" {
		return ErrInvalidDeck
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	deckCards := c.decks[deckID]
	deckTotal := 0
	sideTotal := 0
	for _, item := range deckCards {
		deckTotal += item.count
		sideTotal += item.side
	}
	if c.cfg.MaxSideboardCards > 0 && sideTotal > c.cfg.MaxSideboardCards {
		return ErrSideboardLimit
	}
	if c.cfg.MaxDeckCards > 0 && deckTotal > c.cfg.MaxDeckCards {
		return ErrSideboardLimit
	}
	return nil
}

func (c *DeckLegalityChecker) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	deckIDs := make([]string, 0, len(c.decks))
	for id := range c.decks {
		deckIDs = append(deckIDs, id)
	}
	sort.Strings(deckIDs)

	decks := make([]snapshotDeck, 0, len(deckIDs))
	for _, deckID := range deckIDs {
		cardIDs := make([]string, 0, len(c.decks[deckID]))
		for id := range c.decks[deckID] {
			cardIDs = append(cardIDs, id)
		}
		sort.Strings(cardIDs)

		cards := make([]snapshotDeckCard, 0, len(cardIDs))
		for _, cardID := range cardIDs {
			item := c.decks[deckID][cardID]
			cards = append(cards, snapshotDeckCard{
				Card:  cloneCard(item.card),
				Count: item.count,
				Side:  item.side,
			})
		}
		decks = append(decks, snapshotDeck{ID: deckID, Cards: cards})
	}

	poolIDs := make([]string, 0, len(c.pool))
	for id := range c.pool {
		poolIDs = append(poolIDs, id)
	}
	sort.Strings(poolIDs)
	pool := make([]snapshotPoolCard, 0, len(poolIDs))
	for _, id := range poolIDs {
		pool = append(pool, snapshotPoolCard{Card: cloneCard(c.pool[id])})
	}

	payload := snapshotPayload{
		Format: c.format,
		Now:    c.now,
		Decks:  decks,
		Pool:   pool,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payloadBytes)
	envelope := snapshotEnvelope{
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payloadBytes,
	}
	return json.Marshal(envelope)
}

func (c *DeckLegalityChecker) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if len(data) == 0 || json.Unmarshal(data, &envelope) != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if !strings.EqualFold(envelope.Checksum, hex.EncodeToString(sum[:])) {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != strings.TrimSpace(payload.Format) {
		return ErrBadSnapshot
	}

	pool := make(map[string]Card, len(payload.Pool))
	for _, item := range payload.Pool {
		card := normalizeCard(item.Card)
		if card.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := pool[card.ID]; exists {
			return ErrBadSnapshot
		}
		pool[card.ID] = card
	}

	decks := make(map[string]map[string]*deckCard, len(payload.Decks))
	for _, deck := range payload.Decks {
		deckID := strings.TrimSpace(deck.ID)
		if deckID == "" || deckID != deck.ID {
			return ErrBadSnapshot
		}
		if _, exists := decks[deckID]; exists {
			return ErrBadSnapshot
		}

		deckCards := make(map[string]*deckCard, len(deck.Cards))
		for _, item := range deck.Cards {
			card := normalizeCard(item.Card)
			if card.ID == "" || item.Count < 1 || item.Side < 0 || item.Side > item.Count {
				return ErrBadSnapshot
			}
			if _, exists := deckCards[card.ID]; exists {
				return ErrBadSnapshot
			}
			if _, ok := pool[card.ID]; !ok {
				return ErrBadSnapshot
			}
			deckCards[card.ID] = &deckCard{card: card, count: item.Count, side: item.Side}
		}
		decks[deckID] = deckCards
	}

	c.mu.Lock()
	c.decks = decks
	c.pool = pool
	c.format = payload.Format
	c.now = payload.Now
	c.mu.Unlock()
	return nil
}

func (c *DeckLegalityChecker) validateLocked(deckID string, spec FormatSpec) ([]RuleHit, string) {
	deckCards := c.decks[deckID]
	cards := make([]cardState, 0, len(deckCards))
	for id, item := range deckCards {
		cards = append(cards, cardState{
			id:    id,
			card:  item.card,
			count: item.count,
			side:  item.side,
		})
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].id < cards[j].id })

	banned := toSet(spec.Banned)
	restricted := toSet(spec.Restricted)
	legalSets := toSet(spec.Sets)

	groups := make([][]RuleHit, 9)
	addHit := func(group int, hit RuleHit) {
		groups[group] = append(groups[group], hit)
	}

	for _, item := range cards {
		if _, ok := banned[item.id]; ok {
			addHit(0, RuleHit{
				Code:     RuleBanned,
				CardID:   item.id,
				Severity: SeverityFatal,
				Message:  fmt.Sprintf("card %q is banned in format %q", item.id, c.format),
			})
		}
		if !cardInPool(item.card, legalSets) {
			addHit(1, RuleHit{
				Code:     RuleOutOfPool,
				CardID:   item.id,
				Severity: SeverityFatal,
				Message:  fmt.Sprintf("card %q is outside the card pool for format %q", item.id, c.format),
			})
		}
		if _, ok := restricted[item.id]; ok && item.count > 1 {
			addHit(2, RuleHit{
				Code:     RuleRestricted,
				CardID:   item.id,
				Severity: SeverityFatal,
				Message:  fmt.Sprintf("restricted card %q exceeds one copy across main deck and sideboard", item.id),
			})
		}

		legendary := isLegendary(item.card)
		hero := isHero(item.card)
		if !legendary && !hero && c.cfg.MaxCopiesPerCard > 0 && item.count > c.cfg.MaxCopiesPerCard {
			addHit(3, RuleHit{
				Code:     RuleOverCopies,
				CardID:   item.id,
				Severity: SeverityFatal,
				Message:  fmt.Sprintf("card %q has %d copies, limit is %d", item.id, item.count, c.cfg.MaxCopiesPerCard),
			})
		}
		if legendary && item.count > 1 {
			addHit(4, RuleHit{
				Code:     RuleLegendary,
				CardID:   item.id,
				Severity: SeverityFatal,
				Message:  fmt.Sprintf("legendary card %q has more than one copy", item.id),
			})
		}
	}

	heroCount := 0
	heroID := ""
	var heroCard *cardState
	for i := range cards {
		if !isHero(cards[i].card) {
			continue
		}
		heroCount += cards[i].count
		if heroCard == nil {
			heroID = cards[i].id
			heroCard = &cards[i]
		}
	}
	if heroCount != 1 {
		addHit(5, RuleHit{
			Code:     RuleHeroCount,
			CardID:   heroID,
			Severity: SeverityFatal,
			Message:  fmt.Sprintf("deck must contain exactly one hero, found %d", heroCount),
		})
	}

	if heroCount == 1 && heroCard != nil {
		for _, item := range cards {
			if isHero(item.card) {
				continue
			}
			if item.card.Faction != heroCard.card.Faction {
				addHit(6, RuleHit{
					Code:     RuleFaction,
					CardID:   item.id,
					Severity: SeverityFatal,
					Message:  fmt.Sprintf("card %q faction %q does not match hero faction %q", item.id, item.card.Faction, heroCard.card.Faction),
				})
			}
		}
	}

	deckTotal := 0
	sideTotal := 0
	for _, item := range cards {
		deckTotal += item.count
		sideTotal += item.side
	}
	if c.cfg.MaxDeckCards > 0 && deckTotal > c.cfg.MaxDeckCards {
		addHit(7, RuleHit{
			Code:     RuleDeckSize,
			Severity: SeverityFatal,
			Message:  fmt.Sprintf("deck has %d cards, limit is %d", deckTotal, c.cfg.MaxDeckCards),
		})
	}
	if (c.cfg.MaxSideboardCards > 0 && sideTotal > c.cfg.MaxSideboardCards) ||
		(c.cfg.MaxDeckCards > 0 && deckTotal > c.cfg.MaxDeckCards) {
		addHit(8, RuleHit{
			Code:     RuleSideboard,
			Severity: SeverityFatal,
			Message:  fmt.Sprintf("sideboard has %d cards and combined deck has %d cards", sideTotal, deckTotal),
		})
	}

	totalHits := 0
	for _, group := range groups {
		totalHits += len(group)
	}
	hits := make([]RuleHit, 0, totalHits)
	fatal := ""
	for _, group := range groups {
		if fatal == "" && len(group) > 0 {
			fatal = group[0].Code
		}
		hits = append(hits, group...)
	}
	return hits, fatal
}

func (c *DeckLegalityChecker) activeFormatLocked(name string) (FormatSpec, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return FormatSpec{}, false
	}

	var best FormatSpec
	found := false
	for _, spec := range c.cfg.Formats {
		if strings.TrimSpace(spec.Name) != name {
			continue
		}
		if c.now.Before(spec.EffectiveFrom) {
			continue
		}
		if !found || spec.EffectiveFrom.After(best.EffectiveFrom) {
			best = cloneFormatSpec(spec)
			found = true
		}
	}
	return best, found
}

func (c *DeckLegalityChecker) latestFormatLocked(name string) (FormatSpec, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return FormatSpec{}, false
	}

	var best FormatSpec
	found := false
	for _, spec := range c.cfg.Formats {
		if strings.TrimSpace(spec.Name) != name {
			continue
		}
		if !found || spec.EffectiveFrom.After(best.EffectiveFrom) {
			best = cloneFormatSpec(spec)
			found = true
		}
	}
	return best, found
}

func exceedsLimit(current, added, limit int) bool {
	return limit > 0 && (current > limit || added > limit-current)
}

func normalizeCard(card Card) Card {
	card = cloneCard(card)
	card.ID = strings.TrimSpace(card.ID)
	card.Zone = strings.TrimSpace(card.Zone)
	return card
}

func normalizeZone(zone string) (string, bool) {
	switch strings.TrimSpace(zone) {
	case "", ZoneMain:
		return ZoneMain, true
	case ZoneSide:
		return ZoneSide, true
	default:
		return "", false
	}
}

func isHero(card Card) bool {
	return strings.EqualFold(strings.TrimSpace(card.Type), CardHero)
}

func isLegendary(card Card) bool {
	return strings.EqualFold(strings.TrimSpace(card.Rarity), RarityLegendary)
}

func cardInPool(card Card, legalSets map[string]struct{}) bool {
	if len(card.Sets) == 0 {
		return false
	}
	if len(legalSets) == 0 {
		return true
	}
	for _, set := range card.Sets {
		if _, ok := legalSets[strings.TrimSpace(set)]; ok {
			return true
		}
	}
	return false
}

func toSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			set[value] = struct{}{}
		}
	}
	return set
}

func mergeCards(left, right Card) Card {
	merged := cloneCard(left)
	if merged.ID == "" {
		merged.ID = right.ID
	}
	if merged.Name == "" {
		merged.Name = right.Name
	}
	if merged.Printing == "" {
		merged.Printing = right.Printing
	}
	if merged.Rarity == "" {
		merged.Rarity = right.Rarity
	}
	if merged.Type == "" {
		merged.Type = right.Type
	}
	if merged.Faction == "" {
		merged.Faction = right.Faction
	}
	if merged.Zone == "" {
		merged.Zone = right.Zone
	}
	merged.Sets = mergeStringSets(merged.Sets, right.Sets)
	return merged
}

func mergeStringSets(left, right []string) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	for _, values := range [][]string{left, right} {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				seen[value] = struct{}{}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for value := range seen {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func cloneCard(card Card) Card {
	card.Sets = cloneStrings(card.Sets)
	return card
}

func cloneFormatSpec(spec FormatSpec) FormatSpec {
	spec.Sets = cloneStrings(spec.Sets)
	spec.Banned = cloneStrings(spec.Banned)
	spec.Restricted = cloneStrings(spec.Restricted)
	return spec
}

func cloneConfig(cfg DeckConfig) DeckConfig {
	if cfg.Formats != nil {
		formats := make([]FormatSpec, len(cfg.Formats))
		for i, spec := range cfg.Formats {
			formats[i] = cloneFormatSpec(spec)
		}
		cfg.Formats = formats
	}
	return cfg
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

const snapshotVersion = 1

type snapshotEnvelope struct {
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type snapshotPayload struct {
	Format string             `json:"format"`
	Now    time.Time          `json:"now"`
	Decks  []snapshotDeck     `json:"decks"`
	Pool   []snapshotPoolCard `json:"pool"`
}

type snapshotDeck struct {
	ID    string             `json:"id"`
	Cards []snapshotDeckCard `json:"cards"`
}

type snapshotDeckCard struct {
	Card  Card `json:"card"`
	Count int  `json:"count"`
	Side  int  `json:"side"`
}

type snapshotPoolCard struct {
	Card Card `json:"card"`
}
