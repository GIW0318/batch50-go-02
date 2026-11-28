package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

const (
	maxFields  = 512
	maxChanged = 256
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

type field struct {
	spec    FieldSpec
	value   string
	filled  bool
	visible bool
}

type FormFillPlanner struct {
	mu      sync.Mutex
	fields  map[string]*field
	declSeq []string
	changed []string
}

func NewFormFillPlanner() *FormFillPlanner {
	return &FormFillPlanner{
		fields: make(map[string]*field),
	}
}

func (p *FormFillPlanner) Declare(spec FieldSpec) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return ErrInvalidField
	}
	deps := make([]string, len(spec.DependsOn))
	for i, dep := range spec.DependsOn {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			return ErrInvalidField
		}
		deps[i] = dep
	}
	if _, exists := p.fields[name]; exists {
		return ErrDuplicateField
	}
	if len(p.fields) >= maxFields {
		return ErrFieldLimit
	}
	spec.Name = name
	spec.DependsOn = deps
	p.fields[name] = &field{spec: spec}
	p.declSeq = append(p.declSeq, name)
	p.recomputeVisibilityLocked()
	return nil
}

func (p *FormFillPlanner) SetValue(name, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	f, ok := p.fields[name]
	if !ok {
		return ErrUnknownField
	}
	if !f.visible {
		return ErrFieldHidden
	}
	if f.spec.ReadOnly {
		return ErrReadOnlyField
	}
	p.applyValueLocked(f, value)
	return nil
}

// applyValueLocked writes a value that has passed visibility checks. It is
// idempotent for identical values and records each field at most once.
func (p *FormFillPlanner) applyValueLocked(f *field, value string) {
	if f.value == value && f.filled {
		return
	}
	changed := f.value != value
	f.value = value
	f.filled = true
	if changed {
		p.recordChangeLocked(f.spec.Name)
	}
	p.recomputeVisibilityLocked()
}

func (p *FormFillPlanner) recordChangeLocked(name string) {
	for _, n := range p.changed {
		if n == name {
			return
		}
	}
	p.changed = append(p.changed, name)
	if len(p.changed) > maxChanged {
		p.changed = p.changed[len(p.changed)-maxChanged:]
	}
}

func (p *FormFillPlanner) Fill(values map[string]string) (FillResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for name := range values {
		if _, ok := p.fields[name]; !ok {
			return FillResult{}, fmt.Errorf("%w: %s", ErrUnknownField, name)
		}
	}
	order, err := p.topoOrderLocked()
	if err != nil {
		return FillResult{}, err
	}
	result := FillResult{Values: make(map[string]string)}
	for _, name := range order {
		value, wanted := values[name]
		if !wanted {
			continue
		}
		f := p.fields[name]
		if !f.visible {
			result.Skipped = append(result.Skipped, name)
			continue
		}
		// Read-only fields are only writable through this batch backfill path;
		// direct SetValue writes are still rejected.
		p.applyValueLocked(f, value)
		result.Applied = append(result.Applied, name)
		result.Values[name] = value
	}
	return result, nil
}

func (p *FormFillPlanner) Order() ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.topoOrderLocked()
}

// topoOrderLocked returns all field names with dependencies first. Ties are
// broken by field name so the result is stable and map-iteration independent.
func (p *FormFillPlanner) topoOrderLocked() ([]string, error) {
	indegree := make(map[string]int, len(p.fields))
	dependents := make(map[string][]string, len(p.fields))
	for name, f := range p.fields {
		indegree[name] += 0
		for _, dep := range f.spec.DependsOn {
			if _, ok := p.fields[dep]; !ok {
				return nil, fmt.Errorf("%w: %s depends on %s", ErrUnknownDependency, name, dep)
			}
			indegree[name]++
			dependents[dep] = append(dependents[dep], name)
		}
	}

	ready := make([]string, 0, len(p.fields))
	for name, deg := range indegree {
		if deg == 0 {
			ready = append(ready, name)
		}
	}
	sort.Strings(ready)

	order := make([]string, 0, len(p.fields))
	for len(ready) > 0 {
		name := ready[0]
		ready = ready[1:]
		order = append(order, name)
		for _, next := range dependents[name] {
			indegree[next]--
			if indegree[next] == 0 {
				i := sort.SearchStrings(ready, next)
				ready = append(ready, "")
				copy(ready[i+1:], ready[i:])
				ready[i] = next
			}
		}
	}
	if len(order) == len(p.fields) {
		return order, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrDependencyCycle, strings.Join(findCycle(p.fields), " -> "))
}

// findCycle reports one minimal dependency cycle among the declared fields.
func findCycle(fields map[string]*field) []string {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int, len(fields))
	var stack []string
	var cycle []string

	var visit func(name string) bool
	visit = func(name string) bool {
		color[name] = gray
		stack = append(stack, name)
		deps := append([]string(nil), fields[name].spec.DependsOn...)
		sort.Strings(deps)
		for _, dep := range deps {
			if _, ok := fields[dep]; !ok {
				continue
			}
			switch color[dep] {
			case gray:
				for i, n := range stack {
					if n == dep {
						cycle = append([]string(nil), stack[i:]...)
						return true
					}
				}
			case white:
				if visit(dep) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[name] = black
		return false
	}

	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if color[name] == white && visit(name) {
			return cycle
		}
	}
	return nil
}

// recomputeVisibilityLocked resolves visibility in dependency order. Hidden
// fields keep their values; only the visible flag changes.
func (p *FormFillPlanner) recomputeVisibilityLocked() {
	order, err := p.topoOrderLocked()
	if err != nil {
		order = append([]string(nil), p.declSeq...)
	}
	for _, name := range order {
		f := p.fields[name]
		visible := true
		for _, dep := range f.spec.DependsOn {
			d, ok := p.fields[dep]
			if !ok || !d.visible || d.value == "" {
				visible = false
				break
			}
		}
		f.visible = visible
	}
}

func (p *FormFillPlanner) Visible() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	order, err := p.topoOrderLocked()
	if err != nil {
		return nil
	}
	visible := make([]string, 0, len(order))
	for _, name := range order {
		if p.fields[name].visible {
			visible = append(visible, name)
		}
	}
	return visible
}

func (p *FormFillPlanner) Validate() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	order, err := p.topoOrderLocked()
	if err != nil {
		return err
	}
	for _, name := range order {
		f := p.fields[name]
		// Hidden fields are exempt, and read-only fields are backfilled
		// through Fill so they bypass the required check as well.
		if f.visible && f.spec.Required && !f.spec.ReadOnly && f.value == "" {
			return fmt.Errorf("%w: %s", ErrRequiredMissing, name)
		}
	}
	return nil
}

func (p *FormFillPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, f := range p.fields {
		f.value = ""
		f.filled = false
	}
	p.changed = nil
	p.recomputeVisibilityLocked()
	return nil
}

func (p *FormFillPlanner) Value(name string) (FieldState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	f, ok := p.fields[name]
	if !ok {
		return FieldState{}, false
	}
	return FieldState{
		Name:     f.spec.Name,
		Value:    f.value,
		Visible:  f.visible,
		Required: f.spec.Required,
		ReadOnly: f.spec.ReadOnly,
		Filled:   f.filled,
	}, true
}

func (p *FormFillPlanner) Changed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.changed...)
}

func (p *FormFillPlanner) FieldCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.fields)
}

type snapshotField struct {
	Name      string   `json:"name"`
	DependsOn []string `json:"depends_on,omitempty"`
	ReadOnly  bool     `json:"read_only,omitempty"`
	Required  bool     `json:"required,omitempty"`
	Value     string   `json:"value,omitempty"`
	Filled    bool     `json:"filled,omitempty"`
}

type snapshot struct {
	Version int             `json:"version"`
	Fields  []snapshotField `json:"fields"`
	Changed []string        `json:"changed,omitempty"`
}

func (p *FormFillPlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	snap := snapshot{
		Version: 1,
		Fields:  make([]snapshotField, 0, len(p.declSeq)),
		Changed: append([]string(nil), p.changed...),
	}
	for _, name := range p.declSeq {
		f := p.fields[name]
		snap.Fields = append(snap.Fields, snapshotField{
			Name:      f.spec.Name,
			DependsOn: append([]string(nil), f.spec.DependsOn...),
			ReadOnly:  f.spec.ReadOnly,
			Required:  f.spec.Required,
			Value:     f.value,
			Filled:    f.filled,
		})
	}
	return json.Marshal(snap)
}

func (p *FormFillPlanner) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != 1 || len(snap.Fields) > maxFields {
		return ErrBadSnapshot
	}

	fields := make(map[string]*field, len(snap.Fields))
	declSeq := make([]string, 0, len(snap.Fields))
	for _, sf := range snap.Fields {
		name := strings.TrimSpace(sf.Name)
		if name == "" {
			return ErrBadSnapshot
		}
		if _, exists := fields[name]; exists {
			return ErrBadSnapshot
		}
		deps := make([]string, len(sf.DependsOn))
		for i, dep := range sf.DependsOn {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				return ErrBadSnapshot
			}
			deps[i] = dep
		}
		fields[name] = &field{
			spec: FieldSpec{
				Name:      name,
				DependsOn: deps,
				ReadOnly:  sf.ReadOnly,
				Required:  sf.Required,
			},
			value:  sf.Value,
			filled: sf.Filled,
		}
		declSeq = append(declSeq, name)
	}
	changed := append([]string(nil), snap.Changed...)
	if len(changed) > maxChanged {
		changed = changed[len(changed)-maxChanged:]
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.fields = fields
	p.declSeq = declSeq
	p.changed = changed
	p.recomputeVisibilityLocked()
	return nil
}
