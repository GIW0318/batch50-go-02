package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBadUnitName       = errors.New("bad unit name")
	ErrDuplicateUnit     = errors.New("duplicate unit")
	ErrTooManyUnits      = errors.New("too many units")
	ErrBadDirective      = errors.New("bad directive")
	ErrTooManyDirectives = errors.New("too many directives")
	ErrTooManyPaths      = errors.New("too many paths")
	ErrNoUnit            = errors.New("no unit loaded")
	ErrUnknownUnit       = errors.New("unknown unit")
	ErrNoDirective       = errors.New("no directive")
	ErrBadProfile        = errors.New("bad profile")
	ErrBadSnapshot       = errors.New("bad snapshot")
)

// CompilerConfig carries the hard limits of the unit registry.
type CompilerConfig struct {
	MaxUnits      int
	MaxDirectives int
	MaxPaths      int
}

// Directive is one sandbox setting from a unit or an override layer.
type Directive struct {
	Key   string
	Value string
}

// Profile is the compiled sandbox picture of one unit.
type Profile struct {
	Name           string
	Settings       map[string]string
	ReadOnlyPaths  []string
	ReadWritePaths []string
}

// Origin describes where an effective directive came from.
type Origin struct {
	Directive string
	Unit      string
	Value     string
}

// Change is one difference between two compiled profiles.
type Change struct {
	Directive string
	From      string
	To        string
}

// Warning records a directive that could not be applied.
type Warning struct {
	Directive string
	Reason    string
}

// UnitSandboxCompiler merges unit directives into sandbox profiles.
type UnitSandboxCompiler struct {
	cfg         CompilerConfig
	units       map[string][]Directive
	warnings    map[string][]Warning
	baseline    Profile
	hasBaseline bool
	current     string
	order       []string
}

func NewUnitSandboxCompiler(cfg CompilerConfig) *UnitSandboxCompiler {
	return &UnitSandboxCompiler{cfg: cfg}
}

func (c *UnitSandboxCompiler) LoadUnit(name string, directives []Directive) error {
	return errNotImplemented
}

func (c *UnitSandboxCompiler) Merge(overrides []Directive) error {
	return errNotImplemented
}

func (c *UnitSandboxCompiler) Compile(name string) (Profile, error) {
	return Profile{}, errNotImplemented
}

func (c *UnitSandboxCompiler) Explain(name, directive string) (Origin, error) {
	return Origin{}, errNotImplemented
}

func (c *UnitSandboxCompiler) SetBaseline(profile Profile) error {
	return errNotImplemented
}

func (c *UnitSandboxCompiler) Diff(name string, other Profile) ([]Change, error) {
	return nil, errNotImplemented
}

func (c *UnitSandboxCompiler) Warnings(name string) []Warning {
	return nil
}

func (c *UnitSandboxCompiler) Units() []string {
	return nil
}

func (c *UnitSandboxCompiler) Drop(name string) error {
	return errNotImplemented
}

func (c *UnitSandboxCompiler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (c *UnitSandboxCompiler) Restore(data []byte) error {
	return errNotImplemented
}
