package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	RecordA     = "A"
	RecordAAAA  = "AAAA"
	RecordCNAME = "CNAME"
	RecordNS    = "NS"
)

const (
	StatusResolved   = "resolved"
	StatusMissing    = "missing"
	StatusUncertain  = "uncertain"
	StatusSafe       = "safe"
	StatusDangling   = "dangling"
	StatusDelegated  = "delegated"
	StatusSuppressed = "suppressed"
)

type Record struct {
	Name  string
	Type  string
	Value string
	TTL   int
}

type Chain struct {
	Name     string
	Hops     []string
	Terminal string
	Status   string
}

type Finding struct {
	Name     string
	Status   string
	Target   string
	Provider string
	Sources  []string
	Reason   string
}

type Report struct {
	Findings   []Finding
	Dangling   int
	Safe       int
	Uncertain  int
	Suppressed int
}

type Trace struct {
	Name    string
	Steps   []string
	Verdict string
}

type Budget struct {
	MaxHops        int
	MaxResolutions int
	MaxRecords     int
	MaxProviders   int
}

var (
	ErrBlankZone         = errors.New("zone is required")
	ErrNoRecords         = errors.New("zone has no records")
	ErrBadRecordType     = errors.New("unsupported record type")
	ErrBadRecordName     = errors.New("record name is outside the zone")
	ErrRecordLimit       = errors.New("record limit reached")
	ErrUnknownZone       = errors.New("zone not loaded")
	ErrBlankName         = errors.New("name is required")
	ErrCnameLoop         = errors.New("cname chain loops")
	ErrBlankProvider     = errors.New("provider name and suffixes are required")
	ErrProviderExists    = errors.New("provider already registered")
	ErrProviderLimit     = errors.New("provider limit reached")
	ErrResolutionBudget  = errors.New("resolution budget exhausted")
	ErrBadBudget         = errors.New("invalid audit budget")
	ErrUnknownName       = errors.New("name not found in any zone")
	ErrBlankReason       = errors.New("suppress reason is required")
	ErrAlreadySuppressed = errors.New("name already suppressed")
	ErrBadSnapshot       = errors.New("invalid zone snapshot")
)

type zoneState struct {
	zone        string
	records     map[string][]Record
	resolutions int
	names       []string
}

type providerState struct {
	name     string
	suffixes []string
	markers  []string
}

type SubdomainTakeoverAuditor struct {
	mu         sync.Mutex
	budget     Budget
	zones      map[string]*zoneState
	providers  map[string]providerState
	suppressed map[string]string
}

func NewSubdomainTakeoverAuditor(b Budget) *SubdomainTakeoverAuditor {
	return &SubdomainTakeoverAuditor{
		budget:     b,
		zones:      make(map[string]*zoneState),
		providers:  make(map[string]providerState),
		suppressed: make(map[string]string),
	}
}

func (a *SubdomainTakeoverAuditor) LoadZone(zone string, records []Record) error {
	return errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Resolve(name string) (Chain, error) {
	return Chain{}, errNotImplemented
}

func (a *SubdomainTakeoverAuditor) SetProvider(provider string, suffixes []string, markers []string) error {
	return errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Audit(name string) (Finding, error) {
	return Finding{}, errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Scan() (Report, error) {
	return Report{}, errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Explain(name string) (Trace, error) {
	return Trace{}, errNotImplemented
}

func (a *SubdomainTakeoverAuditor) SetBudget(b Budget) error {
	return errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Suppress(name, reason string) error {
	return errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *SubdomainTakeoverAuditor) Restore(data []byte) error {
	return errNotImplemented
}
