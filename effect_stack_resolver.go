package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	return &EffectStackResolver{cfg: cfg}
}

func (r *EffectStackResolver) SetNow(now time.Time) {
	r.now = now
}

func (r *EffectStackResolver) SetBase(unit string, base Stats) {
}

func (r *EffectStackResolver) Apply(aura Aura) (Applied, error) {
	return Applied{}, errNotImplemented
}

func (r *EffectStackResolver) Remove(unit, auraID string) error {
	return errNotImplemented
}

func (r *EffectStackResolver) Stacks(unit, group string) int {
	return 0
}

func (r *EffectStackResolver) Active(unit string) []Aura {
	return nil
}

func (r *EffectStackResolver) ResolveStats(unit string) Stats {
	return Stats{}
}

func (r *EffectStackResolver) Tick(now time.Time) []Expired {
	return nil
}

func (r *EffectStackResolver) Dispel(unit, kind string, n int) []Aura {
	return nil
}

func (r *EffectStackResolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *EffectStackResolver) Restore(data []byte) error {
	return errNotImplemented
}
