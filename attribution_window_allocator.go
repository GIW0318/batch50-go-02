package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
)

// Amount is a monetary value in cents.
type Amount int64

func (a Amount) Cents() int64 { return 0 }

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
	mu       sync.Mutex
	limits   Limits
	lookback time.Duration
	policies map[string]Policy
	touches  []Touch
	seen     map[string]bool
	channels map[string]bool
	allocs   map[string]Allocation
	voided   map[string]bool
}

func NewAttributionWindowAllocator(limits Limits) *AttributionWindowAllocator {
	return &AttributionWindowAllocator{limits: limits}
}

func (a *AttributionWindowAllocator) DefinePolicy(name string, p Policy) error {
	return errNotImplemented
}

func (a *AttributionWindowAllocator) RecordTouch(t Touch) error {
	return errNotImplemented
}

func (a *AttributionWindowAllocator) RecordConversion(c Conversion) (Allocation, error) {
	return Allocation{}, errNotImplemented
}

func (a *AttributionWindowAllocator) Allocate(conversionID string) (Allocation, error) {
	return Allocation{}, errNotImplemented
}

func (a *AttributionWindowAllocator) Void(conversionID, reason string) error {
	return errNotImplemented
}

func (a *AttributionWindowAllocator) Window(channel string, from, to time.Time) (Amount, error) {
	return 0, errNotImplemented
}

func (a *AttributionWindowAllocator) Explain(conversionID string) (Trace, error) {
	return Trace{}, errNotImplemented
}

func (a *AttributionWindowAllocator) SetLookback(d time.Duration) error {
	return errNotImplemented
}

func (a *AttributionWindowAllocator) Channels() []string {
	return nil
}

func (a *AttributionWindowAllocator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *AttributionWindowAllocator) Restore(data []byte) error {
	return errNotImplemented
}
