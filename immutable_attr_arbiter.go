package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Operation kinds accepted by EvaluateBatch.
const (
	OpSetImmutable  = "set_immutable"
	OpSetAppendOnly = "set_append_only"
	OpWrite         = "write"
	OpTruncate      = "truncate"
	OpRemove        = "remove"
	OpRename        = "rename"
)

// Reasons recorded in audit entries.
const (
	ReasonAllowed    = "allowed"
	ReasonImmutable  = "immutable"
	ReasonAppendOnly = "append_only"
)

var (
	ErrPathBlank      = errors.New("path is required")
	ErrBlankOwner     = errors.New("owner is required")
	ErrPathNotFound   = errors.New("path not found")
	ErrNotOwner       = errors.New("caller cannot change flags")
	ErrImmutable      = errors.New("file is immutable")
	ErrAppendOnly     = errors.New("file is append-only")
	ErrNotAppendPoint = errors.New("write is not at the append point")
	ErrDirProtected   = errors.New("directory is protected")
	ErrBatchEmpty     = errors.New("batch is empty")
	ErrBatchTooLong   = errors.New("batch exceeds operation limit")
	ErrFileLimit      = errors.New("protected file limit reached")
	ErrBadOpKind      = errors.New("unknown operation kind")
	ErrBadSnapshot    = errors.New("invalid arbiter snapshot")
)

// Limits caps the protected file inventory, one batch and the audit trail.
type Limits struct {
	MaxProtectedFiles int
	MaxBatchOps       int
	MaxAuditEntries   int
}

// Flags is the protection state shared by every path of one inode.
type Flags struct {
	Immutable  bool `json:"immutable"`
	AppendOnly bool `json:"append_only"`
}

// File is one registered path.
type File struct {
	Path  string `json:"path"`
	Owner string `json:"owner"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Inode string `json:"inode"`
}

// Op is one entry of a batch request.
type Op struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Target string `json:"target"`
	On     bool   `json:"on"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
}

// Entry is one audit record.
type Entry struct {
	Seq     int64  `json:"seq"`
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// Report is the outcome of one batch.
type Report struct {
	Applied int     `json:"applied"`
	Skipped int     `json:"skipped"`
	Entries []Entry `json:"entries"`
}

// ImmutableAttrArbiter arbitrates immutable and append-only attributes.
type ImmutableAttrArbiter struct {
	mu     sync.Mutex
	limits Limits
	admin  string
	caller string
	files  map[string]*File
	inodes map[string]*Flags
	audit  []Entry
	seq    int64
}

func NewImmutableAttrArbiter(limits Limits, admin string) *ImmutableAttrArbiter {
	return &ImmutableAttrArbiter{
		limits: limits,
		admin:  admin,
		files:  map[string]*File{},
		inodes: map[string]*Flags{},
	}
}

func (a *ImmutableAttrArbiter) SetCaller(caller string) {}

func (a *ImmutableAttrArbiter) Register(path, owner string, dir bool, size int64) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) Link(from, to string) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) SetImmutable(path string, on bool) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) SetAppendOnly(path string, on bool) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) Get(path string) (Flags, error) {
	return Flags{}, errNotImplemented
}

func (a *ImmutableAttrArbiter) CanWrite(path string, offset, n int64) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) CanTruncate(path string) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) CanRemove(path string) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) CanRename(from, to string) error {
	return errNotImplemented
}

func (a *ImmutableAttrArbiter) Rename(from, to string) (Flags, error) {
	return Flags{}, errNotImplemented
}

func (a *ImmutableAttrArbiter) EvaluateBatch(ops []Op) (Report, error) {
	return Report{}, errNotImplemented
}

func (a *ImmutableAttrArbiter) AuditTail(n int) []Entry {
	return nil
}

func (a *ImmutableAttrArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *ImmutableAttrArbiter) Restore(data []byte) error {
	return errNotImplemented
}
