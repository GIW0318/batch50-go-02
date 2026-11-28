package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidCapacity         = errors.New("invalid table capacity")
	ErrCapacityNotAtBlockStart = errors.New("capacity update outside block start")
	ErrEntryTooLarge           = errors.New("entry exceeds table capacity")
	ErrEntryLimit              = errors.New("table entry limit reached")
	ErrEntryEvicted            = errors.New("entry already evicted")
	ErrRefNotFound             = errors.New("reference not found")
	ErrBlockOpen               = errors.New("block already open for stream")
	ErrNoOpenBlock             = errors.New("no open block for stream")
	ErrBlockedStreamLimit      = errors.New("blocked stream limit reached")
	ErrInvalidStream           = errors.New("invalid stream id")
	ErrBadSnapshot             = errors.New("invalid snapshot")
)

type ArbiterConfig struct {
	InitialCapacity   int
	MaxEntries        int
	MaxBlockedStreams int
}

type Ref struct {
	ID   uint64
	Name string
}

type Entry struct {
	Ref   Ref
	Name  string
	Value string
	Size  int
}

type TableStats struct {
	Entries   int
	BytesUsed int
	Capacity  int
	Evictions int
	Acks      int
}

type QpackTableArbiter struct {
	cfg ArbiterConfig
}

func NewQpackTableArbiter(cfg ArbiterConfig) *QpackTableArbiter {
	return &QpackTableArbiter{cfg: cfg}
}

func (a *QpackTableArbiter) SetCapacity(peer int) error {
	return errNotImplemented
}

func (a *QpackTableArbiter) Insert(name, value string) (Ref, error) {
	return Ref{}, errNotImplemented
}

func (a *QpackTableArbiter) Lookup(ref Ref) (string, error) {
	return "", errNotImplemented
}

func (a *QpackTableArbiter) Resolve(ref Ref) (Entry, error) {
	return Entry{}, errNotImplemented
}

func (a *QpackTableArbiter) BeginBlock(stream int) error {
	return errNotImplemented
}

func (a *QpackTableArbiter) EndBlock(stream int) error {
	return errNotImplemented
}

func (a *QpackTableArbiter) AckSection(stream int) error {
	return errNotImplemented
}

func (a *QpackTableArbiter) Blocked(stream int) bool {
	return false
}

func (a *QpackTableArbiter) Capacity() int {
	return 0
}

func (a *QpackTableArbiter) Len() int {
	return 0
}

func (a *QpackTableArbiter) Stats() TableStats {
	return TableStats{}
}

func (a *QpackTableArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *QpackTableArbiter) Restore(data []byte) error {
	return errNotImplemented
}
