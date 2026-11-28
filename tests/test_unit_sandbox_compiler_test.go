package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-safety-sys-05"
)

func newCompiler() *impl.UnitSandboxCompiler {
	return impl.NewUnitSandboxCompiler(impl.CompilerConfig{MaxUnits: 4, MaxDirectives: 8, MaxPaths: 4})
}

func d(key, value string) impl.Directive {
	return impl.Directive{Key: key, Value: value}
}

func mustLoad(t *testing.T, c *impl.UnitSandboxCompiler, name string, directives ...impl.Directive) {
	t.Helper()
	if err := c.LoadUnit(name, directives); err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
}

func mustCompile(t *testing.T, c *impl.UnitSandboxCompiler, name string) impl.Profile {
	t.Helper()
	profile, err := c.Compile(name)
	if err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	return profile
}

func TestLoadUnitRejectsEmptyName(t *testing.T) {
	c := newCompiler()
	if err := c.LoadUnit("", []impl.Directive{d("PrivateTmp", "true")}); !errors.Is(err, impl.ErrBadUnitName) {
		t.Fatalf("want ErrBadUnitName, got %v", err)
	}
}

func TestLoadUnitRejectsDuplicateUnit(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "true"))
	if err := c.LoadUnit("app", []impl.Directive{d("ProtectSystem", "strict")}); !errors.Is(err, impl.ErrDuplicateUnit) {
		t.Fatalf("want ErrDuplicateUnit, got %v", err)
	}
}

func TestLoadUnitRejectsEmptyDirectiveKey(t *testing.T) {
	c := newCompiler()
	if err := c.LoadUnit("app", []impl.Directive{{Key: "", Value: "strict"}}); !errors.Is(err, impl.ErrBadDirective) {
		t.Fatalf("want ErrBadDirective, got %v", err)
	}
}

func TestLoadUnitRejectsTooManyDirectives(t *testing.T) {
	c := impl.NewUnitSandboxCompiler(impl.CompilerConfig{MaxUnits: 4, MaxDirectives: 2, MaxPaths: 4})
	err := c.LoadUnit("app", []impl.Directive{
		d("PrivateTmp", "true"),
		d("ProtectSystem", "strict"),
		d("NoNewPrivileges", "yes"),
	})
	if !errors.Is(err, impl.ErrTooManyDirectives) {
		t.Fatalf("want ErrTooManyDirectives, got %v", err)
	}
}

func TestMergeRequiresLoadedUnit(t *testing.T) {
	c := newCompiler()
	if err := c.Merge([]impl.Directive{d("PrivateTmp", "true")}); !errors.Is(err, impl.ErrNoUnit) {
		t.Fatalf("want ErrNoUnit, got %v", err)
	}
}

func TestMergeTighteningOverrideWins(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "false"))
	if err := c.Merge([]impl.Directive{d("PrivateTmp", "true")}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	profile := mustCompile(t, c, "app")
	if got := profile.Settings["PrivateTmp"]; got != "true" {
		t.Fatalf("want PrivateTmp true, got %q", got)
	}
}

func TestCompileReturnsSettings(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("ProtectSystem", "strict"), d("NoNewPrivileges", "yes"))
	profile := mustCompile(t, c, "app")
	if profile.Name != "app" {
		t.Fatalf("want profile name app, got %q", profile.Name)
	}
	if len(profile.Settings) != 2 {
		t.Fatalf("want 2 settings, got %+v", profile.Settings)
	}
	if profile.Settings["ProtectSystem"] != "strict" {
		t.Fatalf("want ProtectSystem strict, got %q", profile.Settings["ProtectSystem"])
	}
	if profile.Settings["NoNewPrivileges"] != "yes" {
		t.Fatalf("want NoNewPrivileges yes, got %q", profile.Settings["NoNewPrivileges"])
	}
}

func TestCompileRejectsUnknownUnit(t *testing.T) {
	c := newCompiler()
	if _, err := c.Compile("nope"); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestExplainReportsOrigin(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("ProtectSystem", "strict"))
	origin, err := c.Explain("app", "ProtectSystem")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if origin.Directive != "ProtectSystem" {
		t.Fatalf("want directive ProtectSystem, got %q", origin.Directive)
	}
	if origin.Unit != "app" {
		t.Fatalf("want unit app, got %q", origin.Unit)
	}
	if origin.Value != "strict" {
		t.Fatalf("want value strict, got %q", origin.Value)
	}
}

func TestExplainRejectsUnknownDirective(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("ProtectSystem", "strict"))
	if _, err := c.Explain("app", "PrivateDevices"); !errors.Is(err, impl.ErrNoDirective) {
		t.Fatalf("want ErrNoDirective, got %v", err)
	}
}

func TestDiffReportsChangedValue(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "true"))
	baseline := impl.Profile{Name: "base", Settings: map[string]string{"PrivateTmp": "false"}}
	if err := c.SetBaseline(baseline); err != nil {
		t.Fatalf("set baseline: %v", err)
	}
	changes, err := c.Diff("app", baseline)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %+v", changes)
	}
	if changes[0].Directive != "PrivateTmp" {
		t.Fatalf("want directive PrivateTmp, got %q", changes[0].Directive)
	}
	if changes[0].From != "true" || changes[0].To != "false" {
		t.Fatalf("unexpected change direction: %+v", changes[0])
	}
}

func TestDiffReportsNoChangeForEqualProfiles(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "true"))
	baseline := impl.Profile{Name: "base", Settings: map[string]string{"PrivateTmp": "true"}}
	if err := c.SetBaseline(baseline); err != nil {
		t.Fatalf("set baseline: %v", err)
	}
	changes, err := c.Diff("app", baseline)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("want no change, got %+v", changes)
	}
}

func TestDropRemovesUnit(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "true"))
	if err := c.Drop("app"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if names := c.Units(); len(names) != 0 {
		t.Fatalf("want no units, got %v", names)
	}
	if _, err := c.Compile("app"); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit after drop, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "false"))
	if err := c.Merge([]impl.Directive{d("PrivateTmp", "true"), d("ProtectSystem", "strict")}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newCompiler()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	names := restored.Units()
	if len(names) != 1 || names[0] != "app" {
		t.Fatalf("unexpected restored units: %v", names)
	}
	profile := mustCompile(t, restored, "app")
	if profile.Settings["PrivateTmp"] != "true" || profile.Settings["ProtectSystem"] != "strict" {
		t.Fatalf("unexpected restored settings: %+v", profile.Settings)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	c := newCompiler()
	mustLoad(t, c, "app", d("PrivateTmp", "true"))
	if err := c.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("want ErrBadSnapshot, got %v", err)
	}
	if names := c.Units(); len(names) != 1 {
		t.Fatalf("want unit preserved, got %v", names)
	}
}
