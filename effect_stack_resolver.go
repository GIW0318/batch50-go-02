package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// 叠加语义。
const (
	MergeRefresh     = "refresh"
	MergeExtend      = "extend"
	MergeIndependent = "independent"
)

// 效果类别。
const (
	KindBuff   = "buff"
	KindDebuff = "debuff"
	KindDot    = "dot"
)

var (
	ErrInvalidAura   = errors.New("invalid aura")
	ErrAuraNotFound  = errors.New("aura not found")
	ErrUnitLimit     = errors.New("unit aura limit reached")
	ErrStackCap      = errors.New("stack cap reached")
	ErrLowerPriority = errors.New("lower priority aura rejected")
	ErrBadSnapshot   = errors.New("invalid effect snapshot")
)

type Stats struct {
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Haste   int `json:"haste"`
}

type EffectConfig struct {
	MaxAurasPerUnit   int `json:"max_auras_per_unit"`
	MaxStacksPerGroup int `json:"max_stacks_per_group"`
	MaxRemovePerTick  int `json:"max_remove_per_tick"`
}

type Aura struct {
	ID        string        `json:"id"`
	Unit      string        `json:"unit"`
	Group     string        `json:"group"`
	Source    string        `json:"source"`
	Kind      string        `json:"kind"`
	Priority  int           `json:"priority"`
	MaxStacks int           `json:"max_stacks"`
	Merge     string        `json:"merge"`
	Duration  time.Duration `json:"duration"`
	Snapshot  bool          `json:"snapshot"`
	Exclusive bool          `json:"exclusive"`
	Mods      Stats         `json:"mods"`
}

type Applied struct {
	Unit      string    `json:"unit"`
	AuraID    string    `json:"aura_id"`
	Group     string    `json:"group"`
	Source    string    `json:"source"`
	Stacks    int       `json:"stacks"`
	ExpiresAt time.Time `json:"expires_at"`
	Replaced  []string  `json:"replaced"`
}

type Expired struct {
	Unit   string    `json:"unit"`
	AuraID string    `json:"aura_id"`
	Group  string    `json:"group"`
	Source string    `json:"source"`
	Stacks int       `json:"stacks"`
	At     time.Time `json:"at"`
}

type effectEntry struct {
	aura      Aura
	stacks    int
	expiresAt time.Time
	seq       int64
	mods      Stats
}

type EffectStackResolver struct {
	mu      sync.Mutex
	cfg     EffectConfig
	now     time.Time
	seq     int64
	entries map[string]map[string]*effectEntry
	bases   map[string]Stats
}

func NewEffectStackResolver(cfg EffectConfig) *EffectStackResolver {
	return &EffectStackResolver{
		cfg:     cfg,
		entries: make(map[string]map[string]*effectEntry),
		bases:   make(map[string]Stats),
	}
}

func (r *EffectStackResolver) ensureInit() {
	if r.entries == nil {
		r.entries = make(map[string]map[string]*effectEntry)
	}
	if r.bases == nil {
		r.bases = make(map[string]Stats)
	}
}

func entryKey(aura Aura, seq int64) string {
	if aura.Merge == MergeIndependent {
		return fmt.Sprintf("i|%s|%s|%d", aura.ID, aura.Source, seq)
	}
	return "m|" + aura.ID + "|" + aura.Source
}

func validMerge(merge string) bool {
	switch merge {
	case MergeRefresh, MergeExtend, MergeIndependent:
		return true
	}
	return false
}

func (r *EffectStackResolver) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

func (r *EffectStackResolver) SetBase(unit string, base Stats) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInit()
	r.bases[unit] = base
}

func (r *EffectStackResolver) Apply(aura Aura) (Applied, error) {
	if strings.TrimSpace(aura.Unit) == "" ||
		strings.TrimSpace(aura.ID) == "" ||
		strings.TrimSpace(aura.Group) == "" ||
		strings.TrimSpace(aura.Source) == "" {
		return Applied{}, ErrInvalidAura
	}
	if !validMerge(aura.Merge) {
		return Applied{}, ErrInvalidAura
	}
	if aura.Duration <= 0 {
		return Applied{}, ErrInvalidAura
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInit()

	unitEntries := r.entries[aura.Unit]

	var target *effectEntry
	if aura.Merge != MergeIndependent {
		target = unitEntries[entryKey(aura, 0)]
	}

	groupExclusive := aura.Exclusive
	if !groupExclusive {
		for _, e := range unitEntries {
			if e.aura.Group == aura.Group && e.aura.Exclusive {
				groupExclusive = true
				break
			}
		}
	}

	var replacedKeys []string
	var replaced []*effectEntry
	if groupExclusive {
		type kv struct {
			key string
			e   *effectEntry
		}
		var others []kv
		for k, e := range unitEntries {
			if e.aura.Group != aura.Group || e == target {
				continue
			}
			others = append(others, kv{k, e})
		}
		sort.Slice(others, func(i, j int) bool { return others[i].e.seq < others[j].e.seq })
		for _, o := range others {
			if aura.Priority < o.e.aura.Priority {
				return Applied{}, ErrLowerPriority
			}
			replacedKeys = append(replacedKeys, o.key)
			replaced = append(replaced, o.e)
		}
	}

	replacedSet := make(map[string]bool, len(replacedKeys))
	for _, k := range replacedKeys {
		replacedSet[k] = true
	}

	unitCount := len(unitEntries) - len(replacedKeys)
	if target == nil {
		unitCount++
	}
	if r.cfg.MaxAurasPerUnit > 0 && unitCount > r.cfg.MaxAurasPerUnit {
		return Applied{}, ErrUnitLimit
	}

	groupStacks := 0
	for k, e := range unitEntries {
		if e.aura.Group != aura.Group || replacedSet[k] {
			continue
		}
		groupStacks += e.stacks
	}
	groupStacks++
	if r.cfg.MaxStacksPerGroup > 0 && groupStacks > r.cfg.MaxStacksPerGroup {
		return Applied{}, ErrStackCap
	}
	if aura.MaxStacks > 0 {
		current := 0
		if target != nil {
			current = target.stacks
		}
		if current+1 > aura.MaxStacks {
			return Applied{}, ErrStackCap
		}
	}

	for _, k := range replacedKeys {
		delete(unitEntries, k)
	}
	replacedIDs := make([]string, 0, len(replaced))
	for _, e := range replaced {
		replacedIDs = append(replacedIDs, e.aura.ID)
	}

	r.seq++
	if target != nil {
		target.stacks++
		switch aura.Merge {
		case MergeRefresh:
			target.expiresAt = r.now.Add(aura.Duration)
		case MergeExtend:
			target.expiresAt = target.expiresAt.Add(aura.Duration)
		}
		target.aura = aura
		if !aura.Snapshot {
			target.mods = aura.Mods
		}
		return Applied{
			Unit:      aura.Unit,
			AuraID:    aura.ID,
			Group:     aura.Group,
			Source:    aura.Source,
			Stacks:    target.stacks,
			ExpiresAt: target.expiresAt,
			Replaced:  replacedIDs,
		}, nil
	}

	if unitEntries == nil {
		unitEntries = make(map[string]*effectEntry)
		r.entries[aura.Unit] = unitEntries
	}
	entry := &effectEntry{
		aura:      aura,
		stacks:    1,
		expiresAt: r.now.Add(aura.Duration),
		seq:       r.seq,
		mods:      aura.Mods,
	}
	unitEntries[entryKey(aura, r.seq)] = entry
	return Applied{
		Unit:      aura.Unit,
		AuraID:    aura.ID,
		Group:     aura.Group,
		Source:    aura.Source,
		Stacks:    1,
		ExpiresAt: entry.expiresAt,
		Replaced:  replacedIDs,
	}, nil
}

func (r *EffectStackResolver) Remove(unit, auraID string) error {
	if strings.TrimSpace(unit) == "" {
		return ErrInvalidAura
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	unitEntries := r.entries[unit]
	foundKey := ""
	var found *effectEntry
	for k, e := range unitEntries {
		if e.aura.ID != auraID {
			continue
		}
		if found == nil || e.seq < found.seq {
			foundKey, found = k, e
		}
	}
	if found == nil {
		return ErrAuraNotFound
	}
	delete(unitEntries, foundKey)
	return nil
}

func (r *EffectStackResolver) Stacks(unit, group string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := 0
	for _, e := range r.entries[unit] {
		if e.aura.Group == group {
			total += e.stacks
		}
	}
	return total
}

func (r *EffectStackResolver) Active(unit string) []Aura {
	r.mu.Lock()
	defer r.mu.Unlock()
	entries := sortedEntries(r.entries[unit])
	out := make([]Aura, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.aura)
	}
	return out
}

func sortedEntries(unitEntries map[string]*effectEntry) []*effectEntry {
	out := make([]*effectEntry, 0, len(unitEntries))
	for _, e := range unitEntries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func (r *EffectStackResolver) ResolveStats(unit string) Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := r.bases[unit]
	for _, e := range r.entries[unit] {
		total.Attack += e.mods.Attack * e.stacks
		total.Defense += e.mods.Defense * e.stacks
		total.Haste += e.mods.Haste * e.stacks
	}
	return total
}

func (r *EffectStackResolver) Tick(now time.Time) []Expired {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now

	type candidate struct {
		unit string
		key  string
		e    *effectEntry
	}
	var expired []candidate
	for unit, unitEntries := range r.entries {
		for k, e := range unitEntries {
			if !e.expiresAt.After(now) {
				expired = append(expired, candidate{unit, k, e})
			}
		}
	}
	sort.Slice(expired, func(i, j int) bool {
		if !expired[i].e.expiresAt.Equal(expired[j].e.expiresAt) {
			return expired[i].e.expiresAt.Before(expired[j].e.expiresAt)
		}
		return expired[i].e.seq < expired[j].e.seq
	})

	limit := len(expired)
	if r.cfg.MaxRemovePerTick > 0 && limit > r.cfg.MaxRemovePerTick {
		limit = r.cfg.MaxRemovePerTick
	}
	out := make([]Expired, 0, limit)
	for _, c := range expired[:limit] {
		delete(r.entries[c.unit], c.key)
		out = append(out, Expired{
			Unit:   c.unit,
			AuraID: c.e.aura.ID,
			Group:  c.e.aura.Group,
			Source: c.e.aura.Source,
			Stacks: c.e.stacks,
			At:     now,
		})
	}
	return out
}

func (r *EffectStackResolver) Dispel(unit, kind string, n int) []Aura {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n <= 0 {
		return nil
	}
	limit := n
	if r.cfg.MaxRemovePerTick > 0 && limit > r.cfg.MaxRemovePerTick {
		limit = r.cfg.MaxRemovePerTick
	}

	type candidate struct {
		key string
		e   *effectEntry
	}
	var candidates []candidate
	for k, e := range r.entries[unit] {
		if e.aura.Kind == kind {
			candidates = append(candidates, candidate{k, e})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].e.aura.Priority != candidates[j].e.aura.Priority {
			return candidates[i].e.aura.Priority < candidates[j].e.aura.Priority
		}
		return candidates[i].e.seq < candidates[j].e.seq
	})

	var out []Aura
	for i, c := range candidates {
		if i >= limit {
			break
		}
		delete(r.entries[unit], c.key)
		out = append(out, c.e.aura)
	}
	return out
}

type snapshotEntry struct {
	Unit      string    `json:"unit"`
	Aura      Aura      `json:"aura"`
	Stacks    int       `json:"stacks"`
	ExpiresAt time.Time `json:"expires_at"`
	Seq       int64     `json:"seq"`
	Mods      Stats     `json:"mods"`
}

type snapshotState struct {
	Now     time.Time        `json:"now"`
	Seq     int64            `json:"seq"`
	Bases   map[string]Stats `json:"bases"`
	Entries []snapshotEntry  `json:"entries"`
}

func (r *EffectStackResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInit()

	state := snapshotState{
		Now:   r.now,
		Seq:   r.seq,
		Bases: make(map[string]Stats, len(r.bases)),
	}
	for unit, base := range r.bases {
		state.Bases[unit] = base
	}
	for unit, unitEntries := range r.entries {
		for _, e := range sortedEntries(unitEntries) {
			state.Entries = append(state.Entries, snapshotEntry{
				Unit:      unit,
				Aura:      e.aura,
				Stacks:    e.stacks,
				ExpiresAt: e.expiresAt,
				Seq:       e.seq,
				Mods:      e.mods,
			})
		}
	}
	return json.Marshal(state)
}

func (r *EffectStackResolver) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}

	entries := make(map[string]map[string]*effectEntry, len(state.Entries))
	for _, se := range state.Entries {
		if strings.TrimSpace(se.Unit) == "" ||
			strings.TrimSpace(se.Aura.ID) == "" ||
			strings.TrimSpace(se.Aura.Group) == "" ||
			strings.TrimSpace(se.Aura.Source) == "" ||
			!validMerge(se.Aura.Merge) ||
			se.Stacks <= 0 {
			return ErrBadSnapshot
		}
		unitEntries := entries[se.Unit]
		if unitEntries == nil {
			unitEntries = make(map[string]*effectEntry)
			entries[se.Unit] = unitEntries
		}
		key := entryKey(se.Aura, se.Seq)
		if _, dup := unitEntries[key]; dup {
			return ErrBadSnapshot
		}
		unitEntries[key] = &effectEntry{
			aura:      se.Aura,
			stacks:    se.Stacks,
			expiresAt: se.ExpiresAt,
			seq:       se.Seq,
			mods:      se.Mods,
		}
	}
	bases := make(map[string]Stats, len(state.Bases))
	for unit, base := range state.Bases {
		bases[unit] = base
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = state.Now
	r.seq = state.Seq
	r.entries = entries
	r.bases = bases
	return nil
}
