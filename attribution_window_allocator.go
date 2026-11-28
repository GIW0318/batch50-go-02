package task

import (
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlankPolicy        = errors.New("policy name is required")
	ErrInvalidPolicy      = errors.New("invalid attribution policy")
	ErrPolicyExists       = errors.New("policy already defined")
	ErrUnknownPolicy      = errors.New("attribution policy not found")
	ErrBlankTouchID       = errors.New("touch id is required")
	ErrBlankChannel       = errors.New("channel is required")
	ErrDuplicateTouch     = errors.New("touch id already recorded")
	ErrTouchLimit         = errors.New("touch limit reached")
	ErrChannelLimit       = errors.New("channel limit reached")
	ErrBlankConversion    = errors.New("conversion id is required")
	ErrInvalidAmount      = errors.New("conversion amount must be positive")
	ErrConversionNotFound = errors.New("conversion not found")
	ErrNoTouches          = errors.New("no touch inside the lookback window")
	ErrAlreadyVoided      = errors.New("conversion already voided")
	ErrBlankReason        = errors.New("void reason is required")
	ErrInvalidLookback    = errors.New("lookback must be positive and within the limit")
	ErrInvalidEvent       = errors.New("event time is required")
	ErrBadRange           = errors.New("range start must be before range end")
	ErrBadSnapshot        = errors.New("invalid allocator snapshot")
)

const (
	ModelFirstTouch    = "first_touch"
	ModelLastTouch     = "last_touch"
	ModelLinear        = "linear"
	ModelPositionBased = "position_based"

	snapshotVersion = 1
)

// Amount is a monetary value in cents.
type Amount int64

func (a Amount) Cents() int64 { return int64(a) }

// Touch is one marketing touch point.
type Touch struct {
	ID      string    `json:"id"`
	Channel string    `json:"channel"`
	At      time.Time `json:"at"`
}

// Conversion is one conversion that should be attributed to earlier touches.
type Conversion struct {
	ID     string    `json:"id"`
	Amount Amount    `json:"amount"`
	At     time.Time `json:"at"`
	Policy string    `json:"policy"`
}

// Policy describes how a conversion amount is split across touches.
type Policy struct {
	Model        string `json:"model"`
	FirstWeight  int64  `json:"first_weight"`
	LastWeight   int64  `json:"last_weight"`
	MiddleWeight int64  `json:"middle_weight"`
}

// Part is the share of one channel inside an allocation.
type Part struct {
	Channel string `json:"channel"`
	Amount  Amount `json:"amount"`
	Weight  int64  `json:"weight"`
}

// Allocation is the attribution result of one conversion.
type Allocation struct {
	ConversionID string `json:"conversion_id"`
	Total        Amount `json:"total"`
	Parts        []Part `json:"parts"`
}

// Trace explains how one conversion was allocated.
type Trace struct {
	ConversionID string `json:"conversion_id"`
	Policy       string `json:"policy"`
	Parts        []Part `json:"parts"`
	Reason       string `json:"reason"`
}

// Limits caps touches, channels and the lookback window.
type Limits struct {
	MaxTouches  int
	MaxChannels int
	MaxLookback time.Duration
}

// AttributionWindowAllocator records touches, allocates conversion amounts to
// channels inside a lookback window and keeps allocations reversible.
type AttributionWindowAllocator struct {
	mu          sync.Mutex
	limits      Limits
	lookback    time.Duration
	policies    map[string]Policy
	touches     []Touch
	seen        map[string]bool
	channels    map[string]bool
	conversions map[string]Conversion
	allocs      map[string]Allocation
	voided      map[string]bool
	voidReasons map[string]string
}

func NewAttributionWindowAllocator(limits Limits) *AttributionWindowAllocator {
	a := &AttributionWindowAllocator{limits: limits, lookback: limits.MaxLookback}
	a.initLocked()
	return a
}

func (a *AttributionWindowAllocator) initLocked() {
	if a.policies == nil {
		a.policies = make(map[string]Policy)
	}
	if a.seen == nil {
		a.seen = make(map[string]bool)
	}
	if a.channels == nil {
		a.channels = make(map[string]bool)
	}
	if a.conversions == nil {
		a.conversions = make(map[string]Conversion)
	}
	if a.allocs == nil {
		a.allocs = make(map[string]Allocation)
	}
	if a.voided == nil {
		a.voided = make(map[string]bool)
	}
	if a.voidReasons == nil {
		a.voidReasons = make(map[string]string)
	}
}

func (a *AttributionWindowAllocator) DefinePolicy(name string, p Policy) error {
	if strings.TrimSpace(name) == "" {
		return ErrBlankPolicy
	}
	if !validModel(p.Model) {
		return ErrInvalidPolicy
	}
	if p.Model == ModelPositionBased && (p.FirstWeight <= 0 || p.MiddleWeight <= 0 || p.LastWeight <= 0) {
		return ErrInvalidPolicy
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()
	if _, exists := a.policies[name]; exists {
		return ErrPolicyExists
	}
	a.policies[name] = p
	return nil
}

func validModel(model string) bool {
	switch model {
	case ModelFirstTouch, ModelLastTouch, ModelLinear, ModelPositionBased:
		return true
	default:
		return false
	}
}

func (a *AttributionWindowAllocator) RecordTouch(t Touch) error {
	if strings.TrimSpace(t.ID) == "" {
		return ErrBlankTouchID
	}
	if strings.TrimSpace(t.Channel) == "" {
		return ErrBlankChannel
	}
	if t.At.IsZero() {
		return ErrInvalidEvent
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if a.seen[t.ID] {
		return ErrDuplicateTouch
	}
	newChannel := !a.channels[t.Channel]
	if newChannel && len(a.channels) >= a.limits.MaxChannels {
		return ErrChannelLimit
	}
	if len(a.touches) >= a.limits.MaxTouches {
		return ErrTouchLimit
	}

	a.touches = append(a.touches, t)
	a.seen[t.ID] = true
	a.channels[t.Channel] = true
	return nil
}

func (a *AttributionWindowAllocator) RecordConversion(c Conversion) (Allocation, error) {
	if strings.TrimSpace(c.ID) == "" {
		return Allocation{}, ErrBlankConversion
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if existing, ok := a.allocs[c.ID]; ok && !a.voided[c.ID] {
		return cloneAllocation(existing), nil
	}
	if c.Amount <= 0 {
		return Allocation{}, ErrInvalidAmount
	}
	if c.At.IsZero() {
		return Allocation{}, ErrInvalidEvent
	}
	policy, ok := a.policies[c.Policy]
	if !ok {
		return Allocation{}, ErrUnknownPolicy
	}

	lower := c.At.Add(-a.lookback)
	eligible := make([]Touch, 0, len(a.touches))
	for _, touch := range a.touches {
		if !touch.At.Before(lower) && touch.At.Before(c.At) {
			eligible = append(eligible, touch)
		}
	}
	if len(eligible) == 0 {
		return Allocation{}, ErrNoTouches
	}

	effective := dedupeSecondTouches(eligible)
	if len(effective) == 0 {
		return Allocation{}, ErrNoTouches
	}
	allocation := Allocation{
		ConversionID: c.ID,
		Total:        c.Amount,
		Parts:        allocateParts(c.Amount, effective, policy),
	}

	a.conversions[c.ID] = c
	a.allocs[c.ID] = allocation
	delete(a.voided, c.ID)
	delete(a.voidReasons, c.ID)
	return cloneAllocation(allocation), nil
}

func (a *AttributionWindowAllocator) Allocate(conversionID string) (Allocation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	allocation, ok := a.allocs[conversionID]
	if !ok {
		return Allocation{}, ErrConversionNotFound
	}
	return cloneAllocation(allocation), nil
}

func (a *AttributionWindowAllocator) Void(conversionID, reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if _, ok := a.allocs[conversionID]; !ok {
		return ErrConversionNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return ErrBlankReason
	}
	if a.voided[conversionID] {
		return ErrAlreadyVoided
	}
	a.voided[conversionID] = true
	a.voidReasons[conversionID] = reason
	return nil
}

func (a *AttributionWindowAllocator) Window(channel string, from, to time.Time) (Amount, error) {
	if !from.Before(to) {
		return 0, ErrBadRange
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	var total Amount
	for conversionID, allocation := range a.allocs {
		if a.voided[conversionID] {
			continue
		}
		conversion, ok := a.conversions[conversionID]
		if !ok || conversion.At.Before(from) || conversion.At.After(to) {
			continue
		}
		for _, part := range allocation.Parts {
			if part.Channel == channel {
				total += part.Amount
			}
		}
	}
	return total, nil
}

func (a *AttributionWindowAllocator) Explain(conversionID string) (Trace, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	allocation, ok := a.allocs[conversionID]
	if !ok {
		return Trace{}, ErrConversionNotFound
	}
	conversion, ok := a.conversions[conversionID]
	if !ok {
		return Trace{}, ErrConversionNotFound
	}
	reason := ""
	if a.voided[conversionID] {
		reason = a.voidReasons[conversionID]
	}
	return Trace{
		ConversionID: conversionID,
		Policy:       conversion.Policy,
		Parts:        cloneParts(allocation.Parts),
		Reason:       reason,
	}, nil
}

func (a *AttributionWindowAllocator) SetLookback(d time.Duration) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d <= 0 || d > a.limits.MaxLookback {
		return ErrInvalidLookback
	}
	a.lookback = d
	return nil
}

func (a *AttributionWindowAllocator) Channels() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	channels := make([]string, 0, len(a.channels))
	for channel := range a.channels {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	return channels
}

type snapshotState struct {
	Version     int                   `json:"version"`
	Limits      Limits                `json:"limits"`
	Lookback    time.Duration         `json:"lookback"`
	Policies    map[string]Policy     `json:"policies"`
	Touches     []Touch               `json:"touches"`
	Conversions map[string]Conversion `json:"conversions"`
	Allocations map[string]Allocation `json:"allocations"`
	Voided      map[string]bool       `json:"voided"`
	VoidReasons map[string]string     `json:"void_reasons,omitempty"`
}

func (a *AttributionWindowAllocator) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	state := snapshotState{
		Version:     snapshotVersion,
		Limits:      a.limits,
		Lookback:    a.lookback,
		Policies:    clonePolicies(a.policies),
		Touches:     append([]Touch(nil), a.touches...),
		Conversions: cloneConversions(a.conversions),
		Allocations: cloneAllocations(a.allocs),
		Voided:      cloneBoolMap(a.voided),
		VoidReasons: cloneStringMap(a.voidReasons),
	}
	return json.Marshal(state)
}

func (a *AttributionWindowAllocator) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil || state.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	policies := make(map[string]Policy, len(state.Policies))
	for name, policy := range state.Policies {
		if strings.TrimSpace(name) == "" || !validModel(policy.Model) {
			return ErrBadSnapshot
		}
		if policy.Model == ModelPositionBased && (policy.FirstWeight <= 0 || policy.MiddleWeight <= 0 || policy.LastWeight <= 0) {
			return ErrBadSnapshot
		}
		policies[name] = policy
	}
	if state.Limits.MaxLookback > 0 {
		if state.Lookback <= 0 || state.Lookback > state.Limits.MaxLookback {
			return ErrBadSnapshot
		}
	} else if state.Lookback != state.Limits.MaxLookback {
		return ErrBadSnapshot
	}

	touches := make([]Touch, 0, len(state.Touches))
	seen := make(map[string]bool, len(state.Touches))
	channels := make(map[string]bool)
	for _, touch := range state.Touches {
		if strings.TrimSpace(touch.ID) == "" || strings.TrimSpace(touch.Channel) == "" || touch.At.IsZero() || seen[touch.ID] {
			return ErrBadSnapshot
		}
		seen[touch.ID] = true
		channels[touch.Channel] = true
		touches = append(touches, touch)
	}
	if len(touches) > state.Limits.MaxTouches || len(channels) > state.Limits.MaxChannels {
		return ErrBadSnapshot
	}

	conversions := make(map[string]Conversion, len(state.Conversions))
	for id, conversion := range state.Conversions {
		if id != conversion.ID || strings.TrimSpace(conversion.ID) == "" || conversion.Amount <= 0 || conversion.At.IsZero() {
			return ErrBadSnapshot
		}
		if _, ok := policies[conversion.Policy]; !ok {
			return ErrBadSnapshot
		}
		conversions[id] = conversion
	}

	allocations := make(map[string]Allocation, len(state.Allocations))
	for id, allocation := range state.Allocations {
		if id != allocation.ConversionID || allocation.Total <= 0 || len(allocation.Parts) == 0 {
			return ErrBadSnapshot
		}
		if _, ok := conversions[id]; !ok {
			return ErrBadSnapshot
		}
		var sum Amount
		partChannels := make(map[string]bool, len(allocation.Parts))
		parts := make([]Part, len(allocation.Parts))
		for i, part := range allocation.Parts {
			if strings.TrimSpace(part.Channel) == "" || part.Weight <= 0 || partChannels[part.Channel] {
				return ErrBadSnapshot
			}
			partChannels[part.Channel] = true
			sum += part.Amount
			parts[i] = part
		}
		if sum != allocation.Total {
			return ErrBadSnapshot
		}
		allocation.Parts = parts
		allocations[id] = allocation
	}

	voided := make(map[string]bool, len(state.Voided))
	reasons := make(map[string]string, len(state.VoidReasons))
	for id, isVoided := range state.Voided {
		if !isVoided {
			continue
		}
		if _, ok := allocations[id]; !ok {
			return ErrBadSnapshot
		}
		if strings.TrimSpace(state.VoidReasons[id]) == "" {
			return ErrBadSnapshot
		}
		voided[id] = true
		reasons[id] = state.VoidReasons[id]
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.limits = state.Limits
	a.lookback = state.Lookback
	a.policies = policies
	a.touches = touches
	a.seen = seen
	a.channels = channels
	a.conversions = conversions
	a.allocs = allocations
	a.voided = voided
	a.voidReasons = reasons
	return nil
}

func dedupeSecondTouches(touches []Touch) []Touch {
	ordered := append([]Touch(nil), touches...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].At.Equal(ordered[j].At) {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].At.Before(ordered[j].At)
	})

	type secondKey struct {
		channel string
		second  int64
	}
	seen := make(map[secondKey]bool, len(ordered))
	unique := make([]Touch, 0, len(ordered))
	for _, touch := range ordered {
		key := secondKey{channel: touch.Channel, second: touch.At.Unix()}
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, touch)
	}
	return unique
}

type weightedTouch struct {
	touch  Touch
	weight int64
}

func allocateParts(total Amount, touches []Touch, policy Policy) []Part {
	weighted := weightTouches(touches, policy)
	weights := make([]int64, len(weighted))
	for i := range weighted {
		weights[i] = weighted[i].weight
	}
	amounts := splitAmount(int64(total), weights)

	parts := make([]Part, 0, len(weighted))
	index := make(map[string]int, len(weighted))
	for i, item := range weighted {
		if at, ok := index[item.touch.Channel]; ok {
			parts[at].Amount += Amount(amounts[i])
			parts[at].Weight += item.weight
			continue
		}
		index[item.touch.Channel] = len(parts)
		parts = append(parts, Part{
			Channel: item.touch.Channel,
			Amount:  Amount(amounts[i]),
			Weight:  item.weight,
		})
	}
	return parts
}

func weightTouches(touches []Touch, policy Policy) []weightedTouch {
	switch policy.Model {
	case ModelFirstTouch:
		if len(touches) == 0 {
			return nil
		}
		return []weightedTouch{{touch: touches[0], weight: 1}}
	case ModelLastTouch:
		if len(touches) == 0 {
			return nil
		}
		return []weightedTouch{{touch: touches[len(touches)-1], weight: 1}}
	case ModelLinear:
		weighted := make([]weightedTouch, len(touches))
		for i, touch := range touches {
			weighted[i] = weightedTouch{touch: touch, weight: 1}
		}
		return weighted
	case ModelPositionBased:
		weighted := make([]weightedTouch, len(touches))
		for i, touch := range touches {
			weight := policy.MiddleWeight
			switch {
			case i == 0:
				weight = policy.FirstWeight
			case i == len(touches)-1:
				weight = policy.LastWeight
			}
			weighted[i] = weightedTouch{touch: touch, weight: weight}
		}
		return weighted
	default:
		return nil
	}
}

func splitAmount(total int64, weights []int64) []int64 {
	amounts := make([]int64, len(weights))
	if total <= 0 || len(weights) == 0 {
		return amounts
	}

	totalWeight := new(big.Int)
	weightValues := make([]*big.Int, len(weights))
	for i, weight := range weights {
		weightValues[i] = big.NewInt(weight)
		totalWeight.Add(totalWeight, weightValues[i])
	}

	totalValue := big.NewInt(total)
	allocated := int64(0)
	for i, weight := range weightValues {
		share := new(big.Int).Mul(totalValue, weight)
		share.Quo(share, totalWeight)
		amounts[i] = share.Int64()
		allocated += amounts[i]
	}

	remainder := total - allocated
	for i := 0; remainder > 0; i++ {
		if i == len(amounts) {
			i = 0
		}
		amounts[i]++
		remainder--
	}
	return amounts
}

func cloneAllocation(allocation Allocation) Allocation {
	allocation.Parts = cloneParts(allocation.Parts)
	return allocation
}

func cloneParts(parts []Part) []Part {
	if parts == nil {
		return nil
	}
	return append([]Part(nil), parts...)
}

func clonePolicies(policies map[string]Policy) map[string]Policy {
	cloned := make(map[string]Policy, len(policies))
	for name, policy := range policies {
		cloned[name] = policy
	}
	return cloned
}

func cloneConversions(conversions map[string]Conversion) map[string]Conversion {
	cloned := make(map[string]Conversion, len(conversions))
	for id, conversion := range conversions {
		cloned[id] = conversion
	}
	return cloned
}

func cloneAllocations(allocations map[string]Allocation) map[string]Allocation {
	cloned := make(map[string]Allocation, len(allocations))
	for id, allocation := range allocations {
		cloned[id] = cloneAllocation(allocation)
	}
	return cloned
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	cloned := make(map[string]bool, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}
