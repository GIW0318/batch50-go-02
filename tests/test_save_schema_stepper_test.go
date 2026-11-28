package task

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	impl "gsb/batch50-go-game-other-02"
)

func stepperConfig() impl.StepperConfig {
	return impl.StepperConfig{
		MaxPayloadBytes: 4096,
		MaxStepFields:   4,
		MaxChain:        8,
		MaxJump:         4,
	}
}

func newStepper() *impl.SaveSchemaStepper {
	return impl.NewSaveSchemaStepper(stepperConfig())
}

func stepperWithTwoSteps(t *testing.T) *impl.SaveSchemaStepper {
	t.Helper()
	s := newStepper()
	if err := s.Register(1, impl.Step{
		Add:  map[string]any{"stamina": "full"},
		Drop: []string{"energy"},
	}); err != nil {
		t.Fatalf("register version 1 step: %v", err)
	}
	if err := s.Register(2, impl.Step{
		Add: map[string]any{"season": "s1"},
	}); err != nil {
		t.Fatalf("register version 2 step: %v", err)
	}
	return s
}

func TestRegisterRejectsDuplicateInvalidAndEmpty(t *testing.T) {
	s := newStepper()
	if err := s.Register(1, impl.Step{Add: map[string]any{"stamina": "full"}}); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := s.Register(1, impl.Step{Add: map[string]any{"other": "x"}}); !errors.Is(err, impl.ErrStepExists) {
		t.Fatalf("duplicate register error = %v, want ErrStepExists", err)
	}
	if err := s.Register(3, impl.Step{Add: map[string]any{"other": "x"}}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("skipped version error = %v, want ErrInvalidVersion", err)
	}
	if err := s.Register(0, impl.Step{Add: map[string]any{"other": "x"}}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("zero version error = %v, want ErrInvalidVersion", err)
	}
	if err := s.Register(2, impl.Step{}); !errors.Is(err, impl.ErrEmptyStep) {
		t.Fatalf("empty step error = %v, want ErrEmptyStep", err)
	}
}

func TestRegisterAdvancesCurrentVersion(t *testing.T) {
	s := newStepper()
	if got := s.Current(); got != 1 {
		t.Fatalf("initial current = %d, want 1", got)
	}
	if err := s.Register(1, impl.Step{Add: map[string]any{"stamina": "full"}}); err != nil {
		t.Fatalf("register 1: %v", err)
	}
	if got := s.Current(); got != 2 {
		t.Fatalf("current after one step = %d, want 2", got)
	}
	if err := s.Register(2, impl.Step{Add: map[string]any{"season": "s1"}}); err != nil {
		t.Fatalf("register 2: %v", err)
	}
	if got := s.Current(); got != 3 {
		t.Fatalf("current after two steps = %d, want 3", got)
	}
}

func TestRegisterRejectsWideStep(t *testing.T) {
	s := newStepper()
	wide := impl.Step{
		Rename: map[string]string{"gold": "coins", "xp": "experience"},
		Add:    map[string]any{"stamina": "full", "season": "s1"},
		Drop:   []string{"energy"},
	}
	if err := s.Register(1, wide); !errors.Is(err, impl.ErrStepTooWide) {
		t.Fatalf("wide step error = %v, want ErrStepTooWide", err)
	}
}

func TestPlanRejectsUnknownVersion(t *testing.T) {
	s := stepperWithTwoSteps(t)
	if _, err := s.Plan(0); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("plan version 0 error = %v, want ErrUnknownVersion", err)
	}
	if _, err := s.Plan(4); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("plan future version error = %v, want ErrUnknownVersion", err)
	}
}

func TestPlanHandlesCurrentAndListsTargets(t *testing.T) {
	s := stepperWithTwoSteps(t)
	targets, err := s.Plan(1)
	if err != nil {
		t.Fatalf("Plan(1): %v", err)
	}
	if len(targets) != 2 || targets[0] != 2 || targets[1] != 3 {
		t.Fatalf("targets = %v, want [2 3]", targets)
	}
	targets, err = s.Plan(3)
	if err != nil {
		t.Fatalf("Plan(3): %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets from current = %v, want empty", targets)
	}
}

func TestMigrateAppliesChainInOrder(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := impl.Encode(1, map[string]any{"energy": "old"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	res, err := s.Migrate(raw)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if res.From != 1 || res.To != 3 {
		t.Fatalf("migration range = %d->%d, want 1->3", res.From, res.To)
	}
	if len(res.Steps) != 2 || res.Steps[0] != 2 || res.Steps[1] != 3 {
		t.Fatalf("applied steps = %v, want [2 3]", res.Steps)
	}
	if res.Doc["stamina"] != "full" || res.Doc["season"] != "s1" {
		t.Fatalf("migrated doc = %v, want stamina=full and season=s1", res.Doc)
	}
	if _, exists := res.Doc["energy"]; exists {
		t.Fatalf("dropped field energy still present in %v", res.Doc)
	}
	digest, err := impl.Checksum(res.Doc)
	if err != nil {
		t.Fatalf("Checksum: %v", err)
	}
	if res.Digest != digest {
		t.Fatalf("result digest = %q, want %q", res.Digest, digest)
	}
}

func TestMigrateRejectsChecksumMismatch(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := json.Marshal(impl.Envelope{
		Version:  1,
		Checksum: "deadbeef",
		Doc:      map[string]any{"energy": "old"},
	})
	if err != nil {
		t.Fatalf("marshal tampered payload: %v", err)
	}
	if _, err := s.Migrate(raw); !errors.Is(err, impl.ErrChecksum) {
		t.Fatalf("checksum mismatch error = %v, want ErrChecksum", err)
	}
}

func TestMigrateRejectsMalformedPayload(t *testing.T) {
	s := stepperWithTwoSteps(t)
	if _, err := s.Migrate([]byte("{not-json")); !errors.Is(err, impl.ErrMalformedSave) {
		t.Fatalf("malformed payload error = %v, want ErrMalformedSave", err)
	}
}

func TestMigrateRejectsFutureVersion(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := impl.Encode(99, map[string]any{"level": "future"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if _, err := s.Migrate(raw); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("future version error = %v, want ErrUnknownVersion", err)
	}
}

func TestMigrateAtCurrentVersionAppliesNothing(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := impl.Encode(3, map[string]any{"level": "three"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	res, err := s.Migrate(raw)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if res.From != 3 || res.To != 3 || len(res.Steps) != 0 {
		t.Fatalf("current migration = from %d to %d steps %v", res.From, res.To, res.Steps)
	}
	if res.Doc["level"] != "three" {
		t.Fatalf("doc = %v, want level=three", res.Doc)
	}
}

func TestDryRunReportsTargetWithoutMutatingPayload(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := impl.Encode(1, map[string]any{"energy": "old"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	before := string(raw)
	res, err := s.DryRun(raw)
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if res.To != 3 || len(res.Steps) != 2 {
		t.Fatalf("dry run = to %d steps %v, want to 3 with two steps", res.To, res.Steps)
	}
	if string(raw) != before {
		t.Fatalf("DryRun mutated the payload")
	}
	migrated, err := s.Migrate(raw)
	if err != nil {
		t.Fatalf("Migrate after DryRun: %v", err)
	}
	if migrated.Digest != res.Digest {
		t.Fatalf("dry run digest = %q, migrate digest = %q", res.Digest, migrated.Digest)
	}
}

func TestSetMaxJumpRejectsNonPositiveAndLongChain(t *testing.T) {
	s := stepperWithTwoSteps(t)
	if err := s.SetMaxJump(0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero jump error = %v, want ErrInvalidLimit", err)
	}
	if err := s.SetMaxJump(99); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("oversized jump error = %v, want ErrInvalidLimit", err)
	}
	if err := s.SetMaxJump(1); err != nil {
		t.Fatalf("SetMaxJump(1): %v", err)
	}
	raw, err := impl.Encode(1, map[string]any{"energy": "old"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if _, err := s.Migrate(raw); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("long chain error = %v, want ErrChainTooLong", err)
	}
}

func TestMigrateRejectsOversizedPayload(t *testing.T) {
	cfg := stepperConfig()
	cfg.MaxPayloadBytes = 64
	s := impl.NewSaveSchemaStepper(cfg)
	if err := s.Register(1, impl.Step{Add: map[string]any{"stamina": "full"}}); err != nil {
		t.Fatalf("register: %v", err)
	}
	raw, err := impl.Encode(1, map[string]any{"blob": strings.Repeat("x", 200)})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if _, err := s.Migrate(raw); !errors.Is(err, impl.ErrPayloadTooLarge) {
		t.Fatalf("oversized payload error = %v, want ErrPayloadTooLarge", err)
	}
}

func TestSnapshotRestoreKeepsSteps(t *testing.T) {
	s := stepperWithTwoSteps(t)
	raw, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	fresh := newStepper()
	if err := fresh.Restore(raw); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := fresh.Current(); got != 3 {
		t.Fatalf("restored current = %d, want 3", got)
	}
	targets, err := fresh.Plan(1)
	if err != nil {
		t.Fatalf("Plan after restore: %v", err)
	}
	if len(targets) != 2 || targets[0] != 2 || targets[1] != 3 {
		t.Fatalf("restored targets = %v, want [2 3]", targets)
	}
	payload, err := impl.Encode(1, map[string]any{"energy": "old"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	res, err := fresh.Migrate(payload)
	if err != nil {
		t.Fatalf("Migrate after restore: %v", err)
	}
	if res.To != 3 {
		t.Fatalf("restored migration target = %d, want 3", res.To)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	s := newStepper()
	if err := s.Restore([]byte("###not-a-snapshot###")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}
