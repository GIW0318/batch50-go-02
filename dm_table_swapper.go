package task

import (
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrTargetOverlap reports two targets claiming the same sectors.
	ErrTargetOverlap = errors.New("target ranges overlap")
	// ErrTargetGap reports a hole in the sector coverage.
	ErrTargetGap = errors.New("target ranges leave a gap")
	// ErrMisalignedRange reports a start or length that violates alignment.
	ErrMisalignedRange = errors.New("range not aligned")
	// ErrDuplicateTarget reports a target name used twice in one table.
	ErrDuplicateTarget = errors.New("duplicate target name")
	// ErrUnknownTarget reports a target name that is not present.
	ErrUnknownTarget = errors.New("unknown target")
	// ErrNotSuspended reports a table operation issued outside suspension.
	ErrNotSuspended = errors.New("device not suspended")
	// ErrAlreadySuspended reports a second suspension of the same device.
	ErrAlreadySuspended = errors.New("device already suspended")
	// ErrDeviceBusy reports destruction or reload while holders remain.
	ErrDeviceBusy = errors.New("device busy")
	// ErrUnknownHolder reports a holder that never opened the device.
	ErrUnknownHolder = errors.New("unknown holder")
	// ErrDeviceDestroyed reports an operation on a destroyed device.
	ErrDeviceDestroyed = errors.New("device destroyed")
	// ErrInvalidSnapshot reports snapshot bytes that cannot be restored.
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// TargetSpec describes one target table entry.
type TargetSpec struct {
	Name          string
	StartSector   int64
	LengthSectors int64
	Kind          string
	StripeSectors int64
}

// DmConfig carries the device geometry.
type DmConfig struct {
	DeviceSectors    int64
	AlignmentSectors int64
}

// SwapResult reports the table change performed by Swap.
type SwapResult struct {
	Applied   []TargetSpec
	Previous  []TargetSpec
	Suspended bool
}

// snapshotState is the serialised form captured by Snapshot and consumed by Restore.
type snapshotState struct {
	Active    []TargetSpec   `json:"active"`
	Pending   []TargetSpec   `json:"pending"`
	Suspended bool           `json:"suspended"`
	Holders   map[string]int `json:"holders"`
	Destroyed bool           `json:"destroyed"`
}

// DmTableSwapper validates and atomically swaps device mapper tables.
type DmTableSwapper struct {
	mu  sync.Mutex
	cfg DmConfig

	pending   []TargetSpec
	active    []TargetSpec
	suspended bool
	holders   map[string]int
	destroyed bool
}

// NewDmTableSwapper builds a table swapper from cfg.
func NewDmTableSwapper(cfg DmConfig) *DmTableSwapper {
	return &DmTableSwapper{
		cfg:     cfg,
		holders: make(map[string]int),
	}
}

// AddTarget appends a target to the pending table.
func (d *DmTableSwapper) AddTarget(spec TargetSpec) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	for _, existing := range d.pending {
		if existing.Name == spec.Name {
			return ErrDuplicateTarget
		}
	}

	if strings.EqualFold(spec.Kind, "stripe") {
		spec = d.normalizeStripe(spec)
	}

	if spec.StartSector < 0 || spec.LengthSectors <= 0 ||
		!d.isAligned(spec.StartSector) || !d.isAligned(spec.LengthSectors) {
		return ErrMisalignedRange
	}

	d.pending = append(d.pending, spec)
	return nil
}

// RemoveTarget drops a target from the pending table.
func (d *DmTableSwapper) RemoveTarget(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	for i, existing := range d.pending {
		if existing.Name == name {
			d.pending = append(d.pending[:i], d.pending[i+1:]...)
			return nil
		}
	}
	return ErrUnknownTarget
}

// Validate checks coverage, alignment and overlap of the pending table.
func (d *DmTableSwapper) Validate() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.validateLocked(cloneTable(d.pending))
}

// PendingTable returns the pending table in insertion order.
func (d *DmTableSwapper) PendingTable() []TargetSpec {
	d.mu.Lock()
	defer d.mu.Unlock()
	return cloneTable(d.pending)
}

// ActiveTable returns the table currently in use, ordered by start sector.
func (d *DmTableSwapper) ActiveTable() []TargetSpec {
	d.mu.Lock()
	defer d.mu.Unlock()
	return cloneTable(d.active)
}

// Suspend freezes the device before a table swap.
func (d *DmTableSwapper) Suspend() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	if d.suspended {
		return ErrAlreadySuspended
	}
	d.suspended = true
	return nil
}

// Resume releases a suspended device.
func (d *DmTableSwapper) Resume() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	if !d.suspended {
		return ErrNotSuspended
	}
	d.suspended = false
	return nil
}

// Swap installs the pending table while the device is suspended.
func (d *DmTableSwapper) Swap() (SwapResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return SwapResult{}, ErrDeviceDestroyed
	}
	if !d.suspended {
		return SwapResult{}, ErrNotSuspended
	}

	candidate := cloneTable(d.pending)
	if err := d.validateLocked(candidate); err != nil {
		return SwapResult{}, err
	}

	previous := cloneTable(d.active)
	sort.SliceStable(candidate, func(i, j int) bool {
		return candidate[i].StartSector < candidate[j].StartSector
	})

	d.active = candidate
	d.pending = d.pending[:0]

	return SwapResult{
		Applied:   cloneTable(candidate),
		Previous:  previous,
		Suspended: d.suspended,
	}, nil
}

// Open registers a holder of the device.
func (d *DmTableSwapper) Open(holder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	d.holders[holder]++
	return nil
}

// Close drops one reference held by holder.
func (d *DmTableSwapper) Close(holder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return ErrDeviceDestroyed
	}
	count, ok := d.holders[holder]
	if !ok || count == 0 {
		return ErrUnknownHolder
	}
	count--
	if count == 0 {
		delete(d.holders, holder)
	} else {
		d.holders[holder] = count
	}
	return nil
}

// RefCount returns the reference count of holder.
func (d *DmTableSwapper) RefCount(holder string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.holders[holder]
}

// Destroy removes the device once no holder remains.
func (d *DmTableSwapper) Destroy() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.destroyed {
		return nil
	}
	if len(d.holders) != 0 {
		return ErrDeviceBusy
	}
	d.destroyed = true
	d.suspended = false
	d.active = nil
	d.pending = nil
	return nil
}

// Snapshot serialises the table and device state.
func (d *DmTableSwapper) Snapshot() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	state := snapshotState{
		Active:    cloneTable(d.active),
		Pending:   cloneTable(d.pending),
		Suspended: d.suspended,
		Holders:   make(map[string]int, len(d.holders)),
		Destroyed: d.destroyed,
	}
	for holder, count := range d.holders {
		state.Holders[holder] = count
	}
	data, err := json.Marshal(&state)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore loads a previously captured device state.
func (d *DmTableSwapper) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrInvalidSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrInvalidSnapshot
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.active = cloneTable(state.Active)
	d.pending = cloneTable(state.Pending)
	d.suspended = state.Suspended
	d.destroyed = state.Destroyed
	d.holders = make(map[string]int, len(state.Holders))
	for holder, count := range state.Holders {
		d.holders[holder] = count
	}
	return nil
}

// validateLocked verifies names, alignment and contiguous full-device coverage.
// An empty table represents a paused device and is always valid.
func (d *DmTableSwapper) validateLocked(table []TargetSpec) error {
	if len(table) == 0 {
		return nil
	}

	names := make(map[string]struct{}, len(table))
	for _, spec := range table {
		if _, ok := names[spec.Name]; ok {
			return ErrDuplicateTarget
		}
		names[spec.Name] = struct{}{}

		if spec.StartSector < 0 || spec.LengthSectors <= 0 ||
			!d.isAligned(spec.StartSector) || !d.isAligned(spec.LengthSectors) {
			return ErrMisalignedRange
		}
	}

	ordered := cloneTable(table)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].StartSector < ordered[j].StartSector
	})

	var position int64
	for _, spec := range ordered {
		switch {
		case spec.StartSector < position:
			return ErrTargetOverlap
		case spec.StartSector > position:
			return ErrTargetGap
		}
		position = spec.StartSector + spec.LengthSectors
		if position > d.cfg.DeviceSectors {
			return ErrTargetOverlap
		}
	}
	if position != d.cfg.DeviceSectors {
		return ErrTargetGap
	}
	return nil
}

// normalizeStripe rounds stripe chunk size and target length up to valid
// multiples, emitting a warning for every rounding it performs.
func (d *DmTableSwapper) normalizeStripe(spec TargetSpec) TargetSpec {
	alignment := d.cfg.AlignmentSectors
	if alignment <= 1 {
		return spec
	}

	if spec.StripeSectors > 0 && spec.StripeSectors%alignment != 0 {
		rounded := roundUp(spec.StripeSectors, alignment)
		log.Printf("warning: stripe target %q stripe size %d sectors is not a multiple of %d; rounding up to %d",
			spec.Name, spec.StripeSectors, alignment, rounded)
		spec.StripeSectors = rounded
	}

	if spec.StripeSectors > 0 && spec.LengthSectors > 0 && spec.LengthSectors%spec.StripeSectors != 0 {
		rounded := roundUp(spec.LengthSectors, spec.StripeSectors)
		log.Printf("warning: stripe target %q length %d sectors is not a multiple of stripe size %d; rounding up to %d",
			spec.Name, spec.LengthSectors, spec.StripeSectors, rounded)
		spec.LengthSectors = rounded
	}
	return spec
}

func (d *DmTableSwapper) isAligned(value int64) bool {
	alignment := d.cfg.AlignmentSectors
	if alignment <= 1 {
		return true
	}
	return value >= 0 && value%alignment == 0
}

func roundUp(value, unit int64) int64 {
	return ((value + unit - 1) / unit) * unit
}

func cloneTable(in []TargetSpec) []TargetSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]TargetSpec, len(in))
	copy(out, in)
	return out
}
