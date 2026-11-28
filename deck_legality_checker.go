package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	RuleBanned     = "banned"
	RuleRestricted = "restricted"
	RuleOutOfPool  = "out_of_pool"
	RuleOverCopies = "over_copies"
	RuleLegendary  = "legendary_copies"
	RuleHeroCount  = "hero_count"
	RuleFaction    = "faction_mismatch"
	RuleDeckSize   = "deck_size"
	RuleSideboard  = "sideboard_limit"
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
}

type DeckLegalityChecker struct {
	mu     sync.Mutex
	cfg    DeckConfig
	now    time.Time
	format string
	decks  map[string]map[string]*deckCard
	pool   map[string]Card
}

func NewDeckLegalityChecker(cfg DeckConfig) *DeckLegalityChecker {
	return &DeckLegalityChecker{cfg: cfg}
}

func (c *DeckLegalityChecker) SetNow(now time.Time) {
	c.now = now
}

func (c *DeckLegalityChecker) AddCard(deck string, card Card, count int) error {
	return errNotImplemented
}

func (c *DeckLegalityChecker) RemoveCard(deck, cardID string) error {
	return errNotImplemented
}

func (c *DeckLegalityChecker) Count(deck, cardID string) int {
	return 0
}

func (c *DeckLegalityChecker) SetFormat(format string) error {
	return errNotImplemented
}

func (c *DeckLegalityChecker) Format() string {
	return ""
}

func (c *DeckLegalityChecker) Validate(deck string) Report {
	return Report{}
}

func (c *DeckLegalityChecker) Explain(deck, cardID string) (RuleHit, bool) {
	return RuleHit{}, false
}

func (c *DeckLegalityChecker) BannedList(format string) []string {
	return nil
}

func (c *DeckLegalityChecker) Sideboard(deck string) error {
	return errNotImplemented
}

func (c *DeckLegalityChecker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *DeckLegalityChecker) Restore(data []byte) error {
	return errNotImplemented
}
