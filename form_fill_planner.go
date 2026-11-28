package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidField      = errors.New("invalid field definition")
	ErrDuplicateField    = errors.New("field already declared")
	ErrFieldLimit        = errors.New("field limit reached")
	ErrUnknownDependency = errors.New("unknown field dependency")
	ErrUnknownField      = errors.New("field not found")
	ErrDependencyCycle   = errors.New("field dependency cycle")
	ErrFieldHidden       = errors.New("field is hidden")
	ErrReadOnlyField     = errors.New("field is read only")
	ErrRequiredMissing   = errors.New("required field is empty")
	ErrBadSnapshot       = errors.New("invalid form snapshot")
)

// FieldSpec declares one form field. Dependencies may point at fields that are
// declared later; order and cycles are resolved when the plan is computed.
type FieldSpec struct {
	Name      string
	DependsOn []string
	ReadOnly  bool
	Required  bool
}

// FieldState is the resolved state of one declared field.
type FieldState struct {
	Name     string
	Value    string
	Visible  bool
	Required bool
	ReadOnly bool
	Filled   bool
}

// FillResult reports what a batch fill changed.
type FillResult struct {
	Applied []string
	Skipped []string
	Values  map[string]string
}

type FormFillPlanner struct {
	mu sync.Mutex
}

func NewFormFillPlanner() *FormFillPlanner {
	return &FormFillPlanner{}
}

func (p *FormFillPlanner) Declare(spec FieldSpec) error {
	return errNotImplemented
}

func (p *FormFillPlanner) SetValue(name, value string) error {
	return errNotImplemented
}

func (p *FormFillPlanner) Fill(values map[string]string) (FillResult, error) {
	return FillResult{}, errNotImplemented
}

func (p *FormFillPlanner) Order() ([]string, error) {
	return nil, errNotImplemented
}

func (p *FormFillPlanner) Visible() []string {
	return nil
}

func (p *FormFillPlanner) Validate() error {
	return errNotImplemented
}

func (p *FormFillPlanner) Reset() error {
	return errNotImplemented
}

func (p *FormFillPlanner) Value(name string) (FieldState, bool) {
	return FieldState{}, false
}

func (p *FormFillPlanner) Changed() []string {
	return nil
}

func (p *FormFillPlanner) FieldCount() int {
	return 0
}

func (p *FormFillPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *FormFillPlanner) Restore(data []byte) error {
	return errNotImplemented
}
