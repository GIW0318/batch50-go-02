package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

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

const (
	entryOverhead   = 64
	snapshotMagic   = "gsb/sitemap-index-splitter"
	snapshotVersion = 1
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
	mu         sync.Mutex
	limits     SitemapLimits
	entries    []SitemapEntry
	registered map[string]struct{}
	files      []SitemapFile
	index      []string
	split      bool
}

func NewSitemapIndexSplitter(limits SitemapLimits) *SitemapIndexSplitter {
	return &SitemapIndexSplitter{
		limits:     limits,
		registered: make(map[string]struct{}),
	}
}

func (s *SitemapIndexSplitter) Add(url string, lastModified time.Time, priority float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !validLimits(s.limits) {
		return ErrInvalidLimits
	}
	if strings.TrimSpace(url) == "" {
		return ErrBlankURL
	}
	if s.registered == nil {
		s.rebuildRegisteredLocked()
	}
	if _, ok := s.registered[url]; ok {
		return ErrDuplicateURL
	}
	if len(s.entries) >= s.limits.MaxEntries {
		return ErrEntryLimit
	}

	s.entries = append(s.entries, SitemapEntry{
		URL:          url,
		LastModified: lastModified,
		Priority:     priority,
	})
	s.registered[url] = struct{}{}

	if s.split {
		s.files = nil
		s.index = nil
		s.split = false
	}
	return nil
}

func (s *SitemapIndexSplitter) Remove(url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.registered == nil {
		s.rebuildRegisteredLocked()
	}
	if _, ok := s.registered[url]; !ok {
		return ErrUnknownEntry
	}

	for i := range s.entries {
		if s.entries[i].URL != url {
			continue
		}
		copy(s.entries[i:], s.entries[i+1:])
		s.entries[len(s.entries)-1] = SitemapEntry{}
		s.entries = s.entries[:len(s.entries)-1]
		break
	}
	delete(s.registered, url)

	if s.split {
		s.removeFromSplitLocked(url)
	}
	return nil
}

func (s *SitemapIndexSplitter) EntryCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func (s *SitemapIndexSplitter) Plan() (SplitReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !validLimits(s.limits) {
		return SplitReport{}, ErrInvalidLimits
	}
	return buildSplitPlan(s.entries, s.limits).report, nil
}

func (s *SitemapIndexSplitter) Split() (SplitReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !validLimits(s.limits) {
		return SplitReport{}, ErrInvalidLimits
	}

	plan := buildSplitPlan(s.entries, s.limits)
	if plan.report.FileCount > s.limits.MaxFiles {
		return SplitReport{}, ErrFileLimit
	}

	s.files = plan.files
	s.index = plan.index
	s.split = true
	return plan.report, nil
}

func (s *SitemapIndexSplitter) Validate() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.split || len(s.files) == 0 || len(s.index) == 0 {
		return ErrNotSplit
	}

	byName := make(map[string]int, len(s.files))
	for i := range s.files {
		byName[s.files[i].Name] = i
	}

	for i := range s.files {
		child := &s.files[i]
		if child.Parent == "" {
			continue
		}
		parentPos, ok := byName[child.Parent]
		if !ok {
			return fmt.Errorf("sitemap file %s has missing parent %s", child.Name, child.Parent)
		}
		parent := &s.files[parentPos]
		if child.LastModified.After(parent.LastModified) {
			return fmt.Errorf("%w: %s is newer than parent %s", ErrIndexModifiedTooNew, child.Name, parent.Name)
		}
	}
	return nil
}

func (s *SitemapIndexSplitter) Index() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.index...)
}

func (s *SitemapIndexSplitter) FileCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.files)
}

func (s *SitemapIndexSplitter) Files() []SitemapFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneFiles(s.files)
}

func (s *SitemapIndexSplitter) FileEntries(name string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(name) == "" {
		return nil, ErrUnknownFile
	}
	for i := range s.files {
		if s.files[i].Name == name {
			return append([]string(nil), s.files[i].URLs...), nil
		}
	}
	return nil, ErrUnknownFile
}

func (s *SitemapIndexSplitter) Stamp(name string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(name) == "" {
		return ErrUnknownFile
	}
	for i := range s.files {
		if s.files[i].Name == name {
			s.files[i].LastModified = at
			return nil
		}
	}
	return ErrUnknownFile
}

type snapshotPayload struct {
	Version int            `json:"version"`
	Limits  SitemapLimits  `json:"limits"`
	Entries []SitemapEntry `json:"entries"`
	Files   []SitemapFile  `json:"files"`
	Index   []string       `json:"index"`
	Split   bool           `json:"split"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

func (s *SitemapIndexSplitter) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		Version: snapshotVersion,
		Limits:  s.limits,
		Entries: append([]SitemapEntry(nil), s.entries...),
		Files:   cloneFiles(s.files),
		Index:   append([]string(nil), s.index...),
		Split:   s.split,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	env := snapshotEnvelope{
		Magic:    snapshotMagic,
		Payload:  raw,
		Checksum: hex.EncodeToString(sum[:]),
	}
	return json.Marshal(env)
}

func (s *SitemapIndexSplitter) Restore(data []byte) error {
	var env snapshotEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return ErrBadSnapshot
	}
	if env.Magic != snapshotMagic || len(env.Payload) == 0 || env.Checksum == "" {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(env.Payload)
	if env.Checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion || !validSnapshotPayload(&payload) {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.limits = payload.Limits
	s.entries = append([]SitemapEntry(nil), payload.Entries...)
	s.files = cloneFiles(payload.Files)
	s.index = append([]string(nil), payload.Index...)
	s.split = payload.Split
	s.rebuildRegisteredLocked()
	return nil
}

type entryGroup struct {
	entries []SitemapEntry
	bytes   int
}

type splitPlan struct {
	report SplitReport
	files  []SitemapFile
	index  []string
}

type indexBuilder struct {
	files    []SitemapFile
	index    []string
	byName   map[string]int
	sequence int
}

func buildSplitPlan(entries []SitemapEntry, limits SitemapLimits) splitPlan {
	groups := groupEntries(entries, limits)
	dataNames := make([]string, 0, len(groups))
	report := SplitReport{
		FileCount: len(groups),
		URLCount:  len(entries),
	}

	builder := indexBuilder{
		files:  make([]SitemapFile, 0, len(groups)),
		byName: make(map[string]int, len(groups)),
	}
	for i := range groups {
		group := &groups[i]
		name := fmt.Sprintf("sitemap-%05d.xml", i+1)
		urls := make([]string, 0, len(group.entries))
		var modified time.Time
		for _, entry := range group.entries {
			urls = append(urls, entry.URL)
			if entry.LastModified.After(modified) {
				modified = entry.LastModified
			}
		}
		pos := len(builder.files)
		builder.files = append(builder.files, SitemapFile{
			Name:         name,
			Level:        0,
			URLs:         urls,
			Bytes:        group.bytes,
			LastModified: modified,
		})
		builder.byName[name] = pos
		dataNames = append(dataNames, name)
		report.TotalBytes += group.bytes

		if len(group.entries) == 1 && group.bytes > limits.MaxBytesPerFile {
			report.Notes = append(report.Notes, fmt.Sprintf(
				"%s: url %q uses %d bytes and exceeds MaxBytesPerFile=%d; it occupies its own file",
				name, group.entries[0].URL, group.bytes, limits.MaxBytesPerFile,
			))
		}
	}

	levels := indexLevelsNeeded(len(dataNames), limits.IndexEntriesPerFile, limits.MaxIndexDepth)
	if levels <= limits.MaxIndexDepth {
		current := dataNames
		for level := 1; level < levels; level++ {
			current = builder.addIndexLevel(level, current, limits.IndexEntriesPerFile)
		}
		builder.addIndex(levels, current)
	} else {
		builder.addFlattenedIndexes(dataNames, limits)
	}

	report.IndexCount = len(builder.index)
	if len(builder.index) > 0 {
		report.Depth = builder.files[builder.byName[builder.index[len(builder.index)-1]]].Level
	}
	return splitPlan{
		report: report,
		files:  builder.files,
		index:  builder.index,
	}
}

func groupEntries(entries []SitemapEntry, limits SitemapLimits) []entryGroup {
	groups := make([]entryGroup, 0)
	current := entryGroup{}
	flush := func() {
		if len(current.entries) == 0 {
			return
		}
		groups = append(groups, current)
		current = entryGroup{}
	}

	for _, entry := range entries {
		size := len(entry.URL) + entryOverhead
		if len(current.entries) > 0 {
			overCount := len(current.entries) >= limits.MaxURLsPerFile
			overBytes := size > limits.MaxBytesPerFile ||
				current.bytes > limits.MaxBytesPerFile-size
			if overCount || overBytes {
				flush()
			}
		}

		current.entries = append(current.entries, entry)
		current.bytes += size
		if size > limits.MaxBytesPerFile ||
			len(current.entries) >= limits.MaxURLsPerFile ||
			current.bytes >= limits.MaxBytesPerFile {
			flush()
		}
	}
	flush()
	return groups
}

func indexLevelsNeeded(fileCount, fanout, maxDepth int) int {
	if fileCount <= fanout {
		return 1
	}
	levels := 1
	nodes := fileCount
	for nodes > fanout {
		if levels >= maxDepth {
			return maxDepth + 1
		}
		nodes = (nodes + fanout - 1) / fanout
		levels++
	}
	return levels
}

func (b *indexBuilder) addFlattenedIndexes(dataNames []string, limits SitemapLimits) {
	if limits.MaxIndexDepth == 1 {
		b.addIndex(1, dataNames)
		return
	}

	current := dataNames
	for level := 1; level < limits.MaxIndexDepth; level++ {
		current = b.addIndexLevel(level, current, limits.IndexEntriesPerFile)
	}
	b.addIndex(limits.MaxIndexDepth, current)
}

func (b *indexBuilder) addIndexLevel(level int, children []string, fanout int) []string {
	names := make([]string, 0, (len(children)+fanout-1)/fanout)
	for start := 0; start < len(children); start += fanout {
		end := start + fanout
		if end > len(children) {
			end = len(children)
		}
		names = append(names, b.addIndex(level, children[start:end]))
	}
	return names
}

func (b *indexBuilder) addIndex(level int, children []string) string {
	b.sequence++
	name := fmt.Sprintf("sitemap-index-%04d.xml", b.sequence)
	var modified time.Time
	for _, childName := range children {
		child := b.files[b.byName[childName]]
		if child.LastModified.After(modified) {
			modified = child.LastModified
		}
	}

	pos := len(b.files)
	urls := append([]string(nil), children...)
	b.files = append(b.files, SitemapFile{
		Name:         name,
		Level:        level,
		URLs:         urls,
		LastModified: modified,
	})
	b.byName[name] = pos
	b.index = append(b.index, name)
	for _, childName := range children {
		childPos := b.byName[childName]
		b.files[childPos].Parent = name
	}
	return name
}

func validLimits(limits SitemapLimits) bool {
	return limits.MaxURLsPerFile > 0 &&
		limits.MaxBytesPerFile > 0 &&
		limits.MaxEntries > 0 &&
		limits.MaxFiles > 0 &&
		limits.MaxIndexDepth > 0 &&
		limits.IndexEntriesPerFile > 0
}

func (s *SitemapIndexSplitter) rebuildRegisteredLocked() {
	s.registered = make(map[string]struct{}, len(s.entries))
	for _, entry := range s.entries {
		s.registered[entry.URL] = struct{}{}
	}
}

func cloneFiles(files []SitemapFile) []SitemapFile {
	if files == nil {
		return nil
	}
	out := make([]SitemapFile, len(files))
	for i := range files {
		out[i] = files[i]
		out[i].URLs = append([]string(nil), files[i].URLs...)
	}
	return out
}

func validSnapshotPayload(payload *snapshotPayload) bool {
	seenEntries := make(map[string]struct{}, len(payload.Entries))
	for _, entry := range payload.Entries {
		if strings.TrimSpace(entry.URL) == "" {
			return false
		}
		if _, ok := seenEntries[entry.URL]; ok {
			return false
		}
		seenEntries[entry.URL] = struct{}{}
	}

	seenFiles := make(map[string]int, len(payload.Files))
	for i := range payload.Files {
		file := &payload.Files[i]
		if strings.TrimSpace(file.Name) == "" || file.Level < 0 {
			return false
		}
		if _, ok := seenFiles[file.Name]; ok {
			return false
		}
		seenFiles[file.Name] = i
	}

	if !payload.Split {
		return len(payload.Files) == 0 && len(payload.Index) == 0
	}
	if len(payload.Files) == 0 || len(payload.Index) == 0 {
		return false
	}

	seenIndex := make(map[string]struct{}, len(payload.Index))
	for _, name := range payload.Index {
		pos, ok := seenFiles[name]
		if !ok || payload.Files[pos].Level == 0 {
			return false
		}
		if _, ok := seenIndex[name]; ok {
			return false
		}
		seenIndex[name] = struct{}{}
	}
	if len(seenIndex) != len(payload.Index) {
		return false
	}

	dataSeen := false
	for i := range payload.Files {
		file := &payload.Files[i]
		if file.Level == 0 {
			if dataSeen {
				return false
			}
			continue
		}
		dataSeen = true
		if file.Parent == "" {
			continue
		}
		parentPos, ok := seenFiles[file.Parent]
		if !ok || payload.Files[parentPos].Level <= file.Level {
			return false
		}
	}
	return true
}

func (s *SitemapIndexSplitter) removeFromSplitLocked(url string) {
	entryModified := make(map[string]time.Time, len(s.entries))
	for _, entry := range s.entries {
		entryModified[entry.URL] = entry.LastModified
	}

	for filePos := range s.files {
		if s.files[filePos].Level != 0 {
			continue
		}
		urlPos := -1
		for i, registered := range s.files[filePos].URLs {
			if registered == url {
				urlPos = i
				break
			}
		}
		if urlPos < 0 {
			continue
		}

		file := &s.files[filePos]
		copy(file.URLs[urlPos:], file.URLs[urlPos+1:])
		file.URLs[len(file.URLs)-1] = ""
		file.URLs = file.URLs[:len(file.URLs)-1]

		file.Bytes = 0
		var modified time.Time
		for _, remaining := range file.URLs {
			file.Bytes += len(remaining) + entryOverhead
			if at, ok := entryModified[remaining]; ok && at.After(modified) {
				modified = at
			}
		}
		file.LastModified = modified

		if len(file.URLs) > 0 {
			if file.Parent != "" {
				s.refreshParentsLocked(file.Parent)
			}
			return
		}

		parent := file.Parent
		name := file.Name
		copy(s.files[filePos:], s.files[filePos+1:])
		s.files[len(s.files)-1] = SitemapFile{}
		s.files = s.files[:len(s.files)-1]
		s.removeChildReferenceLocked(parent, name)
		return
	}
}

func (s *SitemapIndexSplitter) removeChildReferenceLocked(parentName, childName string) {
	if parentName == "" {
		return
	}
	parentPos := s.findFileLocked(parentName)
	if parentPos < 0 {
		return
	}

	parent := &s.files[parentPos]
	for i, child := range parent.URLs {
		if child != childName {
			continue
		}
		copy(parent.URLs[i:], parent.URLs[i+1:])
		parent.URLs[len(parent.URLs)-1] = ""
		parent.URLs = parent.URLs[:len(parent.URLs)-1]
		break
	}

	if len(parent.URLs) > 0 {
		s.refreshParentsLocked(parentName)
		return
	}

	grandParent := parent.Parent
	name := parent.Name
	copy(s.files[parentPos:], s.files[parentPos+1:])
	s.files[len(s.files)-1] = SitemapFile{}
	s.files = s.files[:len(s.files)-1]
	for i, indexName := range s.index {
		if indexName == name {
			copy(s.index[i:], s.index[i+1:])
			s.index[len(s.index)-1] = ""
			s.index = s.index[:len(s.index)-1]
			break
		}
	}
	if len(s.index) == 0 {
		s.split = false
	}
	s.removeChildReferenceLocked(grandParent, name)
}

func (s *SitemapIndexSplitter) refreshParentsLocked(name string) {
	for name != "" {
		pos := s.findFileLocked(name)
		if pos < 0 {
			return
		}
		var modified time.Time
		for _, childName := range s.files[pos].URLs {
			childPos := s.findFileLocked(childName)
			if childPos >= 0 && s.files[childPos].LastModified.After(modified) {
				modified = s.files[childPos].LastModified
			}
		}
		s.files[pos].LastModified = modified
		name = s.files[pos].Parent
	}
}

func (s *SitemapIndexSplitter) findFileLocked(name string) int {
	for i := range s.files {
		if s.files[i].Name == name {
			return i
		}
	}
	return -1
}
