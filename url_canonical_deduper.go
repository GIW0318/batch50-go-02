package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrEmptyURL          = errors.New("url is required")
	ErrUnsupportedScheme = errors.New("scheme is not supported")
	ErrMissingHost       = errors.New("url has no host")
	ErrQueueFull         = errors.New("pending queue is full")
	ErrHostQuota         = errors.New("host quota reached")
	ErrAliasCycle        = errors.New("alias cycle detected")
	ErrInvalidRules      = errors.New("invalid canonical rules")
	ErrInvalidQuota      = errors.New("quota must be positive")
	ErrBlankHost         = errors.New("host is required")
	ErrBadSnapshot       = errors.New("invalid deduper snapshot")
)

// Rules 控制归一化口径。
type Rules struct {
	TrackingParams []string
	KeepFragment   bool
	MaxAliasDepth  int
}

// Config 是入队与摘要的静态配置。
type Config struct {
	Rules        Rules
	MaxQueue     int
	DefaultQuota int
}

// Canonical 是一条归一化结果。
type Canonical struct {
	Scheme   string
	Host     string
	Path     string
	Query    string
	Fragment string
	Text     string
}

// Stats 是去重队列的计数快照。
type Stats struct {
	Queued     int
	Dequeued   int
	Distinct   int
	Duplicates int
	Aliases    int
	Hosts      int
}

type UrlCanonicalDeduper struct {
	cfg Config
}

func NewUrlCanonicalDeduper(cfg Config) *UrlCanonicalDeduper {
	return &UrlCanonicalDeduper{cfg: cfg}
}

func (d *UrlCanonicalDeduper) Canonical(raw string) (Canonical, error) {
	return Canonical{}, errNotImplemented
}

func (d *UrlCanonicalDeduper) Fingerprint(raw string) (string, error) {
	return "", errNotImplemented
}

func (d *UrlCanonicalDeduper) Add(raw string, priority int) (bool, error) {
	return false, errNotImplemented
}

func (d *UrlCanonicalDeduper) Alias(from, to string) error {
	return errNotImplemented
}

func (d *UrlCanonicalDeduper) Resolve(raw string) (string, error) {
	return "", errNotImplemented
}

func (d *UrlCanonicalDeduper) Next(budget int) []string {
	return nil
}

func (d *UrlCanonicalDeduper) SetRules(r Rules) error {
	return errNotImplemented
}

func (d *UrlCanonicalDeduper) SetHostQuota(host string, n int) error {
	return errNotImplemented
}

func (d *UrlCanonicalDeduper) Stats() Stats {
	return Stats{}
}

func (d *UrlCanonicalDeduper) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (d *UrlCanonicalDeduper) Restore(data []byte) error {
	return errNotImplemented
}
