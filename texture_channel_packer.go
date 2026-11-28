package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrEmptyID         = errors.New("identifier is required")
	ErrDuplicateTarget = errors.New("target already registered")
	ErrDuplicateSource = errors.New("source already registered")
	ErrTargetLimit     = errors.New("target count exceeds the limit")
	ErrSourceLimit     = errors.New("source count exceeds the limit")
	ErrUnknownTarget   = errors.New("target not found")
	ErrUnknownSource   = errors.New("source not found")
	ErrSlotUnavailable = errors.New("format has no such channel slot")
	ErrOverBudget      = errors.New("byte budget exceeded")
	ErrVersionConflict = errors.New("commit version conflict")
	ErrBadSnapshot     = errors.New("invalid snapshot payload")
)

// Channel names one destination slot of a packed texture.
type Channel int

const (
	ChR Channel = iota
	ChG
	ChB
	ChA
)

// PixelFormat is the destination texture format.
type PixelFormat int

const (
	FormatRGBA8 PixelFormat = iota
	FormatRGB565
	FormatRGBA4444
)

// TargetSpec describes one packed destination texture.
type TargetSpec struct {
	ID       string      `json:"id"`
	Format   PixelFormat `json:"format"`
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	MaxSlots int         `json:"max_slots"`
}

// SourceSpec describes one source texture feeding the packer.
type SourceSpec struct {
	ID            string    `json:"id"`
	Priority      int       `json:"priority"`
	BytesPerPixel int       `json:"bytes_per_pixel"`
	Channels      []Channel `json:"channels"`
	Opaque        bool      `json:"opaque"`
}

// SlotBinding is one destination slot filled from a source channel.
type SlotBinding struct {
	Slot          Channel `json:"slot"`
	Source        string  `json:"source"`
	SourceChannel Channel `json:"source_channel"`
}

// PackPlan is the planned channel layout of one target.
type PackPlan struct {
	Target      string        `json:"target"`
	Version     int           `json:"version"`
	Bindings    []SlotBinding `json:"bindings"`
	BudgetBytes int           `json:"budget_bytes"`
}

// ByteBudget reports the cost of the current plan of one target.
type ByteBudget struct {
	Bytes     int `json:"bytes"`
	Sources   int `json:"sources"`
	Slots     int `json:"slots"`
	Conflicts int `json:"conflicts"`
}

// PackerConfig carries the hard limits of the packer.
type PackerConfig struct {
	MaxTargets int
	MaxSources int
	MaxBytes   int
}

type targetState struct {
	spec      TargetSpec
	overrides map[Channel]string
	version   int
	active    []SlotBinding
}

// TextureChannelPacker merges source channels into packed textures.
type TextureChannelPacker struct {
	mu sync.RWMutex

	cfg PackerConfig

	targets     map[string]*targetState
	targetOrder []string
	sources     map[string]SourceSpec
	sourceOrder []string
}

// NewTextureChannelPacker validates the configuration and builds a packer.
func NewTextureChannelPacker(cfg PackerConfig) (*TextureChannelPacker, error) {
	return &TextureChannelPacker{
		cfg:     cfg,
		targets: make(map[string]*targetState),
		sources: make(map[string]SourceSpec),
	}, nil
}

// Register adds a destination texture.
func (p *TextureChannelPacker) Register(spec TargetSpec) error {
	if strings.TrimSpace(spec.ID) == "" {
		return ErrEmptyID
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.targets[spec.ID]; exists {
		return ErrDuplicateTarget
	}
	if p.cfg.MaxTargets >= 0 && len(p.targets) >= p.cfg.MaxTargets {
		return ErrTargetLimit
	}

	p.targets[spec.ID] = &targetState{
		spec:      spec,
		overrides: make(map[Channel]string),
	}
	p.targetOrder = append(p.targetOrder, spec.ID)
	return nil
}

// AddSource adds a source texture.
func (p *TextureChannelPacker) AddSource(spec SourceSpec) error {
	if strings.TrimSpace(spec.ID) == "" {
		return ErrEmptyID
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.sources[spec.ID]; exists {
		return ErrDuplicateSource
	}
	if p.cfg.MaxSources >= 0 && len(p.sources) >= p.cfg.MaxSources {
		return ErrSourceLimit
	}

	spec.Channels = cloneChannels(spec.Channels)
	p.sources[spec.ID] = spec
	p.sourceOrder = append(p.sourceOrder, spec.ID)
	return nil
}

// AddOverride pins one destination slot to a source channel.
func (p *TextureChannelPacker) AddOverride(targetID string, slot Channel, sourceID string) error {
	if strings.TrimSpace(targetID) == "" || strings.TrimSpace(sourceID) == "" {
		return ErrEmptyID
	}
	if !validChannel(slot) {
		return ErrSlotUnavailable
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	target, exists := p.targets[targetID]
	if !exists {
		return ErrUnknownTarget
	}
	target.overrides[slot] = sourceID
	return nil
}

// Plan computes the channel layout of one target.
func (p *TextureChannelPacker) Plan(targetID string) (PackPlan, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, exists := p.targets[targetID]
	if !exists {
		return PackPlan{}, ErrUnknownTarget
	}

	compiled := p.compileTargetLocked(target)
	budget := p.byteBudgetLocked(targetID, compiled)
	return PackPlan{
		Target:      targetID,
		Version:     target.version,
		Bindings:    cloneBindings(compiled.bindings),
		BudgetBytes: budget,
	}, nil
}

// Validate checks the planned layout of one target.
func (p *TextureChannelPacker) Validate(targetID string) error {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, exists := p.targets[targetID]
	if !exists {
		return ErrUnknownTarget
	}

	compiled := p.compileTargetLocked(target)
	if err := p.validateCompiledLocked(compiled); err != nil {
		return err
	}
	if p.batchBytesLocked() > p.cfg.MaxBytes {
		return ErrOverBudget
	}
	return nil
}

// Commit applies the plan of one target and returns the new version.
func (p *TextureChannelPacker) Commit(targetID string, expectedVersion int) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	target, exists := p.targets[targetID]
	if !exists {
		return 0, ErrUnknownTarget
	}
	if target.version != expectedVersion {
		return 0, ErrVersionConflict
	}

	compiled := make(map[string]*compiledPlan, len(p.targets))
	for _, id := range p.targetOrder {
		next := p.compileTargetLocked(p.targets[id])
		if err := p.validateCompiledLocked(next); err != nil {
			return 0, err
		}
		compiled[id] = next
	}
	if p.batchBytesLockedWith(compiled) > p.cfg.MaxBytes {
		return 0, ErrOverBudget
	}

	newVersion := target.version + 1
	target.version = newVersion
	target.active = cloneBindings(compiled[targetID].bindings)
	return newVersion, nil
}

// Budget reports the byte cost of the current plan of one target.
func (p *TextureChannelPacker) Budget(targetID string) (ByteBudget, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, exists := p.targets[targetID]
	if !exists {
		return ByteBudget{}, ErrUnknownTarget
	}

	compiled := p.compileTargetLocked(target)
	return ByteBudget{
		Bytes:     p.byteBudgetLocked(targetID, compiled),
		Sources:   compiled.sources,
		Slots:     len(compiled.bindings),
		Conflicts: compiled.conflicts,
	}, nil
}

// Swizzle returns the active slot bindings of one target.
func (p *TextureChannelPacker) Swizzle(targetID string) ([]SlotBinding, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, exists := p.targets[targetID]
	if !exists {
		return nil, ErrUnknownTarget
	}
	return cloneBindings(target.active), nil
}

// Version returns the active version of one target.
func (p *TextureChannelPacker) Version(targetID string) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, exists := p.targets[targetID]
	if !exists {
		return 0, ErrUnknownTarget
	}
	return target.version, nil
}

// Targets lists registered destinations in registration order.
func (p *TextureChannelPacker) Targets() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return cloneStrings(p.targetOrder)
}

// Sources lists registered sources in registration order.
func (p *TextureChannelPacker) Sources() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return cloneStrings(p.sourceOrder)
}

type snapshotOverride struct {
	Slot     Channel `json:"slot"`
	SourceID string  `json:"source_id"`
}

type snapshotTarget struct {
	Spec      TargetSpec         `json:"spec"`
	Overrides []snapshotOverride `json:"overrides,omitempty"`
	Version   int                `json:"version"`
	Active    []SlotBinding      `json:"active,omitempty"`
}

type packerSnapshot struct {
	FormatVersion int              `json:"format_version"`
	Config        PackerConfig     `json:"config"`
	Targets       []snapshotTarget `json:"targets"`
	Sources       []SourceSpec     `json:"sources"`
}

const snapshotFormatVersion = 1

// Snapshot serialises the current packer state.
func (p *TextureChannelPacker) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	out := packerSnapshot{
		FormatVersion: snapshotFormatVersion,
		Config:        p.cfg,
		Targets:       make([]snapshotTarget, 0, len(p.targetOrder)),
		Sources:       make([]SourceSpec, 0, len(p.sourceOrder)),
	}
	for _, id := range p.targetOrder {
		target := p.targets[id]
		entry := snapshotTarget{
			Spec:    target.spec,
			Version: target.version,
			Active:  cloneBindings(target.active),
		}
		slots := make([]Channel, 0, len(target.overrides))
		for slot := range target.overrides {
			slots = append(slots, slot)
		}
		sortChannels(slots)
		for _, slot := range slots {
			entry.Overrides = append(entry.Overrides, snapshotOverride{
				Slot:     slot,
				SourceID: target.overrides[slot],
			})
		}
		out.Targets = append(out.Targets, entry)
	}
	for _, id := range p.sourceOrder {
		spec := p.sources[id]
		spec.Channels = cloneChannels(spec.Channels)
		out.Sources = append(out.Sources, spec)
	}
	return json.Marshal(out)
}

// Restore replaces the current state with a serialised one.
func (p *TextureChannelPacker) Restore(data []byte) error {
	var in packerSnapshot
	if err := json.Unmarshal(data, &in); err != nil || in.FormatVersion != snapshotFormatVersion {
		return ErrBadSnapshot
	}
	if in.Config.MaxTargets >= 0 && len(in.Targets) > in.Config.MaxTargets {
		return ErrBadSnapshot
	}
	if in.Config.MaxSources >= 0 && len(in.Sources) > in.Config.MaxSources {
		return ErrBadSnapshot
	}

	sources := make(map[string]SourceSpec, len(in.Sources))
	sourceOrder := make([]string, 0, len(in.Sources))
	for _, raw := range in.Sources {
		if strings.TrimSpace(raw.ID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := sources[raw.ID]; exists {
			return ErrBadSnapshot
		}
		raw.Channels = cloneChannels(raw.Channels)
		sources[raw.ID] = raw
		sourceOrder = append(sourceOrder, raw.ID)
	}

	targets := make(map[string]*targetState, len(in.Targets))
	targetOrder := make([]string, 0, len(in.Targets))
	for _, raw := range in.Targets {
		if strings.TrimSpace(raw.Spec.ID) == "" || raw.Version < 0 {
			return ErrBadSnapshot
		}
		if _, exists := targets[raw.Spec.ID]; exists {
			return ErrBadSnapshot
		}
		target := &targetState{
			spec:      raw.Spec,
			overrides: make(map[Channel]string, len(raw.Overrides)),
		}
		for _, override := range raw.Overrides {
			if !validChannel(override.Slot) || strings.TrimSpace(override.SourceID) == "" {
				return ErrBadSnapshot
			}
			if _, exists := target.overrides[override.Slot]; exists {
				return ErrBadSnapshot
			}
			target.overrides[override.Slot] = override.SourceID
		}
		active := cloneBindings(raw.Active)
		sortBindings(active)
		for i := range active {
			if !validChannel(active[i].Slot) || strings.TrimSpace(active[i].Source) == "" || !validChannel(active[i].SourceChannel) {
				return ErrBadSnapshot
			}
			if i > 0 && active[i].Slot == active[i-1].Slot {
				return ErrBadSnapshot
			}
		}
		target.active = active
		target.version = raw.Version
		targets[raw.Spec.ID] = target
		targetOrder = append(targetOrder, raw.Spec.ID)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = in.Config
	p.targets = targets
	p.targetOrder = targetOrder
	p.sources = sources
	p.sourceOrder = sourceOrder
	return nil
}

type sourceChannelKey struct {
	source  string
	channel Channel
}

type compiledPlan struct {
	bindings    []SlotBinding
	sources     int
	conflicts   int
	unavailable bool
}

type orderedSource struct {
	spec  SourceSpec
	index int
}

func (p *TextureChannelPacker) compileTargetLocked(target *targetState) *compiledPlan {
	spec := target.spec
	bindings := make(map[Channel]SlotBinding)
	explicit := make(map[Channel]bool)
	unavailable := false

	overrideSlots := make([]Channel, 0, len(target.overrides))
	for slot := range target.overrides {
		overrideSlots = append(overrideSlots, slot)
	}
	sortChannels(overrideSlots)
	for _, slot := range overrideSlots {
		sourceID := target.overrides[slot]
		source, exists := p.sources[sourceID]
		if !slotAvailable(spec, slot) {
			if slot == ChA && exists && source.Opaque && !slotAvailable(spec, ChA) {
				continue
			}
			unavailable = true
		}
		explicit[slot] = true
		sourceChannel := slot
		if exists {
			sourceChannel = chooseSourceChannel(source, slot)
		}
		bindings[slot] = SlotBinding{
			Slot:          slot,
			Source:        sourceID,
			SourceChannel: sourceChannel,
		}
	}

	ordered := make([]orderedSource, 0, len(p.sourceOrder))
	for index, id := range p.sourceOrder {
		ordered = append(ordered, orderedSource{spec: p.sources[id], index: index})
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].spec.Priority != ordered[j].spec.Priority {
			return ordered[i].spec.Priority > ordered[j].spec.Priority
		}
		return ordered[i].index < ordered[j].index
	})
	rank := make(map[string]int, len(ordered))
	for index, item := range ordered {
		rank[item.spec.ID] = index
	}

	conflicts := 0
	for _, item := range ordered {
		source := item.spec
		hadConflict := false
		seenChannels := make(map[Channel]bool)
		for _, channel := range source.Channels {
			if seenChannels[channel] {
				continue
			}
			seenChannels[channel] = true

			if !validChannel(channel) {
				unavailable = true
				continue
			}
			if !slotAvailable(spec, channel) {
				if channel == ChA && source.Opaque && !slotAvailable(spec, ChA) {
					continue
				}
				unavailable = true
				continue
			}
			if existing, occupied := bindings[channel]; occupied {
				if explicit[channel] || existing.Source == source.ID {
					continue
				}
				if rank[existing.Source] < rank[source.ID] {
					hadConflict = true
				}
				continue
			}
			bindings[channel] = SlotBinding{
				Slot:          channel,
				Source:        source.ID,
				SourceChannel: channel,
			}
		}
		if hadConflict {
			conflicts++
		}
	}

	result := &compiledPlan{
		bindings:    make([]SlotBinding, 0, len(bindings)),
		conflicts:   conflicts,
		unavailable: unavailable,
	}
	for _, binding := range bindings {
		result.bindings = append(result.bindings, binding)
	}
	sortBindings(result.bindings)

	sourceIDs := make(map[string]struct{})
	for _, binding := range result.bindings {
		sourceIDs[binding.Source] = struct{}{}
	}
	result.sources = len(sourceIDs)
	return result
}

func (p *TextureChannelPacker) validateCompiledLocked(plan *compiledPlan) error {
	if plan.unavailable {
		return ErrSlotUnavailable
	}
	for _, binding := range plan.bindings {
		if _, exists := p.sources[binding.Source]; !exists {
			return ErrUnknownSource
		}
	}
	return nil
}

func (p *TextureChannelPacker) byteBudgetLocked(targetID string, own *compiledPlan) int {
	seen := make(map[sourceChannelKey]struct{})
	total := 0
	for _, id := range p.targetOrder {
		var current *compiledPlan
		if id == targetID {
			current = own
		} else {
			current = p.compileTargetLocked(p.targets[id])
		}
		target := p.targets[id]
		for _, binding := range current.bindings {
			source, exists := p.sources[binding.Source]
			if !exists {
				continue
			}
			key := sourceChannelKey{source: binding.Source, channel: binding.SourceChannel}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			if id == targetID {
				total += bindingBytes(target.spec, source, binding)
			}
		}
		if id == targetID {
			break
		}
	}
	return total
}

func (p *TextureChannelPacker) batchBytesLocked() int {
	compiled := make(map[string]*compiledPlan, len(p.targets))
	for _, id := range p.targetOrder {
		compiled[id] = p.compileTargetLocked(p.targets[id])
	}
	return p.batchBytesLockedWith(compiled)
}

func (p *TextureChannelPacker) batchBytesLockedWith(compiled map[string]*compiledPlan) int {
	seen := make(map[sourceChannelKey]struct{})
	total := 0
	for _, id := range p.targetOrder {
		plan := compiled[id]
		target := p.targets[id]
		for _, binding := range plan.bindings {
			source, exists := p.sources[binding.Source]
			if !exists {
				continue
			}
			key := sourceChannelKey{source: binding.Source, channel: binding.SourceChannel}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			total += bindingBytes(target.spec, source, binding)
		}
	}
	return total
}

func bindingBytes(target TargetSpec, source SourceSpec, binding SlotBinding) int {
	pixels := target.Width * target.Height
	if pixels <= 0 || source.BytesPerPixel <= 0 {
		return 0
	}
	base := pixels * source.BytesPerPixel
	if target.Format == FormatRGB565 && binding.Slot == ChG {
		const lostBits = 8 - 6
		base += ceilDiv(pixels*source.BytesPerPixel*lostBits, 8)
	}
	return base
}

func ceilDiv(value, divisor int) int {
	if value <= 0 {
		return 0
	}
	return (value + divisor - 1) / divisor
}

func formatSlotCount(format PixelFormat) int {
	switch format {
	case FormatRGBA8, FormatRGBA4444:
		return 4
	case FormatRGB565:
		return 3
	default:
		return 0
	}
}

func targetSlotCount(spec TargetSpec) int {
	count := formatSlotCount(spec.Format)
	if spec.MaxSlots > 0 && spec.MaxSlots < count {
		return spec.MaxSlots
	}
	return count
}

func slotAvailable(spec TargetSpec, slot Channel) bool {
	return validChannel(slot) && int(slot) < targetSlotCount(spec)
}

func validChannel(channel Channel) bool {
	return channel >= ChR && channel <= ChA
}

func chooseSourceChannel(source SourceSpec, slot Channel) Channel {
	for _, channel := range source.Channels {
		if channel == slot {
			return slot
		}
	}
	if len(source.Channels) > 0 && validChannel(source.Channels[0]) {
		return source.Channels[0]
	}
	return slot
}

func sortChannels(channels []Channel) {
	sort.Slice(channels, func(i, j int) bool { return channels[i] < channels[j] })
}

func sortBindings(bindings []SlotBinding) {
	sort.SliceStable(bindings, func(i, j int) bool {
		return bindings[i].Slot < bindings[j].Slot
	})
}

func cloneChannels(channels []Channel) []Channel {
	if channels == nil {
		return nil
	}
	return append([]Channel(nil), channels...)
}

func cloneBindings(bindings []SlotBinding) []SlotBinding {
	if bindings == nil {
		return nil
	}
	return append([]SlotBinding(nil), bindings...)
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}
