package task

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch50-go-game-other-02"
)

func selfStepper(t *testing.T) *impl.SaveSchemaStepper {
	t.Helper()
	s := impl.NewSaveSchemaStepper(impl.StepperConfig{
		MaxPayloadBytes: 4096,
		MaxStepFields:   4,
		MaxChain:        3,
		MaxJump:         3,
	})
	if err := s.Register(1, impl.Step{
		Rename: map[string]string{"old": "renamed"},
		Drop:   []string{"gone"},
		Add:    map[string]any{"reward": float64(1), "nested": map[string]any{"n": 2}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(2, impl.Step{Add: map[string]any{
		"season":  "s2",
		"weights": map[string]int{"attack": 2},
	}}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSelfLargeIntegerChecksum(t *testing.T) {
	s := selfStepper(t)
	const largeID int64 = 9007199254740993
	raw, err := impl.Encode(1, map[string]any{"old": "v", "id": largeID, "count": 1})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	number, ok := res.Doc["id"].(json.Number)
	if !ok || number.String() != "9007199254740993" {
		t.Fatalf("large integer changed: %#v", res.Doc["id"])
	}
	if res.Doc["count"] != float64(1) {
		t.Fatalf("small integer type changed unexpectedly: %#v", res.Doc["count"])
	}
	digest, err := impl.Checksum(res.Doc)
	if err != nil || digest != res.Digest {
		t.Fatalf("digest mismatch: %q %q (%v)", digest, res.Digest, err)
	}
}

func TestSelfUnknownAndIdempotency(t *testing.T) {
	s := selfStepper(t)
	raw, err := impl.Encode(1, map[string]any{
		"old": "value", "gone": true, "kept": "yes", "reward": "pre-existing",
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := first.Doc["old"]; ok {
		t.Fatalf("old field survived rename: %v", first.Doc)
	}
	if first.Doc["renamed"] != "value" || first.Doc["kept"] != "yes" {
		t.Fatalf("rename/preserve failed: %v", first.Doc)
	}
	if first.Doc["reward"] != "pre-existing" {
		t.Fatalf("default overwrote existing value: %v", first.Doc)
	}
	if _, ok := first.Doc["gone"]; ok {
		t.Fatalf("drop failed: %v", first.Doc)
	}
	second, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeat migration changed result:\n%#v\n%#v", first, second)
	}
	first.Doc["kept"] = "mutated"
	third, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if third.Doc["kept"] != "yes" {
		t.Fatalf("cached result was aliased: %v", third.Doc)
	}
}

func TestSelfUnknownCanBeDropped(t *testing.T) {
	s := selfStepper(t)
	if err := s.PreserveUnknown(false); err != nil {
		t.Fatal(err)
	}
	raw, err := impl.Encode(1, map[string]any{"old": "v", "legacy": "drop"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Doc["legacy"]; ok {
		t.Fatalf("unknown field survived: %v", res.Doc)
	}
	if res.Doc["renamed"] != "v" {
		t.Fatalf("known rename lost: %v", res.Doc)
	}
}

func TestSelfMaxChainAndSnapshot(t *testing.T) {
	s := selfStepper(t)
	if err := s.PreserveUnknown(false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMaxJump(1); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewSaveSchemaStepper(impl.StepperConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if restored.Current() != s.Current() {
		t.Fatalf("current mismatch: %d != %d", restored.Current(), s.Current())
	}
	raw, err := impl.Encode(1, map[string]any{"old": "v", "legacy": 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DryRun(raw); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("before snapshot jump limit = %v", err)
	}
	if _, err := restored.Migrate(raw); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("restored jump limit = %v", err)
	}
	if err := s.SetMaxJump(2); err != nil {
		t.Fatal(err)
	}
	if err := restored.SetMaxJump(2); err != nil {
		t.Fatal(err)
	}
	before, err := s.DryRun(raw)
	if err != nil {
		t.Fatal(err)
	}
	after, err := restored.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("snapshot changed migration:\n%#v\n%#v", before, after)
	}

	corrupt := append([]byte(nil), snap...)
	corrupt[len(corrupt)-1] ^= 0xff
	if err := restored.Restore(corrupt); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore = %v", err)
	}
	if restored.Current() != s.Current() {
		t.Fatalf("failed restore changed current: %d", restored.Current())
	}
}

func TestSelfMaxChain(t *testing.T) {
	s := selfStepper(t)
	if err := s.Register(3, impl.Step{Add: map[string]any{"v4": true}}); err != nil {
		t.Fatalf("register at chain cap: %v", err)
	}
	if err := s.Register(4, impl.Step{Add: map[string]any{"v5": true}}); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("register past chain cap = %v", err)
	}
	if got := s.Current(); got != 4 {
		t.Fatalf("failed register advanced current to %d", got)
	}
}

func TestSelfJumpAndFinalAlias(t *testing.T) {
	s := selfStepper(t)
	if err := s.SetMaxJump(1); err != nil {
		t.Fatal(err)
	}
	raw, err := impl.Encode(1, map[string]any{"old": "v"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(raw); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("jump limit = %v", err)
	}
	if err := s.SetMaxJump(2); err != nil {
		t.Fatal(err)
	}
	first, err := s.Migrate(raw)
	if err != nil {
		t.Fatal(err)
	}
	finalRaw, err := impl.Encode(first.To, first.Doc)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.Migrate(finalRaw)
	if err != nil {
		t.Fatal(err)
	}
	dry, err := s.DryRun(finalRaw)
	if err != nil {
		t.Fatal(err)
	}
	if retry.From != first.From || retry.To != first.To || !reflect.DeepEqual(retry.Steps, first.Steps) {
		t.Fatalf("final payload retry was not first result: first=%#v retry=%#v", first, retry)
	}
	if !reflect.DeepEqual(dry, retry) {
		t.Fatalf("dry run differs from migrate after cache: dry=%#v migrate=%#v", dry, retry)
	}
}
