package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// DmTableSwapper validates and atomically swaps device mapper tables.
type DmTableSwapper struct {
	cfg DmConfig
}

// NewDmTableSwapper builds a table swapper from cfg.
func NewDmTableSwapper(cfg DmConfig) *DmTableSwapper {
	return &DmTableSwapper{cfg: cfg}
}

// AddTarget appends a target to the pending table.
func (d *DmTableSwapper) AddTarget(spec TargetSpec) error { return errNotImplemented }

// RemoveTarget drops a target from the pending table.
func (d *DmTableSwapper) RemoveTarget(name string) error { return errNotImplemented }

// Validate checks coverage, alignment and overlap of the pending table.
func (d *DmTableSwapper) Validate() error { return errNotImplemented }

// PendingTable returns the pending table in insertion order.
func (d *DmTableSwapper) PendingTable() []TargetSpec { return nil }

// ActiveTable returns the table currently in use.
func (d *DmTableSwapper) ActiveTable() []TargetSpec { return nil }

// Suspend freezes the device before a table swap.
func (d *DmTableSwapper) Suspend() error { return errNotImplemented }

// Resume releases a suspended device.
func (d *DmTableSwapper) Resume() error { return errNotImplemented }

// Swap installs the pending table while the device is suspended.
func (d *DmTableSwapper) Swap() (SwapResult, error) { return SwapResult{}, errNotImplemented }

// Open registers a holder of the device.
func (d *DmTableSwapper) Open(holder string) error { return errNotImplemented }

// Close drops one reference held by holder.
func (d *DmTableSwapper) Close(holder string) error { return errNotImplemented }

// RefCount returns the reference count of holder.
func (d *DmTableSwapper) RefCount(holder string) int { return 0 }

// Destroy removes the device once no holder remains.
func (d *DmTableSwapper) Destroy() error { return errNotImplemented }

// Snapshot serialises the table and device state.
func (d *DmTableSwapper) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore loads a previously captured device state.
func (d *DmTableSwapper) Restore(data []byte) error { return errNotImplemented }
