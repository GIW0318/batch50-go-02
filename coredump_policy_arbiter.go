package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// DefaultPattern is used until SetPattern replaces it.
const DefaultPattern = "core.%p.%t"

// Decision modes.
const (
	ModeNone = "none"
	ModeFile = "file"
	ModePipe = "pipe"
)

// Decision reasons.
const (
	ReasonAllowed     = "allowed"
	ReasonPrivileged  = "privileged"
	ReasonCoreLimit   = "core_limit"
	ReasonNotDumpable = "not_dumpable"
	ReasonPipeHandler = "pipe_handler"
)

var (
	ErrBlankTenant    = errors.New("tenant is required")
	ErrBadProcess     = errors.New("process id must be positive")
	ErrProcNotFound   = errors.New("process is not tracked")
	ErrBadPattern     = errors.New("pattern is invalid")
	ErrPatternTooLong = errors.New("pattern exceeds length limit")
	ErrBadUmask       = errors.New("umask is out of range")
	ErrBadSize        = errors.New("dump size must be positive")
	ErrDumpTooLarge   = errors.New("dump exceeds the per-file limit")
	ErrQuotaExceeded  = errors.New("tenant dump quota exceeded")
	ErrTicketNotFound = errors.New("dump ticket not found")
	ErrTicketState    = errors.New("dump ticket is not open")
	ErrBadSnapshot    = errors.New("invalid coredump snapshot")
)

// Limits caps one dump, one tenant budget, retained copies and pattern length.
type Limits struct {
	MaxDumpSize    int64
	MaxTenantBytes int64
	MaxRetained    int
	MaxPatternLen  int
}

// Credentials is the credential set of one process image.
type Credentials struct {
	UID          int    `json:"uid"`
	GID          int    `json:"gid"`
	EUID         int    `json:"euid"`
	EGID         int    `json:"egid"`
	Capabilities uint64 `json:"capabilities"`
}

// ProcInfo describes a process considered for dumping.
type ProcInfo struct {
	PID         int         `json:"pid"`
	Tenant      string      `json:"tenant"`
	Comm        string      `json:"comm"`
	Creds       Credentials `json:"creds"`
	Dumpable    bool        `json:"dumpable"`
	PipeHandler string      `json:"pipe_handler"`
	RLimitCore  int64       `json:"rlimit_core"`
}

// Decision is the outcome of one dump evaluation.
type Decision struct {
	Mode     string `json:"mode"`
	Dump     bool   `json:"dump"`
	Path     string `json:"path"`
	Owner    int    `json:"owner"`
	FileMode string `json:"file_mode"`
	Reason   string `json:"reason"`
}

// Ticket is a quota reservation for one pending dump.
type Ticket struct {
	ID        string `json:"id"`
	Tenant    string `json:"tenant"`
	Size      int64  `json:"size"`
	Committed bool   `json:"committed"`
	Aborted   bool   `json:"aborted"`
}

// DumpRecord is one committed dump.
type DumpRecord struct {
	Name      string    `json:"name"`
	Tenant    string    `json:"tenant"`
	PID       int       `json:"pid"`
	Size      int64     `json:"size"`
	Written   int64     `json:"written"`
	CreatedAt time.Time `json:"created_at"`
}

// CoredumpPolicyArbiter decides dump policy and tracks tenant budgets.
type CoredumpPolicyArbiter struct {
	mu          sync.Mutex
	limits      Limits
	pattern     string
	umask       int
	now         time.Time
	procs       map[int]*ProcInfo
	dumps       []*DumpRecord
	tenantBytes map[string]int64
	tickets     map[string]*Ticket
	seq         int64
}

func NewCoredumpPolicyArbiter(limits Limits) *CoredumpPolicyArbiter {
	return &CoredumpPolicyArbiter{
		limits:      limits,
		pattern:     DefaultPattern,
		procs:       map[int]*ProcInfo{},
		tenantBytes: map[string]int64{},
		tickets:     map[string]*Ticket{},
	}
}

func (a *CoredumpPolicyArbiter) SetNow(now time.Time) {}

func (a *CoredumpPolicyArbiter) SetPattern(pattern string) error {
	return errNotImplemented
}

func (a *CoredumpPolicyArbiter) SetUmask(mask int) error {
	return errNotImplemented
}

func (a *CoredumpPolicyArbiter) Track(proc ProcInfo) error {
	return errNotImplemented
}

func (a *CoredumpPolicyArbiter) Exec(pid int, creds Credentials) (ProcInfo, error) {
	return ProcInfo{}, errNotImplemented
}

func (a *CoredumpPolicyArbiter) Evaluate(proc ProcInfo) Decision {
	return Decision{}
}

func (a *CoredumpPolicyArbiter) ComposeName(proc ProcInfo, now time.Time) (string, error) {
	return "", errNotImplemented
}

func (a *CoredumpPolicyArbiter) Reserve(tenant string, size int64) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (a *CoredumpPolicyArbiter) Commit(ticket Ticket, written int64) error {
	return errNotImplemented
}

func (a *CoredumpPolicyArbiter) Abort(ticket Ticket) error {
	return errNotImplemented
}

func (a *CoredumpPolicyArbiter) Sweep(now time.Time) int {
	return 0
}

func (a *CoredumpPolicyArbiter) Dumps(tenant string) []DumpRecord {
	return nil
}

func (a *CoredumpPolicyArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *CoredumpPolicyArbiter) Restore(data []byte) error {
	return errNotImplemented
}
