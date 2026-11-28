package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	DirectiveDefaultSrc  = "default-src"
	DirectiveScriptSrc   = "script-src"
	DirectiveStyleSrc    = "style-src"
	DirectiveImgSrc      = "img-src"
	DirectiveConnectSrc  = "connect-src"
	DirectiveFontSrc     = "font-src"
	DirectiveFrameSrc    = "frame-src"
	DirectiveObjectSrc   = "object-src"
	DirectiveMediaSrc    = "media-src"
	DirectiveWorkerSrc   = "worker-src"
	DirectiveManifestSrc = "manifest-src"
	DirectiveBaseURI     = "base-uri"
	DirectiveFormAction  = "form-action"
)

const (
	SourceKindSelf          = "self"
	SourceKindNone          = "none"
	SourceKindSchema        = "scheme"
	SourceKindHost          = "host"
	SourceKindNonce         = "nonce"
	SourceKindHash          = "hash"
	SourceKindStrictDynamic = "strict_dynamic"
)

var (
	ErrEmptyPolicy        = errors.New("policy is empty")
	ErrUnknownDirective   = errors.New("unknown directive")
	ErrDuplicateDirective = errors.New("duplicate directive")
	ErrUnknownSourceKind  = errors.New("unknown source kind")
	ErrSourceLimit        = errors.New("source limit reached")
	ErrPolicyLimit        = errors.New("policy limit reached")
	ErrPolicyExists       = errors.New("policy already merged")
	ErrNotLoaded          = errors.New("policy has not been loaded")
	ErrBadSource          = errors.New("source is malformed")
	ErrNonceInvalid       = errors.New("nonce is invalid")
	ErrHashInvalid        = errors.New("hash is invalid")
	ErrHashLimit          = errors.New("hash limit reached")
	ErrBadLimits          = errors.New("invalid evaluator limits")
	ErrBadSnapshot        = errors.New("invalid policy snapshot")
)

type Source struct {
	Raw    string
	Kind   string
	Scheme string
	Host   string
	Port   int
	Path   string
}

type Context struct {
	Nonce    string
	Hash     string
	HashKind string
}

type Policy struct {
	Name string
	Raw  string
}

type Verdict struct {
	Allowed    bool
	ReportOnly bool
	Violated   bool
	Reason     string
}

type Trace struct {
	Directive string
	Source    string
	Allowed   bool
	Matched   string
	Reason    string
}

type Limits struct {
	MaxSources  int
	MaxPolicies int
}

type CspDirectiveEvaluator struct {
	mu         sync.Mutex
	selfOrigin string
	limits     Limits
	enforcing  map[string][]Source
	reportOnly [][]Source
	merged     []Policy
	nonce      string
	hashes     map[string]map[string]bool
}

func NewCspDirectiveEvaluator(selfOrigin string) *CspDirectiveEvaluator {
	return &CspDirectiveEvaluator{
		selfOrigin: selfOrigin,
		hashes:     make(map[string]map[string]bool),
	}
}

func (e *CspDirectiveEvaluator) SetLimits(l Limits) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) Load(policy string) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) LoadReportOnly(policy string) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) Allows(directive, source string, ctx Context) (bool, error) {
	return false, errNotImplemented
}

func (e *CspDirectiveEvaluator) Effective(directive string) ([]Source, error) {
	return nil, errNotImplemented
}

func (e *CspDirectiveEvaluator) Merge(others []Policy) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) Violation(directive, source string, ctx Context) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (e *CspDirectiveEvaluator) SetNonce(n string) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) SetHashes(kind string, hashes []string) error {
	return errNotImplemented
}

func (e *CspDirectiveEvaluator) Explain(directive, source string) (Trace, error) {
	return Trace{}, errNotImplemented
}

func (e *CspDirectiveEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (e *CspDirectiveEvaluator) Restore(data []byte) error {
	return errNotImplemented
}
