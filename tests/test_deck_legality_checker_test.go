package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev2-02"
)

var deckClock = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func deckConfig() impl.DeckConfig {
	return impl.DeckConfig{
		MaxDeckCards:      30,
		MaxSideboardCards: 5,
		MaxCopiesPerCard:  2,
		MaxPoolCards:      100,
		MaxRuleHits:       10,
		Formats: []impl.FormatSpec{{
			Name:          "standard",
			Sets:          []string{"dawn", "dusk"},
			EffectiveFrom: deckClock,
			Banned:        []string{"forbidden-spell", "cursed-blade"},
			Restricted:    []string{"ancient-dragon"},
		}},
	}
}

func newDeckChecker() *impl.DeckLegalityChecker {
	checker := impl.NewDeckLegalityChecker(deckConfig())
	checker.SetNow(deckClock)
	return checker
}

func testCard(id, faction string) impl.Card {
	return impl.Card{
		ID:       id,
		Name:     id,
		Printing: "print-1",
		Rarity:   impl.RarityCommon,
		Type:     impl.CardSpell,
		Faction:  faction,
		Sets:     []string{"dawn"},
		Zone:     impl.ZoneMain,
	}
}

func testHero() impl.Card {
	return impl.Card{
		ID:       "hero-ace",
		Name:     "Ace",
		Printing: "hero-print",
		Rarity:   impl.RarityRare,
		Type:     impl.CardHero,
		Faction:  "alliance",
		Sets:     []string{"dawn"},
		Zone:     impl.ZoneMain,
	}
}

func containsRule(hits []impl.RuleHit, code string) bool {
	for _, hit := range hits {
		if hit.Code == code {
			return true
		}
	}
	return false
}

func TestAddCardAccumulatesCopies(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 2); err != nil {
		t.Fatalf("first AddCard: %v", err)
	}
	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 1); err != nil {
		t.Fatalf("second AddCard: %v", err)
	}
	if got := checker.Count("deck-1", "flame-bolt"); got != 3 {
		t.Fatalf("count = %d, want 3", got)
	}
}

func TestAddCardRejectsInvalidCount(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 0); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("zero count error = %v, want ErrInvalidCount", err)
	}
	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), -2); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("negative count error = %v, want ErrInvalidCount", err)
	}
	if got := checker.Count("deck-1", "flame-bolt"); got != 0 {
		t.Fatalf("count after rejects = %d, want 0", got)
	}
}

func TestAddCardRejectsBlankIdentity(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.AddCard("  ", testCard("flame-bolt", "alliance"), 1); !errors.Is(err, impl.ErrInvalidDeck) {
		t.Fatalf("blank deck error = %v, want ErrInvalidDeck", err)
	}
	if err := checker.AddCard("deck-1", impl.Card{}, 1); !errors.Is(err, impl.ErrInvalidCard) {
		t.Fatalf("blank card error = %v, want ErrInvalidCard", err)
	}
}

func TestAddCardHonoursDeckCapacity(t *testing.T) {
	cfg := deckConfig()
	cfg.MaxDeckCards = 2
	checker := impl.NewDeckLegalityChecker(cfg)

	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 2); err != nil {
		t.Fatalf("AddCard to capacity: %v", err)
	}
	if err := checker.AddCard("deck-1", testCard("frost-nova", "alliance"), 1); !errors.Is(err, impl.ErrDeckFull) {
		t.Fatalf("over capacity error = %v, want ErrDeckFull", err)
	}
	if got := checker.Count("deck-1", "frost-nova"); got != 0 {
		t.Fatalf("rejected card count = %d, want 0", got)
	}
}

func TestAddCardHonoursPoolCapacity(t *testing.T) {
	cfg := deckConfig()
	cfg.MaxPoolCards = 2
	checker := impl.NewDeckLegalityChecker(cfg)

	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 1); err != nil {
		t.Fatalf("AddCard first: %v", err)
	}
	if err := checker.AddCard("deck-2", testCard("frost-nova", "alliance"), 1); err != nil {
		t.Fatalf("AddCard second: %v", err)
	}
	if err := checker.AddCard("deck-2", testCard("flame-bolt", "alliance"), 1); err != nil {
		t.Fatalf("same card in another deck must not grow pool: %v", err)
	}
	if err := checker.AddCard("deck-2", testCard("storm-call", "alliance"), 1); !errors.Is(err, impl.ErrPoolLimit) {
		t.Fatalf("pool limit error = %v, want ErrPoolLimit", err)
	}
	if got := checker.Count("deck-2", "frost-nova"); got != 1 {
		t.Fatalf("second card count = %d, want 1", got)
	}
}

func TestCountAggregatesPerDeck(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.AddCard("deck-alpha", testCard("flame-bolt", "alliance"), 2); err != nil {
		t.Fatalf("AddCard deck-alpha: %v", err)
	}
	if err := checker.AddCard("deck-beta", testCard("flame-bolt", "alliance"), 3); err != nil {
		t.Fatalf("AddCard deck-beta: %v", err)
	}
	if got := checker.Count("deck-alpha", "flame-bolt"); got != 2 {
		t.Fatalf("deck-alpha count = %d, want 2", got)
	}
	if got := checker.Count("deck-beta", "flame-bolt"); got != 3 {
		t.Fatalf("deck-beta count = %d, want 3", got)
	}
	if got := checker.Count("deck-missing", "flame-bolt"); got != 0 {
		t.Fatalf("missing deck count = %d, want 0", got)
	}
}

func TestSetFormatRejectsUnknown(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.SetFormat("modern"); !errors.Is(err, impl.ErrUnknownFormat) {
		t.Fatalf("unknown format error = %v, want ErrUnknownFormat", err)
	}
	if err := checker.SetFormat("  "); !errors.Is(err, impl.ErrUnknownFormat) {
		t.Fatalf("blank format error = %v, want ErrUnknownFormat", err)
	}
	if format := checker.Format(); format != "" {
		t.Fatalf("format after rejects = %q, want empty", format)
	}
}

func TestSetFormatSelectsFormat(t *testing.T) {
	checker := newDeckChecker()

	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat standard: %v", err)
	}
	if format := checker.Format(); format != "standard" {
		t.Fatalf("format = %q, want standard", format)
	}
}

func TestBannedListSorted(t *testing.T) {
	checker := newDeckChecker()

	banned := checker.BannedList("standard")
	want := []string{"cursed-blade", "forbidden-spell"}
	if !reflect.DeepEqual(banned, want) {
		t.Fatalf("banned list = %v, want %v", banned, want)
	}
	banned[0] = "mutated"
	again := checker.BannedList("standard")
	if !reflect.DeepEqual(again, want) {
		t.Fatalf("banned list after mutation = %v, want %v", again, want)
	}
	if other := checker.BannedList("missing"); len(other) != 0 {
		t.Fatalf("banned list of unknown format = %v, want empty", other)
	}
}

func TestValidateBannedCardIsFatal(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-1", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-1", testCard("forbidden-spell", "alliance"), 1); err != nil {
		t.Fatalf("AddCard banned: %v", err)
	}

	report := checker.Validate("deck-1")
	if report.Legal {
		t.Fatal("deck with banned card reported legal")
	}
	if report.Fatal != impl.RuleBanned {
		t.Fatalf("fatal = %q, want %q", report.Fatal, impl.RuleBanned)
	}
	if !containsRule(report.Hits, impl.RuleBanned) {
		t.Fatalf("hits = %+v, want banned hit", report.Hits)
	}
}

func TestValidateOutOfPoolIsFatal(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-1", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	rotated := testCard("flame-bolt", "alliance")
	rotated.Sets = []string{"legacy"}
	if err := checker.AddCard("deck-1", rotated, 1); err != nil {
		t.Fatalf("AddCard rotated: %v", err)
	}

	report := checker.Validate("deck-1")
	if report.Fatal != impl.RuleOutOfPool {
		t.Fatalf("fatal = %q, want %q", report.Fatal, impl.RuleOutOfPool)
	}
	if report.Legal {
		t.Fatal("deck with rotated card reported legal")
	}
}

func TestValidateCopiesAndLegendary(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-copies", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-copies", testCard("flame-bolt", "alliance"), 3); err != nil {
		t.Fatalf("AddCard three copies: %v", err)
	}
	report := checker.Validate("deck-copies")
	if report.Fatal != impl.RuleOverCopies {
		t.Fatalf("copies fatal = %q, want %q", report.Fatal, impl.RuleOverCopies)
	}

	legend := testCard("titan-golem", "alliance")
	legend.Rarity = impl.RarityLegendary
	if err := checker.AddCard("deck-legend", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-legend", legend, 2); err != nil {
		t.Fatalf("AddCard two legendaries: %v", err)
	}
	report = checker.Validate("deck-legend")
	if report.Fatal != impl.RuleLegendary {
		t.Fatalf("legendary fatal = %q, want %q", report.Fatal, impl.RuleLegendary)
	}
}

func TestValidateHeroAndFaction(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-nohero", testCard("flame-bolt", "alliance"), 1); err != nil {
		t.Fatalf("AddCard spell: %v", err)
	}
	if report := checker.Validate("deck-nohero"); report.Fatal != impl.RuleHeroCount {
		t.Fatalf("missing hero fatal = %q, want %q", report.Fatal, impl.RuleHeroCount)
	}

	if err := checker.AddCard("deck-mixed", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-mixed", testCard("flame-bolt", "horde"), 1); err != nil {
		t.Fatalf("AddCard foreign faction: %v", err)
	}
	if report := checker.Validate("deck-mixed"); report.Fatal != impl.RuleFaction {
		t.Fatalf("faction fatal = %q, want %q", report.Fatal, impl.RuleFaction)
	}

	if err := checker.AddCard("deck-legal", testHero(), 1); err != nil {
		t.Fatalf("AddCard legal hero: %v", err)
	}
	if err := checker.AddCard("deck-legal", testCard("flame-bolt", "alliance"), 2); err != nil {
		t.Fatalf("AddCard legal spell: %v", err)
	}
	legal := checker.Validate("deck-legal")
	if !legal.Legal || legal.Fatal != "" {
		t.Fatalf("legal deck report = %+v, want legal with empty fatal", legal)
	}
}

func TestValidatePriorityAndExplain(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-1", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-1", testCard("forbidden-spell", "alliance"), 3); err != nil {
		t.Fatalf("AddCard banned copies: %v", err)
	}

	first := checker.Validate("deck-1")
	if first.Fatal != impl.RuleBanned {
		t.Fatalf("fatal = %q, want banned before over copies", first.Fatal)
	}
	if !containsRule(first.Hits, impl.RuleBanned) || !containsRule(first.Hits, impl.RuleOverCopies) {
		t.Fatalf("hits = %+v, want both banned and over_copies", first.Hits)
	}
	second := checker.Validate("deck-1")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated validate differs:\nfirst=%+v\nsecond=%+v", first, second)
	}
	hit, ok := checker.Explain("deck-1", "forbidden-spell")
	if !ok || hit.Code != impl.RuleBanned {
		t.Fatalf("explain = %+v ok=%v, want banned hit", hit, ok)
	}
	if _, ok := checker.Explain("deck-1", "flame-bolt"); ok {
		t.Fatal("explain found a hit for a card that is not in the deck")
	}
}

func TestSnapshotRestoreAndCorrupt(t *testing.T) {
	checker := newDeckChecker()
	if err := checker.SetFormat("standard"); err != nil {
		t.Fatalf("SetFormat: %v", err)
	}
	if err := checker.AddCard("deck-1", testHero(), 1); err != nil {
		t.Fatalf("AddCard hero: %v", err)
	}
	if err := checker.AddCard("deck-1", testCard("flame-bolt", "alliance"), 2); err != nil {
		t.Fatalf("AddCard spell: %v", err)
	}
	data, err := checker.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newDeckChecker()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	if format := restored.Format(); format != "standard" {
		t.Fatalf("restored format = %q, want standard", format)
	}
	if count := restored.Count("deck-1", "flame-bolt"); count != 2 {
		t.Fatalf("restored count = %d, want 2", count)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if count := restored.Count("deck-1", "flame-bolt"); count != 2 {
		t.Fatalf("count after corrupt restore = %d, want 2", count)
	}
}
