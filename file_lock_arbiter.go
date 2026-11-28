package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBadOwner      = errors.New("bad owner")
	ErrBadPath       = errors.New("bad path")
	ErrUnknownHandle = errors.New("unknown handle")
	ErrUnknownLease  = errors.New("unknown lease")
	ErrBadRange      = errors.New("bad range")
	ErrConflict      = errors.New("lock conflict")
	ErrTooManyRanges = errors.New("too many ranges")
	ErrWaitQueueFull = errors.New("wait queue full")
	ErrBadSnapshot   = errors.New("bad snapshot")
)

// Mode is the lock mode of one range.
type Mode int

const (
	ModeShared Mode = iota + 1
	ModeExclusive
)

// Handle is the opaque identity of one owner and path pair.
type Handle string

// LockConfig carries the hard limits of the lock ledger.
type LockConfig struct {
	MaxRangesPerFile int
	MaxWaitQueue     int
}

// Range is one effective locked interval.
type Range struct {
	Start int64
	End   int64
	Mode  Mode
	Owner string
}

// Lease is one granted lock.
type Lease struct {
	ID     string
	Owner  string
	Path   string
	Start  int64
	Length int64
	Mode   Mode
}

// Cycle is a closed wait chain of lease identifiers.
type Cycle []string

// FileLockArbiter arbitrates byte range locks between owners.
type FileLockArbiter struct {
	cfg    LockConfig
	nextID int
}

func NewFileLockArbiter(cfg LockConfig) *FileLockArbiter {
	return &FileLockArbiter{cfg: cfg}
}

func (a *FileLockArbiter) Open(owner, path string) (Handle, error) {
	return "", errNotImplemented
}

func (a *FileLockArbiter) Acquire(handle Handle, start, length int64, mode Mode) (Lease, error) {
	return Lease{}, errNotImplemented
}

func (a *FileLockArbiter) Release(leaseID string) error {
	return errNotImplemented
}

func (a *FileLockArbiter) Upgrade(leaseID string) (Lease, error) {
	return Lease{}, errNotImplemented
}

func (a *FileLockArbiter) Downgrade(leaseID string) (Lease, error) {
	return Lease{}, errNotImplemented
}

func (a *FileLockArbiter) Query(path string) []Range {
	return nil
}

func (a *FileLockArbiter) WaitFor(leaseID, blockedBy string) error {
	return errNotImplemented
}

func (a *FileLockArbiter) DetectDeadlock() []Cycle {
	return nil
}

func (a *FileLockArbiter) Reap(owner string) int {
	return 0
}

func (a *FileLockArbiter) Leases(owner string) []Lease {
	return nil
}

func (a *FileLockArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *FileLockArbiter) Restore(data []byte) error {
	return errNotImplemented
}
