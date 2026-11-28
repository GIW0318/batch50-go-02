package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidLimits       = errors.New("invalid sitemap limits")
	ErrBlankURL            = errors.New("sitemap url is required")
	ErrDuplicateURL        = errors.New("sitemap url already registered")
	ErrEntryLimit          = errors.New("sitemap entry limit reached")
	ErrFileLimit           = errors.New("sitemap file limit reached")
	ErrUnknownEntry        = errors.New("sitemap entry not found")
	ErrUnknownFile         = errors.New("sitemap file not found")
	ErrNotSplit            = errors.New("sitemap has not been split")
	ErrIndexModifiedTooNew = errors.New("child sitemap is newer than its index")
	ErrBadSnapshot         = errors.New("invalid sitemap snapshot")
)

// SitemapLimits carries the hard caps applied to a crawl URL list.
type SitemapLimits struct {
	MaxURLsPerFile      int
	MaxBytesPerFile     int
	MaxEntries          int
	MaxFiles            int
	MaxIndexDepth       int
	IndexEntriesPerFile int
}

// SitemapEntry is one registered URL together with its crawl hint.
type SitemapEntry struct {
	URL          string
	LastModified time.Time
	Priority     float64
}

// SitemapFile describes one emitted sitemap file. Level is the index depth of
// the file (0 for data files, 1 for the first index level, and so on).
type SitemapFile struct {
	Name         string
	Level        int
	Parent       string
	URLs         []string
	Bytes        int
	LastModified time.Time
}

// SplitReport summarizes a split plan. Notes carries per-file explanations for
// entries that could not follow the normal limits.
type SplitReport struct {
	FileCount  int
	IndexCount int
	URLCount   int
	TotalBytes int
	Depth      int
	Notes      []string
}

type SitemapIndexSplitter struct {
	mu      sync.Mutex
	limits  SitemapLimits
	entries []SitemapEntry
	files   []SitemapFile
	index   []string
}

func NewSitemapIndexSplitter(limits SitemapLimits) *SitemapIndexSplitter {
	return &SitemapIndexSplitter{limits: limits}
}

func (s *SitemapIndexSplitter) Add(url string, lastModified time.Time, priority float64) error {
	return errNotImplemented
}

func (s *SitemapIndexSplitter) Remove(url string) error {
	return errNotImplemented
}

func (s *SitemapIndexSplitter) EntryCount() int {
	return 0
}

func (s *SitemapIndexSplitter) Plan() (SplitReport, error) {
	return SplitReport{}, errNotImplemented
}

func (s *SitemapIndexSplitter) Split() (SplitReport, error) {
	return SplitReport{}, errNotImplemented
}

func (s *SitemapIndexSplitter) Validate() error {
	return errNotImplemented
}

func (s *SitemapIndexSplitter) Index() []string {
	return nil
}

func (s *SitemapIndexSplitter) FileCount() int {
	return 0
}

func (s *SitemapIndexSplitter) Files() []SitemapFile {
	return nil
}

func (s *SitemapIndexSplitter) FileEntries(name string) ([]string, error) {
	return nil, errNotImplemented
}

func (s *SitemapIndexSplitter) Stamp(name string, at time.Time) error {
	return errNotImplemented
}

func (s *SitemapIndexSplitter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *SitemapIndexSplitter) Restore(data []byte) error {
	return errNotImplemented
}
