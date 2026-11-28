package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// SwapTTLSeconds is how long a pending swap stays approvable.
const SwapTTLSeconds int64 = 3600

var (
	ErrBlankMember     = errors.New("member id is required")
	ErrMemberExists    = errors.New("member already registered")
	ErrMemberLimit     = errors.New("member limit reached")
	ErrBlankShift      = errors.New("shift id is required")
	ErrInvalidShift    = errors.New("shift interval is invalid")
	ErrShiftExists     = errors.New("shift already registered")
	ErrShiftLimit      = errors.New("shift limit reached")
	ErrInvalidRange    = errors.New("assignment range is invalid")
	ErrSlotNotFound    = errors.New("slot not found")
	ErrSlotUnassigned  = errors.New("slot has no member")
	ErrInvalidSwap     = errors.New("swap request is invalid")
	ErrSwapExists      = errors.New("same slots already pending")
	ErrSwapNotFound    = errors.New("swap request not found")
	ErrPendingLimit    = errors.New("pending swap limit reached")
	ErrBlankNote       = errors.New("handoff note is required")
	ErrInvalidFairness = errors.New("fairness settings are invalid")
	ErrBadSnapshot     = errors.New("invalid planner snapshot")
)

// Limits bounds the planner tables.
type Limits struct {
	MaxMembers int `json:"max_members"`
	MaxShifts  int `json:"max_shifts"`
	MaxPending int `json:"max_pending"`
}

// Member is an on-call engineer.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Shift is a block of time that needs exactly one on-call engineer.
type Shift struct {
	ID     string `json:"id"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Weight int    `json:"weight"`
}

// SlotRef addresses one slot of one shift.
type SlotRef struct {
	ShiftID string `json:"shift_id"`
	Index   int    `json:"index"`
}

// Slot is one filled or empty slot of a shift.
type Slot struct {
	ShiftID string `json:"shift_id"`
	Index   int    `json:"index"`
	Member  string `json:"member"`
	Start   int64  `json:"start"`
	End     int64  `json:"end"`
}

// Fairness configures the scheduling rules.
type Fairness struct {
	MaxConsecutive int `json:"max_consecutive"`
	HolidayFactor  int `json:"holiday_factor"`
}

// SwapRequest is a swap waiting for the counterparty to approve it.
type SwapRequest struct {
	ID       string  `json:"id"`
	A        SlotRef `json:"a"`
	B        SlotRef `json:"b"`
	Deadline int64   `json:"deadline"`
}

// Handoff records a shift handover bound to a slot and its receiver.
type Handoff struct {
	ShiftID string `json:"shift_id"`
	Index   int    `json:"index"`
	Member  string `json:"member"`
	Note    string `json:"note"`
	At      int64  `json:"at"`
}

// OncallShiftPlanner builds the on-call table and processes swaps and handoffs.
type OncallShiftPlanner struct {
	limits Limits
}

func NewOncallShiftPlanner(limits Limits) *OncallShiftPlanner {
	return &OncallShiftPlanner{limits: limits}
}

func (p *OncallShiftPlanner) AddMember(m Member) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) AddShift(s Shift) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) Assign(from, to int64) ([]Slot, error) {
	return nil, errNotImplemented
}

func (p *OncallShiftPlanner) Swap(a, b SlotRef) ([]Slot, error) {
	return nil, errNotImplemented
}

func (p *OncallShiftPlanner) Approve(swapID string) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) Cancel(swapID string) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) Handoff(slot SlotRef, note string) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) Load(from, to int64) (map[string]int, error) {
	return nil, errNotImplemented
}

func (p *OncallShiftPlanner) SetFairness(f Fairness) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) SetNow(at int64) error {
	return errNotImplemented
}

func (p *OncallShiftPlanner) Members() []Member {
	return nil
}

func (p *OncallShiftPlanner) PendingSwaps() []SwapRequest {
	return nil
}

func (p *OncallShiftPlanner) Handoffs() []Handoff {
	return nil
}

func (p *OncallShiftPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *OncallShiftPlanner) Restore(data []byte) error {
	return errNotImplemented
}
