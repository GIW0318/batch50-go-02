package task

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"sync"
)

var (
	ErrBlankMemberName = errors.New("member name is required")
	ErrUnknownType     = errors.New("unknown member type")
	ErrInvalidCount    = errors.New("array count out of range")
	ErrDuplicateMember = errors.New("member already declared in this stage")
	ErrUnknownMember   = errors.New("member not declared")
	ErrStageConflict   = errors.New("member declared with a different shape")
	ErrInvalidStage    = errors.New("unknown shader stage")
	ErrInvalidGroup    = errors.New("binding group must not be negative")
	ErrBufferFull      = errors.New("buffer size limit exceeded")
	ErrTypeMismatch    = errors.New("value does not match member type")
	ErrBadSnapshot     = errors.New("invalid snapshot payload")
)

type Member struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Count  int      `json:"count"`
	Offset int      `json:"offset"`
	Size   int      `json:"size"`
	Stages []string `json:"stages"`
}

type PackerConfig struct {
	MaxSize int
	Stage   string
	Group   int
}

type memberTypeInfo struct {
	align      int
	stride     int
	scalarSize int
	components int
}

var memberTypes = map[string]memberTypeInfo{
	"float": {align: 4, stride: 4, scalarSize: 4, components: 1},
	"int":   {align: 4, stride: 4, scalarSize: 4, components: 1},
	"vec2":  {align: 8, stride: 8, scalarSize: 8, components: 2},
	"vec3":  {align: 16, stride: 16, scalarSize: 12, components: 3},
	"vec4":  {align: 16, stride: 16, scalarSize: 16, components: 4},
	"mat3":  {align: 16, stride: 48, scalarSize: 48, components: 9},
	"mat4":  {align: 16, stride: 64, scalarSize: 64, components: 16},
}

type UniformBufferPacker struct {
	mu      sync.RWMutex
	cfg     PackerConfig
	stage   string
	group   int
	members []Member
	byName  map[string]int
	layout  int
	missing map[string]bool
}

func NewUniformBufferPacker(cfg PackerConfig) *UniformBufferPacker {
	stage := cfg.Stage
	if !validStage(stage) {
		stage = "vertex"
	}
	group := cfg.Group
	if group < 0 {
		group = 0
	}
	maxSize := cfg.MaxSize
	if maxSize < 0 {
		maxSize = 0
	}
	return &UniformBufferPacker{
		cfg:     PackerConfig{MaxSize: maxSize, Stage: stage, Group: group},
		stage:   stage,
		group:   group,
		byName:  make(map[string]int),
		missing: make(map[string]bool),
	}
}

func validStage(stage string) bool {
	switch stage {
	case "vertex", "fragment", "compute":
		return true
	default:
		return false
	}
}

func alignUp(value, alignment int) (int, bool) {
	if value < 0 || alignment <= 0 {
		return 0, false
	}
	remainder := value % alignment
	if remainder == 0 {
		return value, true
	}
	increment := alignment - remainder
	if value > int(^uint(0)>>1)-increment {
		return 0, false
	}
	return value + increment, true
}

func roundUp16(value int) (int, bool) {
	if value == 0 {
		return 0, true
	}
	return alignUp(value, 16)
}

func memberSize(info memberTypeInfo, count int) int {
	return (count-1)*info.stride + info.scalarSize
}

func containsStage(stages []string, stage string) bool {
	for _, candidate := range stages {
		if candidate == stage {
			return true
		}
	}
	return false
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string(nil), values...)
}

func (p *UniformBufferPacker) Declare(name, typ string, count int) error {
	if strings.TrimSpace(name) == "" {
		return ErrBlankMemberName
	}
	info, ok := memberTypes[typ]
	if !ok {
		return ErrUnknownType
	}
	if count < 1 || count > 64 {
		return ErrInvalidCount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if index, exists := p.byName[name]; exists {
		current := &p.members[index]
		if current.Type != typ || current.Count != count {
			return ErrStageConflict
		}
		if containsStage(current.Stages, p.stage) {
			return ErrDuplicateMember
		}
		current.Stages = append(current.Stages, p.stage)
		return nil
	}

	offset, ok := alignUp(p.layout, info.align)
	if !ok {
		return ErrBufferFull
	}
	size := memberSize(info, count)
	end := offset + size
	if end < offset {
		return ErrBufferFull
	}
	total, ok := roundUp16(end)
	if !ok || total > p.cfg.MaxSize {
		return ErrBufferFull
	}

	p.members = append(p.members, Member{
		Name:   name,
		Type:   typ,
		Count:  count,
		Offset: offset,
		Size:   size,
		Stages: []string{p.stage},
	})
	p.byName[name] = len(p.members) - 1
	p.layout = end
	return nil
}

func (p *UniformBufferPacker) OffsetOf(name string) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	index, ok := p.byName[name]
	if !ok {
		return 0, ErrUnknownMember
	}
	return p.members[index].Offset, nil
}

func (p *UniformBufferPacker) Size() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	size, _ := roundUp16(p.layout)
	return size
}

func (p *UniformBufferPacker) Pack(values map[string]any) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for name := range values {
		if _, ok := p.byName[name]; !ok {
			return nil, ErrUnknownMember
		}
	}

	size, _ := roundUp16(p.layout)
	data := make([]byte, size)
	missing := make(map[string]bool)
	for index := range p.members {
		member := &p.members[index]
		value, supplied := values[member.Name]
		if !supplied {
			missing[member.Name] = true
			continue
		}
		if err := encodeMember(data, member, value); err != nil {
			return nil, err
		}
	}
	p.missing = missing
	return data, nil
}

func encodeMember(data []byte, member *Member, value any) error {
	info := memberTypes[member.Type]
	switch member.Type {
	case "float":
		components, ok := floatComponents(value, info, member.Count)
		if !ok {
			return ErrTypeMismatch
		}
		for index, component := range components {
			binary.LittleEndian.PutUint32(data[member.Offset+index*4:], math.Float32bits(float32(component)))
		}
	case "int":
		components, ok := intComponents(value, member.Count)
		if !ok {
			return ErrTypeMismatch
		}
		for index, component := range components {
			binary.LittleEndian.PutUint32(data[member.Offset+index*4:], component)
		}
	case "vec2", "vec3", "vec4":
		components, ok := floatComponents(value, info, member.Count)
		if !ok {
			return ErrTypeMismatch
		}
		for element := 0; element < member.Count; element++ {
			base := member.Offset + element*info.stride
			for component := 0; component < info.components; component++ {
				valueIndex := element*info.components + component
				binary.LittleEndian.PutUint32(data[base+component*4:], math.Float32bits(float32(components[valueIndex])))
			}
		}
	case "mat3":
		components, ok := floatComponents(value, info, member.Count)
		if !ok {
			return ErrTypeMismatch
		}
		for element := 0; element < member.Count; element++ {
			base := member.Offset + element*info.stride
			for column := 0; column < 3; column++ {
				for row := 0; row < 3; row++ {
					valueIndex := element*9 + column*3 + row
					binary.LittleEndian.PutUint32(data[base+column*16+row*4:], math.Float32bits(float32(components[valueIndex])))
				}
			}
		}
	case "mat4":
		components, ok := floatComponents(value, info, member.Count)
		if !ok {
			return ErrTypeMismatch
		}
		for index, component := range components {
			binary.LittleEndian.PutUint32(data[member.Offset+index*4:], math.Float32bits(float32(component)))
		}
	default:
		return ErrUnknownType
	}
	return nil
}

func floatComponents(value any, info memberTypeInfo, count int) ([]float64, bool) {
	if count == 1 {
		switch info.components {
		case 1:
			component, ok := floatValue(value)
			if !ok {
				return nil, false
			}
			return []float64{component}, true
		case 2, 3, 4:
			return vectorValue(value, info.components)
		case 9, 16:
			return matrixValue(value, info.components)
		}
	}

	outer, ok := sequenceValue(value)
	if !ok {
		return nil, false
	}

	totalComponents := count * info.components
	if outer.Len() == totalComponents {
		flat := make([]float64, 0, totalComponents)
		valid := true
		for index := 0; index < outer.Len(); index++ {
			component, componentOK := floatValue(outer.Index(index).Interface())
			if !componentOK {
				valid = false
				break
			}
			flat = append(flat, component)
		}
		if valid {
			return flat, true
		}
	}

	if outer.Len() != count {
		return nil, false
	}
	flat := make([]float64, 0, totalComponents)
	for index := 0; index < count; index++ {
		element := outer.Index(index).Interface()
		switch info.components {
		case 1:
			component, ok := floatValue(element)
			if !ok {
				return nil, false
			}
			flat = append(flat, component)
		case 2, 3, 4:
			components, ok := vectorValue(element, info.components)
			if !ok {
				return nil, false
			}
			flat = append(flat, components...)
		case 9, 16:
			components, ok := matrixValue(element, info.components)
			if !ok {
				return nil, false
			}
			flat = append(flat, components...)
		default:
			return nil, false
		}
	}
	return flat, true
}

func intComponents(value any, count int) ([]uint32, bool) {
	if count == 1 {
		component, ok := intValue(value)
		if !ok {
			return nil, false
		}
		return []uint32{component}, true
	}
	outer, ok := sequenceValue(value)
	if !ok || outer.Len() != count {
		return nil, false
	}
	components := make([]uint32, count)
	for index := 0; index < count; index++ {
		component, ok := intValue(outer.Index(index).Interface())
		if !ok {
			return nil, false
		}
		components[index] = component
	}
	return components, true
}

func vectorValue(value any, components int) ([]float64, bool) {
	outer, ok := sequenceValue(value)
	if !ok || outer.Len() != components {
		return nil, false
	}
	result := make([]float64, components)
	for index := 0; index < components; index++ {
		component, ok := floatValue(outer.Index(index).Interface())
		if !ok {
			return nil, false
		}
		result[index] = component
	}
	return result, true
}

func matrixValue(value any, components int) ([]float64, bool) {
	outer, ok := sequenceValue(value)
	if !ok {
		return nil, false
	}
	if outer.Len() == components {
		result := make([]float64, components)
		for index := 0; index < components; index++ {
			component, ok := floatValue(outer.Index(index).Interface())
			if !ok {
				return nil, false
			}
			result[index] = component
		}
		return result, true
	}

	side := 4
	if components == 9 {
		side = 3
	}
	if outer.Len() != side {
		return nil, false
	}
	result := make([]float64, 0, components)
	for column := 0; column < side; column++ {
		row, ok := sequenceValue(outer.Index(column).Interface())
		if !ok || row.Len() != side {
			return nil, false
		}
		for index := 0; index < side; index++ {
			component, ok := floatValue(row.Index(index).Interface())
			if !ok {
				return nil, false
			}
			result = append(result, component)
		}
	}
	return result, true
}

func sequenceValue(value any) (reflect.Value, bool) {
	current := reflect.ValueOf(value)
	for current.IsValid() && current.Kind() == reflect.Interface {
		if current.IsNil() {
			return reflect.Value{}, false
		}
		current = current.Elem()
	}
	if !current.IsValid() || (current.Kind() != reflect.Array && current.Kind() != reflect.Slice) {
		return reflect.Value{}, false
	}
	return current, true
}

func floatValue(value any) (float64, bool) {
	current := reflect.ValueOf(value)
	for current.IsValid() && current.Kind() == reflect.Interface {
		if current.IsNil() {
			return 0, false
		}
		current = current.Elem()
	}
	if !current.IsValid() {
		return 0, false
	}
	switch current.Kind() {
	case reflect.Float32, reflect.Float64:
		return current.Float(), true
	default:
		return 0, false
	}
}

func intValue(value any) (uint32, bool) {
	current := reflect.ValueOf(value)
	for current.IsValid() && current.Kind() == reflect.Interface {
		if current.IsNil() {
			return 0, false
		}
		current = current.Elem()
	}
	if !current.IsValid() {
		return 0, false
	}
	const (
		minInt32  = int64(-1 << 31)
		maxInt32  = int64(1<<31 - 1)
		maxUint32 = uint64(1<<32 - 1)
	)
	switch current.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number := current.Int()
		if number < minInt32 || number > maxInt32 {
			return 0, false
		}
		return uint32(int32(number)), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		number := current.Uint()
		if number > maxUint32 {
			return 0, false
		}
		return uint32(number), true
	default:
		return 0, false
	}
}

func (p *UniformBufferPacker) SetStage(stage string) error {
	if !validStage(stage) {
		return ErrInvalidStage
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = stage
	return nil
}

func (p *UniformBufferPacker) Stage() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.stage
}

func (p *UniformBufferPacker) BindGroup(group int) error {
	if group < 0 {
		return ErrInvalidGroup
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.group = group
	return nil
}

func (p *UniformBufferPacker) Group() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.group
}

func (p *UniformBufferPacker) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = "vertex"
	p.group = 0
	p.members = nil
	p.byName = make(map[string]int)
	p.layout = 0
	p.missing = make(map[string]bool)
	return nil
}

func (p *UniformBufferPacker) Members() []Member {
	p.mu.RLock()
	defer p.mu.RUnlock()
	result := make([]Member, len(p.members))
	for index, member := range p.members {
		result[index] = member
		result[index].Stages = cloneStrings(member.Stages)
	}
	return result
}

func (p *UniformBufferPacker) MissingMembers() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	result := make([]string, 0, len(p.missing))
	for _, member := range p.members {
		if p.missing[member.Name] {
			result = append(result, member.Name)
		}
	}
	return result
}

type packerSnapshot struct {
	Version int      `json:"version"`
	Size    int      `json:"size"`
	Stage   string   `json:"stage"`
	Group   int      `json:"group"`
	Members []Member `json:"members"`
	Missing []string `json:"missing,omitempty"`
}

func (p *UniformBufferPacker) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	members := make([]Member, len(p.members))
	for index, member := range p.members {
		members[index] = member
		members[index].Stages = cloneStrings(member.Stages)
	}
	missing := make([]string, 0, len(p.missing))
	for _, member := range p.members {
		if p.missing[member.Name] {
			missing = append(missing, member.Name)
		}
	}
	size, _ := roundUp16(p.layout)
	payload, err := json.Marshal(packerSnapshot{
		Version: 1,
		Size:    size,
		Stage:   p.stage,
		Group:   p.group,
		Members: members,
		Missing: missing,
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func (p *UniformBufferPacker) Restore(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot packerSnapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}

	p.mu.RLock()
	maxSize := p.cfg.MaxSize
	p.mu.RUnlock()

	members, byName, layout, _, missing, err := validateSnapshot(snapshot, maxSize)
	if err != nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = snapshot.Stage
	p.group = snapshot.Group
	p.members = members
	p.byName = byName
	p.layout = layout
	p.missing = missing
	return nil
}

func validateSnapshot(snapshot packerSnapshot, maxSize int) ([]Member, map[string]int, int, int, map[string]bool, error) {
	if snapshot.Version != 1 || !validStage(snapshot.Stage) || snapshot.Group < 0 {
		return nil, nil, 0, 0, nil, ErrBadSnapshot
	}
	members := make([]Member, 0, len(snapshot.Members))
	byName := make(map[string]int, len(snapshot.Members))
	layout := 0
	for index, saved := range snapshot.Members {
		if strings.TrimSpace(saved.Name) == "" {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		if _, exists := byName[saved.Name]; exists {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		info, ok := memberTypes[saved.Type]
		if !ok || saved.Count < 1 || saved.Count > 64 {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		if len(saved.Stages) == 0 {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		seenStages := make(map[string]bool, len(saved.Stages))
		for _, stage := range saved.Stages {
			if !validStage(stage) || seenStages[stage] {
				return nil, nil, 0, 0, nil, ErrBadSnapshot
			}
			seenStages[stage] = true
		}
		offset, ok := alignUp(layout, info.align)
		if !ok {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		size := memberSize(info, saved.Count)
		end := offset + size
		total, ok := roundUp16(end)
		if end < offset || !ok || total > maxSize {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		if saved.Offset != offset || saved.Size != size {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		member := saved
		member.Stages = cloneStrings(saved.Stages)
		members = append(members, member)
		byName[member.Name] = index
		layout = end
	}

	size, ok := roundUp16(layout)
	if !ok || snapshot.Size != size || size > maxSize {
		return nil, nil, 0, 0, nil, ErrBadSnapshot
	}
	missing := make(map[string]bool, len(snapshot.Missing))
	for _, name := range snapshot.Missing {
		if _, ok := byName[name]; !ok || missing[name] {
			return nil, nil, 0, 0, nil, ErrBadSnapshot
		}
		missing[name] = true
	}
	return members, byName, layout, size, missing, nil
}
