package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	CondIfMatch     = "if_match"
	CondIfNoneMatch = "if_none_match"
)

const (
	TagStrongPrefix = "s-"
	TagWeakPrefix   = "w-"
)

const (
	MatchNone Match = iota
	MatchStrong
	MatchWeak
)

var (
	ErrInvalidKey           = errors.New("key is required")
	ErrEmptyBody            = errors.New("body is required")
	ErrBodyTooLarge         = errors.New("body exceeds size limit")
	ErrKeyExists            = errors.New("key already exists")
	ErrKeyNotFound          = errors.New("key not found")
	ErrDeleted              = errors.New("resource has been deleted")
	ErrPreconditionRequired = errors.New("write requires a precondition")
	ErrPreconditionFailed   = errors.New("write precondition failed")
	ErrWeakTagRejected      = errors.New("weak tag cannot satisfy a write precondition")
	ErrUnknownCondition     = errors.New("unknown condition kind")
	ErrInvalidLimit         = errors.New("limit must be at least one")
	ErrBadSnapshot          = errors.New("invalid ledger snapshot")
	ErrInvalidTag           = errors.New("malformed entity tag")
)

// Match classifies how two entity tags relate.
type Match int

// LedgerOptions carries the size and retention limits of a ledger.
type LedgerOptions struct {
	MaxHistory  int
	MaxBodySize int
}

// Version is the revision handle handed back by a successful write.
type Version struct {
	Key  string `json:"key"`
	Gen  int64  `json:"gen"`
	Tag  string `json:"tag"`
	Weak bool   `json:"weak"`
}

// Record is a stored resource revision.
type Record struct {
	Key     string    `json:"key"`
	Gen     int64     `json:"gen"`
	Tag     string    `json:"tag"`
	ReadTag string    `json:"read_tag"`
	Weak    bool      `json:"weak"`
	Body    []byte    `json:"body"`
	Updated time.Time `json:"updated"`
}

// Condition is a write precondition attached to a mutation.
type Condition struct {
	Kind string   `json:"kind"`
	Tags []string `json:"tags"`
}

// HttpPreconditionLedger keeps entity tag generations for editable resources.
type HttpPreconditionLedger struct {
	mu      sync.Mutex
	opt     LedgerOptions
	weak    bool
	clock   func() time.Time
	records map[string]Record
	tombs   map[string]Version
	history map[string][]Version
}

func NewHttpPreconditionLedger(opt LedgerOptions) *HttpPreconditionLedger {
	return &HttpPreconditionLedger{opt: opt}
}

func (l *HttpPreconditionLedger) SetClock(now func() time.Time) error {
	return errNotImplemented
}

func (l *HttpPreconditionLedger) Create(key string, body []byte) (Version, error) {
	return Version{}, errNotImplemented
}

func (l *HttpPreconditionLedger) Read(key string) (Record, error) {
	return Record{}, errNotImplemented
}

func (l *HttpPreconditionLedger) Update(key string, body []byte, cond Condition) (Version, error) {
	return Version{}, errNotImplemented
}

func (l *HttpPreconditionLedger) Delete(key string, cond Condition) error {
	return errNotImplemented
}

func (l *HttpPreconditionLedger) Tag(key string) (string, error) {
	return "", errNotImplemented
}

func (l *HttpPreconditionLedger) Compare(a, b string) Match {
	return MatchNone
}

func (l *HttpPreconditionLedger) SetWeak(enabled bool) error {
	return errNotImplemented
}

func (l *HttpPreconditionLedger) Prune(keep int) error {
	return errNotImplemented
}

func (l *HttpPreconditionLedger) History(key string) []Version {
	return nil
}

func (l *HttpPreconditionLedger) Generation(key string) (int64, error) {
	return 0, errNotImplemented
}

func (l *HttpPreconditionLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *HttpPreconditionLedger) Restore(data []byte) error {
	return errNotImplemented
}
