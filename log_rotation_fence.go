package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrBadName           = errors.New("bad name")
	ErrBadPath           = errors.New("bad path")
	ErrBadPolicy         = errors.New("bad policy")
	ErrDuplicateTarget   = errors.New("duplicate target")
	ErrUnknownTarget     = errors.New("unknown target")
	ErrTooManyTargets    = errors.New("too many targets")
	ErrNotDue            = errors.New("rotation not due")
	ErrSymlinkTarget     = errors.New("symlink target")
	ErrParentReplaced    = errors.New("parent replaced")
	ErrModeMismatch      = errors.New("mode mismatch")
	ErrOwnerMismatch     = errors.New("owner mismatch")
	ErrStalePlan         = errors.New("stale plan")
	ErrNoPendingRotation = errors.New("no pending rotation")
	ErrBadSnapshot       = errors.New("bad snapshot")
)

// FenceConfig carries the registry limits.
type FenceConfig struct {
	MaxTargets int
}

// Policy is the rotation policy of one log file.
type Policy struct {
	MaxBytes int64
	MaxFiles int
	Mode     uint32
	UID      int
	GID      int
}

// FileMeta describes the on-disk metadata observed before rotation.
type FileMeta struct {
	Path          string
	IsSymlink     bool
	ParentChanged bool
	Mode          uint32
	UID           int
	GID           int
}

// RotationPlan is one prepared rotation.
type RotationPlan struct {
	Target   string
	From     string
	To       string
	Sequence int
	At       time.Time
}

type targetRecord struct {
	policy  Policy
	path    string
	seq     int
	pending bool
	files   []string
}

// LogRotationFence validates and commits log rotations.
type LogRotationFence struct {
	cfg     FenceConfig
	targets map[string]*targetRecord
}

func NewLogRotationFence(cfg FenceConfig) *LogRotationFence {
	return &LogRotationFence{cfg: cfg}
}

func (f *LogRotationFence) Register(name, path string, policy Policy) error {
	return errNotImplemented
}

func (f *LogRotationFence) Plan(name string, size int64, now time.Time) (RotationPlan, error) {
	return RotationPlan{}, errNotImplemented
}

func (f *LogRotationFence) Validate(name string, meta FileMeta) error {
	return errNotImplemented
}

func (f *LogRotationFence) Commit(name string, plan RotationPlan) error {
	return errNotImplemented
}

func (f *LogRotationFence) Retention(name string) []string {
	return nil
}

func (f *LogRotationFence) Reopen(name string) error {
	return errNotImplemented
}

func (f *LogRotationFence) History(name string) []string {
	return nil
}

func (f *LogRotationFence) Current(name string) string {
	return ""
}

func (f *LogRotationFence) List() []string {
	return nil
}

func (f *LogRotationFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (f *LogRotationFence) Restore(data []byte) error {
	return errNotImplemented
}
