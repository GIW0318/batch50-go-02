package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	KindEmail  = "email"
	KindPhone  = "phone"
	KindIDCard = "idcard"
)

var (
	ErrBlankDetector     = errors.New("detector name is required")
	ErrDuplicateDetector = errors.New("detector already registered")
	ErrUnknownKind       = errors.New("unknown detector kind")
	ErrBadPriority       = errors.New("detector priority must be positive")
	ErrBlankTenant       = errors.New("tenant id is required")
	ErrBlankValue        = errors.New("value is required")
	ErrTextTooLong       = errors.New("text exceeds length limit")
	ErrTooManySpans      = errors.New("too many spans in one text")
	ErrMarkerLimit       = errors.New("replacement marker limit reached")
	ErrBadSpan           = errors.New("span boundaries are invalid")
	ErrBadSnapshot       = errors.New("invalid pipeline snapshot")
)

// PipelineLimits bounds one pipeline instance. All caps are hard limits.
type PipelineLimits struct {
	MaxTextLen          int
	MaxSpansPerText     int
	MaxMarkersPerTenant int
}

// DetectorSpec is one registered fragment detector.
type DetectorSpec struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Priority int    `json:"priority"`
}

// Span is one detected fragment inside a text.
type Span struct {
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Kind     string `json:"kind"`
	Detector string `json:"detector"`
	Value    string `json:"value"`
}

// Marker is one stable replacement bound to one original value.
type Marker struct {
	Token string `json:"token"`
	Value string `json:"value"`
	Kind  string `json:"kind"`
}

// RedactionResult is the outcome of one redaction pass.
type RedactionResult struct {
	Text     string   `json:"text"`
	Spans    []Span   `json:"spans"`
	Tokens   []string `json:"tokens"`
	Redacted int      `json:"redacted"`
}

// PipelineStats is a monotonic counter block for one pipeline instance.
type PipelineStats struct {
	Texts    int
	Spans    int
	Redacted int
	Allowed  int
	Markers  int
}

// PiiRedactionPipeline detects fragments and rewrites them with stable markers.
type PiiRedactionPipeline struct {
	mu        sync.Mutex
	limits    PipelineLimits
	detectors []DetectorSpec
	allow     map[string]map[string]bool
	markers   map[string]map[string]string
	byToken   map[string]map[string]string
	stats     PipelineStats
}

func NewPiiRedactionPipeline(limits PipelineLimits) *PiiRedactionPipeline {
	return &PiiRedactionPipeline{
		limits:  limits,
		allow:   make(map[string]map[string]bool),
		markers: make(map[string]map[string]string),
		byToken: make(map[string]map[string]string),
	}
}

func (p *PiiRedactionPipeline) RegisterDetector(spec DetectorSpec) error {
	return errNotImplemented
}

func (p *PiiRedactionPipeline) Detectors() []DetectorSpec {
	return nil
}

func (p *PiiRedactionPipeline) Detect(text string) ([]Span, error) {
	return nil, errNotImplemented
}

func (p *PiiRedactionPipeline) Merge(spans []Span) []Span {
	return nil
}

func (p *PiiRedactionPipeline) Token(tenant, value string) (string, error) {
	return "", errNotImplemented
}

func (p *PiiRedactionPipeline) Redact(tenant, text string) (RedactionResult, error) {
	return RedactionResult{}, errNotImplemented
}

func (p *PiiRedactionPipeline) Allow(tenant, value string) error {
	return errNotImplemented
}

func (p *PiiRedactionPipeline) Allowed(tenant, value string) bool {
	return false
}

func (p *PiiRedactionPipeline) AllowList(tenant string) []string {
	return nil
}

func (p *PiiRedactionPipeline) Markers(tenant string) []Marker {
	return nil
}

func (p *PiiRedactionPipeline) ResetTenant(tenant string) error {
	return errNotImplemented
}

func (p *PiiRedactionPipeline) Stats() PipelineStats {
	return PipelineStats{}
}

func (p *PiiRedactionPipeline) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *PiiRedactionPipeline) Restore(data []byte) error {
	return errNotImplemented
}
