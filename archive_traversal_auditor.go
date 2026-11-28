package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	EntryKindFile    = "file"
	EntryKindDir     = "dir"
	EntryKindSymlink = "symlink"
)

type Reason string

const (
	ReasonOK            Reason = "ok"
	ReasonAbsolute      Reason = "absolute"
	ReasonDriveLetter   Reason = "drive_letter"
	ReasonBackslash     Reason = "backslash"
	ReasonTrailingDot   Reason = "trailing_dot"
	ReasonTraversal     Reason = "traversal"
	ReasonSymlinkEscape Reason = "symlink_escape"
	ReasonSymlinkChain  Reason = "symlink_chain"
	ReasonDuplicate     Reason = "duplicate"
)

var (
	ErrBlankArchiveID   = errors.New("archive id is required")
	ErrNoEntries        = errors.New("archive has no entries")
	ErrEntryLimit       = errors.New("archive entry limit exceeded")
	ErrByteBudget       = errors.New("uncompressed byte budget exceeded")
	ErrRatioBudget      = errors.New("compression ratio budget exceeded")
	ErrBadLimit         = errors.New("invalid archive limit")
	ErrBadName          = errors.New("entry name is not allowed")
	ErrTraversal        = errors.New("entry escapes archive root")
	ErrUnknownArchive   = errors.New("archive not found")
	ErrUnknownEntry     = errors.New("entry not found")
	ErrNotAudited       = errors.New("archive has not been audited")
	ErrAlreadyCommitted = errors.New("archive already committed")
	ErrBadPlan          = errors.New("commit plan is empty")
	ErrBadSnapshot      = errors.New("invalid archive snapshot")
)

type Entry struct {
	Name           string
	Kind           string
	Size           int64
	CompressedSize int64
	LinkTarget     string
}

type Limits struct {
	MaxEntries int
	MaxBytes   int64
	MaxRatio   float64
}

type Budget struct {
	MaxEntries int
	MaxBytes   int64
	MaxRatio   float64
}

type Verdict struct {
	Name       string
	Normalized string
	Allowed    bool
	Reason     Reason
}

type Report struct {
	ArchiveID  string
	Entries    []Verdict
	Allowed    int
	Rejected   int
	TotalBytes int64
	Ratio      float64
	Committed  bool
}

type archiveState struct {
	id        string
	entries   []Entry
	limits    Limits
	report    Report
	audited   bool
	committed bool
}

type ArchiveTraversalAuditor struct {
	mu       sync.Mutex
	budget   Budget
	archives map[string]*archiveState
	current  string
}

func NewArchiveTraversalAuditor(defaults Budget) *ArchiveTraversalAuditor {
	return &ArchiveTraversalAuditor{
		budget:   defaults,
		archives: make(map[string]*archiveState),
	}
}

func (a *ArchiveTraversalAuditor) OpenArchive(id string, entries []Entry, limits Limits) error {
	return errNotImplemented
}

func (a *ArchiveTraversalAuditor) Normalize(name string) (string, error) {
	return "", errNotImplemented
}

func (a *ArchiveTraversalAuditor) Check(entry Entry) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (a *ArchiveTraversalAuditor) Audit() (Report, error) {
	return Report{}, errNotImplemented
}

func (a *ArchiveTraversalAuditor) Explain(name string) (Reason, error) {
	return "", errNotImplemented
}

func (a *ArchiveTraversalAuditor) SetBudget(b Budget) error {
	return errNotImplemented
}

func (a *ArchiveTraversalAuditor) Commit(plan []string) error {
	return errNotImplemented
}

func (a *ArchiveTraversalAuditor) Sweep() int {
	return 0
}

func (a *ArchiveTraversalAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *ArchiveTraversalAuditor) Restore(data []byte) error {
	return errNotImplemented
}
