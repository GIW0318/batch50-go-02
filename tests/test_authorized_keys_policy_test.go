package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-sys-01"
)

const (
	sampleMaterial = "AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyMaterial"
	secondMaterial = "AAAAB3NzaC1yc2EAAAADAQABAAABgQExampleSecondKey"
	forcedCommand  = "/usr/local/bin/backup --full"
	sampleLine     = `from="10.0.0.0/24",command="/usr/local/bin/backup --full",no-pty ssh-ed25519 ` + sampleMaterial + ` ops@host`
	secondLine     = `from="192.168.5.0/24" ssh-rsa ` + secondMaterial + ` sync@host`
)

func newPolicy() *impl.AuthorizedKeysPolicy {
	return impl.NewAuthorizedKeysPolicy(impl.PolicyConfig{
		MaxEntries:    4,
		MaxOptions:    6,
		MaxCommandLen: 128,
	})
}

func mustParse(t *testing.T, p *impl.AuthorizedKeysPolicy, line string) impl.KeyEntry {
	t.Helper()
	entry, err := p.ParseLine(line)
	if err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return entry
}

func compiled(t *testing.T, entries ...impl.KeyEntry) *impl.AuthorizedKeysPolicy {
	t.Helper()
	p := newPolicy()
	if _, err := p.Compile(entries); err != nil {
		t.Fatalf("compile: %v", err)
	}
	return p
}

func TestParseLineExtractsKeyAndOptions(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if entry.KeyType != "ssh-ed25519" {
		t.Fatalf("want key type ssh-ed25519, got %q", entry.KeyType)
	}
	if entry.KeyMaterial != sampleMaterial {
		t.Fatalf("want material %q, got %q", sampleMaterial, entry.KeyMaterial)
	}
	sum := sha256.Sum256([]byte(sampleMaterial))
	if want := hex.EncodeToString(sum[:]); entry.Fingerprint != want {
		t.Fatalf("want fingerprint %s, got %s", want, entry.Fingerprint)
	}
	if len(entry.Options) != 3 {
		t.Fatalf("want 3 options, got %d: %v", len(entry.Options), entry.Options)
	}
	if entry.Options[0] != `from="10.0.0.0/24"` {
		t.Fatalf("unexpected first option %q", entry.Options[0])
	}
	if entry.Options[1] != `command="/usr/local/bin/backup --full"` {
		t.Fatalf("unexpected second option %q", entry.Options[1])
	}
	if entry.Options[2] != "no-pty" {
		t.Fatalf("unexpected third option %q", entry.Options[2])
	}
	if entry.Comment != "ops@host" {
		t.Fatalf("want comment ops@host, got %q", entry.Comment)
	}
}

func TestParseLineRejectsBlankLine(t *testing.T) {
	p := newPolicy()
	if _, err := p.ParseLine("   "); !errors.Is(err, impl.ErrEmptyLine) {
		t.Fatalf("want ErrEmptyLine, got %v", err)
	}
}

func TestParseLineRejectsMissingKeyMaterial(t *testing.T) {
	p := newPolicy()
	if _, err := p.ParseLine("no-pty"); !errors.Is(err, impl.ErrMalformedEntry) {
		t.Fatalf("want ErrMalformedEntry, got %v", err)
	}
}

func TestCompileIndexesBothEntries(t *testing.T) {
	p := newPolicy()
	first := mustParse(t, p, sampleLine)
	second := mustParse(t, p, secondLine)
	pol, err := p.Compile([]impl.KeyEntry{first, second})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(pol.Entries) != 2 {
		t.Fatalf("want 2 policy entries, got %d", len(pol.Entries))
	}
	if got := p.Count(); got != 2 {
		t.Fatalf("want count 2, got %d", got)
	}
	if got := len(p.Entries()); got != 2 {
		t.Fatalf("want 2 listed entries, got %d", got)
	}
}

func TestCompileRejectsDuplicateFingerprint(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry, entry}); !errors.Is(err, impl.ErrDuplicateKey) {
		t.Fatalf("want ErrDuplicateKey, got %v", err)
	}
}

func TestAuthorizeAllowsMatchingSource(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	decision, err := p.Authorize(entry.Fingerprint, "10.0.0.7", forcedCommand)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("want allowed, got denied: %+v", decision)
	}
}

func TestAuthorizeRejectsForeignSource(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if _, err := p.Authorize(entry.Fingerprint, "192.168.1.9", forcedCommand); !errors.Is(err, impl.ErrSourceDenied) {
		t.Fatalf("want ErrSourceDenied, got %v", err)
	}
}

func TestAuthorizeRejectsOtherCommand(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if _, err := p.Authorize(entry.Fingerprint, "10.0.0.7", "/bin/bash"); !errors.Is(err, impl.ErrCommandDenied) {
		t.Fatalf("want ErrCommandDenied, got %v", err)
	}
}

func TestAuthorizeReturnsForcedCommand(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	decision, err := p.Authorize(entry.Fingerprint, "10.0.0.7", forcedCommand)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if decision.Command != forcedCommand {
		t.Fatalf("want forced command %q, got %q", forcedCommand, decision.Command)
	}
}

func TestAuthorizeRejectsUnknownFingerprint(t *testing.T) {
	base := newPolicy()
	p := compiled(t, mustParse(t, base, sampleLine))
	if _, err := p.Authorize("deadbeef", "10.0.0.7", forcedCommand); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestOptionsForReturnsEffectiveCapabilities(t *testing.T) {
	p := newPolicy()
	entry := mustParse(t, p, sampleLine)
	if _, err := p.Compile([]impl.KeyEntry{entry}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	opts, err := p.OptionsFor(entry.Fingerprint)
	if err != nil {
		t.Fatalf("options: %v", err)
	}
	if !opts.NoPTY {
		t.Fatalf("want NoPTY true")
	}
	if opts.Command != forcedCommand {
		t.Fatalf("want command %q, got %q", forcedCommand, opts.Command)
	}
	if len(opts.From) != 1 || opts.From[0] != "10.0.0.0/24" {
		t.Fatalf("unexpected from list: %v", opts.From)
	}
}

func TestRevokeRemovesOnlyTargetKey(t *testing.T) {
	p := newPolicy()
	first := mustParse(t, p, sampleLine)
	second := mustParse(t, p, secondLine)
	if _, err := p.Compile([]impl.KeyEntry{first, second}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.Revoke(first.Fingerprint); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if got := p.Count(); got != 1 {
		t.Fatalf("want count 1 after revoke, got %d", got)
	}
	if _, err := p.Authorize(first.Fingerprint, "10.0.0.7", forcedCommand); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey after revoke, got %v", err)
	}
}

func TestReloadReplacesWholePolicy(t *testing.T) {
	p := newPolicy()
	first := mustParse(t, p, sampleLine)
	second := mustParse(t, p, secondLine)
	if err := p.Reload([]impl.KeyEntry{first}); err != nil {
		t.Fatalf("reload first: %v", err)
	}
	if got := p.Count(); got != 1 {
		t.Fatalf("want count 1, got %d", got)
	}
	if err := p.Reload([]impl.KeyEntry{second}); err != nil {
		t.Fatalf("reload second: %v", err)
	}
	if _, err := p.Authorize(first.Fingerprint, "10.0.0.7", forcedCommand); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want old key gone, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := newPolicy()
	first := mustParse(t, p, sampleLine)
	second := mustParse(t, p, secondLine)
	if _, err := p.Compile([]impl.KeyEntry{first, second}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newPolicy()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Count(); got != 2 {
		t.Fatalf("want restored count 2, got %d", got)
	}
	if _, err := restored.Authorize(second.Fingerprint, "192.168.5.9", ""); err != nil {
		t.Fatalf("authorize after restore: %v", err)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	base := newPolicy()
	p := compiled(t, mustParse(t, base, sampleLine))
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if got := p.Count(); got != 1 {
		t.Fatalf("want current policy preserved with count 1, got %d", got)
	}
}
