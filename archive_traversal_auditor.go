package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

const (
	EntryKindFile    = "file"
	EntryKindDir     = "dir"
	EntryKindSymlink = "symlink"
)

type Reason string

const (
	ReasonOK            Reason = "ok"
	ReasonAbsolute      Reason = "absolute"
	ReasonDriveLetter   Reason = "drive_letter"
	ReasonBackslash     Reason = "backslash"
	ReasonTrailingDot   Reason = "trailing_dot"
	ReasonTraversal     Reason = "traversal"
	ReasonSymlinkEscape Reason = "symlink_escape"
	ReasonSymlinkChain  Reason = "symlink_chain"
	ReasonDuplicate     Reason = "duplicate"
)

var (
	ErrBlankArchiveID   = errors.New("archive id is required")
	ErrNoEntries        = errors.New("archive has no entries")
	ErrEntryLimit       = errors.New("archive entry limit exceeded")
	ErrByteBudget       = errors.New("uncompressed byte budget exceeded")
	ErrRatioBudget      = errors.New("compression ratio budget exceeded")
	ErrBadLimit         = errors.New("invalid archive limit")
	ErrBadName          = errors.New("entry name is not allowed")
	ErrTraversal        = errors.New("entry escapes archive root")
	ErrUnknownArchive   = errors.New("archive not found")
	ErrUnknownEntry     = errors.New("entry not found")
	ErrNotAudited       = errors.New("archive has not been audited")
	ErrAlreadyCommitted = errors.New("archive already committed")
	ErrBadPlan          = errors.New("commit plan is empty")
	ErrBadSnapshot      = errors.New("invalid archive snapshot")
)

type Entry struct {
	Name           string
	Kind           string
	Size           int64
	CompressedSize int64
	LinkTarget     string
}

type Limits struct {
	MaxEntries int
	MaxBytes   int64
	MaxRatio   float64
}

type Budget struct {
	MaxEntries int
	MaxBytes   int64
	MaxRatio   float64
}

type Verdict struct {
	Name       string
	Normalized string
	Allowed    bool
	Reason     Reason
}

type Report struct {
	ArchiveID  string
	Entries    []Verdict
	Allowed    int
	Rejected   int
	TotalBytes int64
	Ratio      float64
	Committed  bool
}

type archiveState struct {
	id        string
	entries   []Entry
	limits    Limits
	report    Report
	verdicts  map[string]Verdict
	audited   bool
	committed bool
}

type ArchiveTraversalAuditor struct {
	mu       sync.Mutex
	budget   Budget
	archives map[string]*archiveState
	current  string
}

func NewArchiveTraversalAuditor(defaults Budget) *ArchiveTraversalAuditor {
	return &ArchiveTraversalAuditor{
		budget:   defaults,
		archives: make(map[string]*archiveState),
	}
}

func isDriveLetter(name string) bool {
	if len(name) < 2 || name[1] != ':' {
		return false
	}
	c := name[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// normalizeName performs purely lexical normalization. It returns the
// cleaned path, the rejection reason (when err is ErrBadName), and an error.
func normalizeName(name string) (string, Reason, error) {
	if name == "" {
		return "", ReasonBackslash, ErrBadName
	}
	if strings.ContainsRune(name, '\\') {
		return "", ReasonBackslash, ErrBadName
	}
	if strings.HasPrefix(name, "/") {
		return "", ReasonAbsolute, ErrBadName
	}
	if isDriveLetter(name) {
		return "", ReasonDriveLetter, ErrBadName
	}
	segments := strings.Split(name, "/")
	last := ""
	for _, seg := range segments {
		if seg != "" {
			last = seg
		}
	}
	if last != "." && last != ".." && strings.HasSuffix(last, ".") {
		return "", ReasonTrailingDot, ErrBadName
	}
	var stack []string
	for _, seg := range segments {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(stack) == 0 {
				return "", ReasonTraversal, ErrTraversal
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, seg)
		}
	}
	return strings.Join(stack, "/"), ReasonOK, nil
}

func (a *ArchiveTraversalAuditor) Normalize(name string) (string, error) {
	normalized, _, err := normalizeName(name)
	return normalized, err
}

// resolveLinkTarget lexically resolves a symlink target relative to the
// directory of the link itself. It reports whether the result stays within
// the archive root, along with the resolved path.
func resolveLinkTarget(linkDir, target string) (string, bool) {
	if target == "" {
		return "", true
	}
	if strings.ContainsRune(target, '\\') || strings.HasPrefix(target, "/") || isDriveLetter(target) {
		return "", false
	}
	var stack []string
	if linkDir != "" {
		stack = append(stack, strings.Split(linkDir, "/")...)
	}
	for _, seg := range strings.Split(target, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(stack) == 0 {
				return "", false
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, seg)
		}
	}
	return strings.Join(stack, "/"), true
}

func linkDirOf(normalized string) string {
	idx := strings.LastIndex(normalized, "/")
	if idx < 0 {
		return ""
	}
	return normalized[:idx]
}

func evaluateEntry(entry Entry, symlinks map[string]bool) Verdict {
	verdict := Verdict{Name: entry.Name}
	normalized, reason, err := normalizeName(entry.Name)
	if err != nil {
		verdict.Reason = reason
		return verdict
	}
	verdict.Normalized = normalized
	if entry.Kind == EntryKindSymlink {
		resolved, within := resolveLinkTarget(linkDirOf(normalized), entry.LinkTarget)
		if !within {
			verdict.Reason = ReasonSymlinkEscape
			return verdict
		}
		if symlinks[resolved] {
			verdict.Reason = ReasonSymlinkChain
			return verdict
		}
	}
	verdict.Allowed = true
	verdict.Reason = ReasonOK
	return verdict
}

func positiveMin(a, b int64) int64 {
	switch {
	case a <= 0:
		return b
	case b <= 0:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

func validLimits(maxEntries int, maxBytes int64, maxRatio float64) bool {
	return maxEntries >= 0 && maxBytes >= 0 && maxRatio >= 0
}

func (a *ArchiveTraversalAuditor) OpenArchive(id string, entries []Entry, limits Limits) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(id) == "" {
		return ErrBlankArchiveID
	}
	if len(entries) == 0 {
		return ErrNoEntries
	}
	if !validLimits(limits.MaxEntries, limits.MaxBytes, limits.MaxRatio) {
		return ErrBadLimit
	}

	maxEntries := int(positiveMin(int64(limits.MaxEntries), int64(a.budget.MaxEntries)))
	maxBytes := positiveMin(limits.MaxBytes, a.budget.MaxBytes)
	maxRatio := positiveMinFloat(limits.MaxRatio, a.budget.MaxRatio)

	if maxEntries > 0 && len(entries) > maxEntries {
		return ErrEntryLimit
	}

	seen := make(map[string]bool, len(entries))
	var totalSize, totalCompressed int64
	for _, entry := range entries {
		key := entry.Name
		if normalized, _, err := normalizeName(entry.Name); err == nil {
			key = normalized
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		totalSize += entry.Size
		totalCompressed += entry.CompressedSize
		if entry.CompressedSize <= 0 {
			return ErrRatioBudget
		}
	}
	if maxBytes > 0 && totalSize > maxBytes {
		return ErrByteBudget
	}
	if maxRatio > 0 && float64(totalSize) > maxRatio*float64(totalCompressed) {
		return ErrRatioBudget
	}

	state := &archiveState{
		id:       id,
		entries:  append([]Entry(nil), entries...),
		limits:   limits,
		verdicts: make(map[string]Verdict),
	}
	a.archives[id] = state
	a.current = id
	return nil
}

func positiveMinFloat(a, b float64) float64 {
	switch {
	case a <= 0:
		return b
	case b <= 0:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

func (a *ArchiveTraversalAuditor) Check(entry Entry) (Verdict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var symlinks map[string]bool
	if state, ok := a.archives[a.current]; ok {
		symlinks = symlinkIndex(state.entries)
	}
	return evaluateEntry(entry, symlinks), nil
}

func symlinkIndex(entries []Entry) map[string]bool {
	index := make(map[string]bool)
	for _, entry := range entries {
		if entry.Kind != EntryKindSymlink {
			continue
		}
		if normalized, _, err := normalizeName(entry.Name); err == nil {
			index[normalized] = true
		}
	}
	return index
}

func (a *ArchiveTraversalAuditor) Audit() (Report, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	state, ok := a.archives[a.current]
	if !ok || state == nil {
		return Report{}, ErrUnknownArchive
	}
	if !state.audited {
		symlinks := symlinkIndex(state.entries)
		seen := make(map[string]bool, len(state.entries))
		report := Report{ArchiveID: state.id}
		var totalCompressed int64
		for _, entry := range state.entries {
			verdict := evaluateEntry(entry, symlinks)
			key := verdict.Normalized
			if verdict.Normalized == "" && !verdict.Allowed {
				key = "raw:" + entry.Name
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			report.Entries = append(report.Entries, verdict)
			if verdict.Normalized != "" {
				if _, ok := state.verdicts[verdict.Normalized]; !ok {
					state.verdicts[verdict.Normalized] = verdict
				}
			}
			if _, ok := state.verdicts[entry.Name]; !ok {
				state.verdicts[entry.Name] = verdict
			}
			if verdict.Allowed {
				report.Allowed++
			} else {
				report.Rejected++
			}
			report.TotalBytes += entry.Size
			totalCompressed += entry.CompressedSize
		}
		if totalCompressed > 0 {
			report.Ratio = float64(report.TotalBytes) / float64(totalCompressed)
		}
		sort.SliceStable(report.Entries, func(i, j int) bool {
			return report.Entries[i].Normalized < report.Entries[j].Normalized
		})
		state.report = report
		state.audited = true
	}
	return copyReport(state.report, state.committed), nil
}

func copyReport(report Report, committed bool) Report {
	out := report
	out.Committed = committed
	out.Entries = append([]Verdict(nil), report.Entries...)
	return out
}

func (a *ArchiveTraversalAuditor) Explain(name string) (Reason, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	state, ok := a.archives[a.current]
	if !ok || state == nil || !state.audited {
		return "", ErrNotAudited
	}
	normalized, _, err := normalizeName(name)
	if err != nil {
		verdict, ok := state.verdicts[name]
		if !ok {
			return "", ErrUnknownEntry
		}
		return verdict.Reason, nil
	}
	verdict, ok := state.verdicts[normalized]
	if !ok {
		return "", ErrUnknownEntry
	}
	return verdict.Reason, nil
}

func (a *ArchiveTraversalAuditor) SetBudget(b Budget) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !validLimits(b.MaxEntries, b.MaxBytes, b.MaxRatio) {
		return ErrBadLimit
	}
	a.budget = b
	return nil
}

func (a *ArchiveTraversalAuditor) Commit(plan []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	state, ok := a.archives[a.current]
	if !ok || state == nil {
		return ErrUnknownArchive
	}
	if !state.audited {
		return ErrNotAudited
	}
	if state.committed {
		return ErrAlreadyCommitted
	}
	if len(plan) == 0 {
		return ErrBadPlan
	}
	for _, name := range plan {
		normalized, _, err := normalizeName(name)
		if err != nil {
			return ErrUnknownEntry
		}
		verdict, ok := state.verdicts[normalized]
		if !ok || !verdict.Allowed {
			return ErrUnknownEntry
		}
	}
	state.committed = true
	return nil
}

func (a *ArchiveTraversalAuditor) Sweep() int {
	a.mu.Lock()
	defer a.mu.Unlock()

	removed := 0
	for id, state := range a.archives {
		if state.committed {
			delete(a.archives, id)
			removed++
			if a.current == id {
				a.current = ""
			}
		}
	}
	return removed
}

type archiveSnapshot struct {
	ID        string  `json:"id"`
	Entries   []Entry `json:"entries"`
	Limits    Limits  `json:"limits"`
	Report    Report  `json:"report"`
	Audited   bool    `json:"audited"`
	Committed bool    `json:"committed"`
}

type snapshotDoc struct {
	Budget   Budget            `json:"budget"`
	Current  string            `json:"current"`
	Archives []archiveSnapshot `json:"archives"`
}

func (a *ArchiveTraversalAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	doc := snapshotDoc{
		Budget:   a.budget,
		Current:  a.current,
		Archives: make([]archiveSnapshot, 0, len(a.archives)),
	}
	for _, state := range a.archives {
		report := state.report
		report.Committed = state.committed
		report.Entries = append([]Verdict(nil), state.report.Entries...)
		doc.Archives = append(doc.Archives, archiveSnapshot{
			ID:        state.id,
			Entries:   append([]Entry(nil), state.entries...),
			Limits:    state.limits,
			Report:    report,
			Audited:   state.audited,
			Committed: state.committed,
		})
	}
	return json.Marshal(doc)
}

func (a *ArchiveTraversalAuditor) Restore(data []byte) error {
	var doc snapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if !validLimits(doc.Budget.MaxEntries, doc.Budget.MaxBytes, doc.Budget.MaxRatio) {
		return ErrBadSnapshot
	}

	archives := make(map[string]*archiveState, len(doc.Archives))
	for _, snap := range doc.Archives {
		if strings.TrimSpace(snap.ID) == "" || len(snap.Entries) == 0 {
			return ErrBadSnapshot
		}
		if _, dup := archives[snap.ID]; dup {
			return ErrBadSnapshot
		}
		state := &archiveState{
			id:        snap.ID,
			entries:   append([]Entry(nil), snap.Entries...),
			limits:    snap.Limits,
			report:    snap.Report,
			verdicts:  make(map[string]Verdict, len(snap.Report.Entries)),
			audited:   snap.Audited,
			committed: snap.Committed,
		}
		state.report.Entries = append([]Verdict(nil), snap.Report.Entries...)
		for _, verdict := range state.report.Entries {
			if verdict.Normalized != "" {
				if _, ok := state.verdicts[verdict.Normalized]; !ok {
					state.verdicts[verdict.Normalized] = verdict
				}
			}
			if _, ok := state.verdicts[verdict.Name]; !ok {
				state.verdicts[verdict.Name] = verdict
			}
		}
		archives[snap.ID] = state
	}
	if doc.Current != "" {
		if _, ok := archives[doc.Current]; !ok {
			return ErrBadSnapshot
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.budget = doc.Budget
	a.archives = archives
	a.current = doc.Current
	return nil
}
