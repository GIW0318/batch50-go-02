package task

import (
	"errors"
	"net/netip"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	ResultPass      = "pass"
	ResultFail      = "fail"
	ResultNone      = "none"
	ResultTempError = "temperror"
	ResultPermError = "permerror"
)

const (
	ActionAccept     = "accept"
	ActionQuarantine = "quarantine"
	ActionReject     = "reject"
	ActionDefer      = "defer"
)

type AlignMode string

const (
	AlignRelaxed AlignMode = "relaxed"
	AlignStrict  AlignMode = "strict"
)

var (
	ErrInvalidMessage   = errors.New("invalid message")
	ErrBudgetExhausted  = errors.New("query budget exhausted")
	ErrUnknownAlignMode = errors.New("unknown alignment mode")
	ErrBadSnapshot      = errors.New("invalid snapshot")
)

type AlignerConfig struct {
	IncludeLimit    int
	RedirectLimit   int
	TotalQueryLimit int
	SamplingPercent int
}

type BudgetState struct {
	IncludeQueries  int
	RedirectQueries int
	EmptyResponses  int
	TotalQueries    int
	Exhausted       bool
}

type Message struct {
	ID       string
	From     string
	Envelope string
	RemoteIP netip.Addr
	Headers  map[string][]string
	Body     []byte
}

type RecordSet struct {
	TXT   map[string][]string
	Addrs map[string][]netip.Addr
	Reply map[string]string
}

type SPFResult struct {
	Result  string
	Domain  string
	Queries int
	Empty   int
}

type DKIMResult struct {
	Domain     string
	Selector   string
	Result     string
	Canonical  string
	BodyLength int
}

type DMARCResult struct {
	Result  string
	Policy  string
	Aligned bool
	Sampled bool
}

type Verdict struct {
	MessageID string
	Action    string
	Reason    string
	SPF       SPFResult
	DKIM      []DKIMResult
	DMARC     DMARCResult
	Budget    BudgetState
	Decided   bool
}

type EmailAuthAligner struct {
	cfg      AlignerConfig
	now      time.Time
	records  RecordSet
	budget   BudgetState
	verdicts map[string]Verdict
}

func NewEmailAuthAligner(cfg AlignerConfig) *EmailAuthAligner {
	return &EmailAuthAligner{cfg: cfg}
}

func (a *EmailAuthAligner) SetNow(now time.Time) {
	a.now = now
}

func (a *EmailAuthAligner) SetRecords(records RecordSet) {
	a.records = records
}

func (a *EmailAuthAligner) Evaluate(msg Message, records RecordSet) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (a *EmailAuthAligner) CheckSPF(ip netip.Addr, domain string) SPFResult {
	return SPFResult{}
}

func (a *EmailAuthAligner) CheckDKIM(msg Message) []DKIMResult {
	return nil
}

func (a *EmailAuthAligner) CheckDMARC(fromDomain, spfDomain, dkimDomain string) DMARCResult {
	return DMARCResult{}
}

func (a *EmailAuthAligner) Align(orgDomain, fromDomain string, mode AlignMode) bool {
	return false
}

func (a *EmailAuthAligner) Budget() BudgetState {
	return BudgetState{}
}

func (a *EmailAuthAligner) ResetBudget() {
}

func (a *EmailAuthAligner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *EmailAuthAligner) Restore(data []byte) error {
	return errNotImplemented
}
