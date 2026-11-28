package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	ErrBadName           = errors.New("bad name")
	ErrBadPath           = errors.New("bad path")
	ErrBadPolicy         = errors.New("bad policy")
	ErrDuplicateTarget   = errors.New("duplicate target")
	ErrUnknownTarget     = errors.New("unknown target")
	ErrTooManyTargets    = errors.New("too many targets")
	ErrNotDue            = errors.New("rotation not due")
	ErrSymlinkTarget     = errors.New("symlink target")
	ErrParentReplaced    = errors.New("parent replaced")
	ErrModeMismatch      = errors.New("mode mismatch")
	ErrOwnerMismatch     = errors.New("owner mismatch")
	ErrStalePlan         = errors.New("stale plan")
	ErrNoPendingRotation = errors.New("no pending rotation")
	ErrBadSnapshot       = errors.New("bad snapshot")
)

// FenceConfig carries the registry limits.
type FenceConfig struct {
	MaxTargets int
}

// Policy is the rotation policy of one log file.
type Policy struct {
	MaxBytes int64
	MaxFiles int
	Mode     uint32
	UID      int
	GID      int
}

// FileMeta describes the on-disk metadata observed before rotation.
type FileMeta struct {
	Path          string
	IsSymlink     bool
	ParentChanged bool
	Mode          uint32
	UID           int
	GID           int
}

// RotationPlan is one prepared rotation.
type RotationPlan struct {
	Target   string
	From     string
	To       string
	Sequence int
	At       time.Time
}

type targetRecord struct {
	policy      Policy
	path        string
	seq         int
	pending     bool
	pendingFile string
	files       []string
	sizes       map[string]int64
	planned     map[int]int64
	parentInfo  os.FileInfo
	diskBacked  bool
}

// LogRotationFence validates and commits log rotations.
type LogRotationFence struct {
	mu      sync.RWMutex
	cfg     FenceConfig
	targets map[string]*targetRecord
}

func NewLogRotationFence(cfg FenceConfig) *LogRotationFence {
	return &LogRotationFence{cfg: cfg, targets: make(map[string]*targetRecord)}
}

func (f *LogRotationFence) Register(name, path string, policy Policy) error {
	if strings.TrimSpace(name) == "" {
		return ErrBadName
	}
	if !validPath(path) {
		return ErrBadPath
	}
	if !validPolicy(policy) {
		return ErrBadPolicy
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureTargets()
	if _, ok := f.targets[name]; ok {
		return ErrDuplicateTarget
	}
	if len(f.targets) >= f.cfg.MaxTargets {
		return ErrTooManyTargets
	}

	var parentInfo os.FileInfo
	if info, err := os.Stat(filepath.Dir(path)); err == nil {
		parentInfo = info
	}
	f.targets[name] = &targetRecord{
		policy:     policy,
		path:       path,
		sizes:      make(map[string]int64),
		planned:    make(map[int]int64),
		parentInfo: parentInfo,
	}
	return nil
}

func (f *LogRotationFence) Plan(name string, size int64, now time.Time) (RotationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.targets[name]
	if !ok {
		return RotationPlan{}, ErrUnknownTarget
	}
	if size < r.policy.MaxBytes {
		return RotationPlan{}, ErrNotDue
	}

	seq := r.seq + 1
	if r.planned == nil {
		r.planned = make(map[int]int64)
	}
	r.planned[seq] = size
	return RotationPlan{
		Target:   name,
		From:     r.path,
		To:       archivePath(r.path, seq),
		Sequence: seq,
		At:       now,
	}, nil
}

func (f *LogRotationFence) Validate(name string, meta FileMeta) error {
	f.mu.RLock()
	defer f.mu.RUnlock()
	r, ok := f.targets[name]
	if !ok {
		return ErrUnknownTarget
	}
	if meta.IsSymlink {
		return ErrSymlinkTarget
	}
	if meta.ParentChanged {
		return ErrParentReplaced
	}
	if meta.Mode&0o777 != r.policy.Mode&0o777 {
		return ErrModeMismatch
	}
	if meta.UID != r.policy.UID || meta.GID != r.policy.GID {
		return ErrOwnerMismatch
	}
	return nil
}

func (f *LogRotationFence) Commit(name string, plan RotationPlan) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	r, ok := f.targets[name]
	if !ok {
		return ErrUnknownTarget
	}
	if r.pending || !validPlan(r, name, plan) {
		return ErrStalePlan
	}
	if r.parentInfo != nil {
		info, err := os.Stat(filepath.Dir(r.path))
		if err != nil || !os.SameFile(r.parentInfo, info) {
			return ErrParentReplaced
		}
	}

	size, diskBacked, err := rotateFiles(r.path, plan.To, r.planned[plan.Sequence], r.diskBacked)
	if err != nil {
		return err
	}

	if r.sizes == nil {
		r.sizes = make(map[string]int64)
	}
	r.files = append(r.files, plan.To)
	r.sizes[plan.To] = size
	delete(r.planned, plan.Sequence)
	r.seq = plan.Sequence
	r.pending = true
	r.pendingFile = plan.To
	if diskBacked {
		r.diskBacked = true
	}
	return nil
}

func (f *LogRotationFence) Retention(name string) []string {
	f.mu.RLock()
	defer f.mu.RUnlock()

	r, ok := f.targets[name]
	if !ok {
		return nil
	}

	budget := int64(r.policy.MaxBytes) * int64(r.policy.MaxFiles)
	if r.policy.MaxFiles > 0 && int64(r.policy.MaxBytes) > maxInt64/int64(r.policy.MaxFiles) {
		budget = maxInt64
	}

	capacity := r.policy.MaxFiles
	if capacity > len(r.files) {
		capacity = len(r.files)
	}
	kept := make([]string, 0, capacity)
	var used int64
	for i := len(r.files) - 1; i >= 0 && len(kept) < r.policy.MaxFiles; i-- {
		file := r.files[i]
		size := r.fileSize(file)
		if size < 0 {
			size = 0
		}
		if used > budget-size {
			break
		}
		used += size
		kept = append(kept, file)
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return kept
}

func (f *LogRotationFence) Reopen(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	r, ok := f.targets[name]
	if !ok {
		return ErrUnknownTarget
	}
	if !r.pending {
		return ErrNoPendingRotation
	}
	if r.parentInfo != nil {
		info, err := os.Stat(filepath.Dir(r.path))
		if err != nil || !os.SameFile(r.parentInfo, info) {
			return ErrParentReplaced
		}
	}

	if err := ensureCurrentFile(r); err != nil {
		return err
	}
	r.pending = false
	r.pendingFile = ""
	return nil
}

func (f *LogRotationFence) History(name string) []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	r, ok := f.targets[name]
	if !ok {
		return nil
	}
	files := make([]string, len(r.files))
	copy(files, r.files)
	return files
}

func (f *LogRotationFence) Current(name string) string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	r, ok := f.targets[name]
	if !ok {
		return ""
	}
	if r.pending && r.pendingFile != "" {
		return r.pendingFile
	}
	return r.path
}

func (f *LogRotationFence) List() []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	names := make([]string, 0, len(f.targets))
	for name := range f.targets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

const (
	maxInt64         = int64(1<<63 - 1)
	snapshotVersion  = 1
	snapshotJSONName = "log-rotation-fence"
)

type snapshotEnvelope struct {
	Kind     string           `json:"kind"`
	Version  int              `json:"version"`
	Checksum string           `json:"checksum,omitempty"`
	Targets  []snapshotTarget `json:"targets"`
}

type snapshotTarget struct {
	Name        string           `json:"name"`
	Policy      Policy           `json:"policy"`
	Path        string           `json:"path"`
	CurrentPath string           `json:"current_path"`
	Sequence    int              `json:"sequence"`
	Pending     bool             `json:"pending"`
	PendingFile string           `json:"pending_file,omitempty"`
	History     []string         `json:"history"`
	Sizes       map[string]int64 `json:"sizes,omitempty"`
	DiskBacked  bool             `json:"disk_backed,omitempty"`
}

func (f *LogRotationFence) Snapshot() ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	names := make([]string, 0, len(f.targets))
	for name := range f.targets {
		names = append(names, name)
	}
	sort.Strings(names)

	snap := snapshotEnvelope{
		Kind:    snapshotJSONName,
		Version: snapshotVersion,
		Targets: make([]snapshotTarget, 0, len(names)),
	}
	for _, name := range names {
		r := f.targets[name]
		current := r.path
		if r.pending && r.pendingFile != "" {
			current = r.pendingFile
		}
		sizes := make(map[string]int64, len(r.sizes))
		for path, size := range r.sizes {
			sizes[path] = size
		}
		history := make([]string, len(r.files))
		copy(history, r.files)
		snap.Targets = append(snap.Targets, snapshotTarget{
			Name:        name,
			Policy:      r.policy,
			Path:        r.path,
			CurrentPath: current,
			Sequence:    r.seq,
			Pending:     r.pending,
			PendingFile: r.pendingFile,
			History:     history,
			Sizes:       sizes,
			DiskBacked:  r.diskBacked,
		})
	}
	if err := sealSnapshot(&snap); err != nil {
		return nil, err
	}
	return json.Marshal(snap)
}

func (f *LogRotationFence) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var snap snapshotEnvelope
	if err := dec.Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return ErrBadSnapshot
	}
	if snap.Kind != snapshotJSONName || snap.Version != snapshotVersion || snap.Targets == nil {
		return ErrBadSnapshot
	}
	if snap.Checksum != "" && !snapshotChecksumMatches(snap) {
		return ErrBadSnapshot
	}
	if len(snap.Targets) > f.cfg.MaxTargets {
		return fmt.Errorf("%w: %w", ErrBadSnapshot, ErrTooManyTargets)
	}

	restored := make(map[string]*targetRecord, len(snap.Targets))
	for _, st := range snap.Targets {
		if strings.TrimSpace(st.Name) == "" || !validPath(st.Path) || !validPolicy(st.Policy) {
			return ErrBadSnapshot
		}
		if _, exists := restored[st.Name]; exists {
			return ErrBadSnapshot
		}
		record, err := recordFromSnapshot(st)
		if err != nil {
			return ErrBadSnapshot
		}
		reconcileWithDisk(record)
		restored[st.Name] = record
	}

	f.mu.Lock()
	f.targets = restored
	f.mu.Unlock()
	return nil
}

func sealSnapshot(snap *snapshotEnvelope) error {
	copy := *snap
	copy.Checksum = ""
	payload, err := json.Marshal(copy)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	snap.Checksum = hex.EncodeToString(sum[:])
	return nil
}

func snapshotChecksumMatches(snap snapshotEnvelope) bool {
	expected := snap.Checksum
	snap.Checksum = ""
	payload, err := json.Marshal(snap)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(payload)
	return expected == hex.EncodeToString(sum[:])
}

func (f *LogRotationFence) ensureTargets() {
	if f.targets == nil {
		f.targets = make(map[string]*targetRecord)
	}
}

func validPath(path string) bool {
	return strings.TrimSpace(path) != "" && !strings.Contains(path, "..")
}

func validPolicy(policy Policy) bool {
	return policy.MaxBytes > 0 && policy.MaxFiles >= 1
}

func archivePath(path string, seq int) string {
	return fmt.Sprintf("%s.%d", path, seq)
}

func validPlan(r *targetRecord, name string, plan RotationPlan) bool {
	if plan.Sequence != r.seq+1 || plan.From != r.path {
		return false
	}
	if plan.Target != "" && plan.Target != name {
		return false
	}
	return plan.To == archivePath(r.path, plan.Sequence)
}

func rotateFiles(from, to string, plannedSize int64, requireSource bool) (int64, bool, error) {
	info, err := os.Lstat(from)
	if err != nil {
		if !os.IsNotExist(err) {
			return 0, false, err
		}
		if requireSource {
			return 0, false, os.ErrNotExist
		}
		if dst, dstErr := os.Lstat(to); dstErr == nil {
			if dst.Mode()&os.ModeSymlink != 0 {
				return 0, false, ErrSymlinkTarget
			}
			return 0, false, ErrStalePlan
		} else if !os.IsNotExist(dstErr) {
			return 0, false, dstErr
		}
		return plannedSize, false, nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, false, ErrSymlinkTarget
	}
	if !info.Mode().IsRegular() {
		return 0, false, fmt.Errorf("log target is not a regular file: %s", from)
	}
	if dst, dstErr := os.Lstat(to); dstErr == nil {
		if dst.Mode()&os.ModeSymlink != 0 {
			return 0, false, ErrSymlinkTarget
		}
		return 0, false, ErrStalePlan
	} else if !os.IsNotExist(dstErr) {
		return 0, false, dstErr
	}

	tmp, err := createInheritedTemp(from, info)
	if err != nil {
		return 0, false, err
	}
	if err := os.Rename(from, to); err != nil {
		_ = os.Remove(tmp)
		return 0, false, err
	}
	if err := os.Rename(tmp, from); err != nil {
		rbErr := os.Rename(to, from)
		_ = os.Remove(tmp)
		if rbErr != nil {
			return 0, false, fmt.Errorf("create new log: %w (rollback failed: %v)", err, rbErr)
		}
		return 0, false, fmt.Errorf("create new log: %w", err)
	}

	size := info.Size()
	if plannedSize > size {
		size = plannedSize
	}
	return size, true, nil
}

func createInheritedTemp(base string, oldInfo os.FileInfo) (string, error) {
	dir := filepath.Dir(base)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(base)+".rotate-*")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	success := false
	defer func() {
		_ = tmp.Close()
		if !success {
			_ = os.Remove(name)
		}
	}()

	uid, gid, ok := fileOwnership(oldInfo)
	if !ok {
		return "", errors.New("cannot read file ownership")
	}
	if err := tmp.Chown(uid, gid); err != nil {
		return "", err
	}
	if err := tmp.Chmod(inheritedMode(oldInfo.Mode())); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	success = true
	return name, nil
}

func inheritedMode(mode os.FileMode) os.FileMode {
	out := mode.Perm()
	if mode&os.ModeSetuid != 0 {
		out |= os.ModeSetuid
	}
	if mode&os.ModeSetgid != 0 {
		out |= os.ModeSetgid
	}
	if mode&os.ModeSticky != 0 {
		out |= os.ModeSticky
	}
	return out
}

func fileOwnership(info os.FileInfo) (int, int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

func ensureCurrentFile(r *targetRecord) error {
	info, err := os.Lstat(r.path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrSymlinkTarget
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("current log is not a regular file: %s", r.path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if !r.diskBacked {
		return nil
	}
	if r.pendingFile == "" {
		return os.ErrNotExist
	}

	oldInfo, err := os.Lstat(r.pendingFile)
	if err != nil {
		return err
	}
	if oldInfo.Mode()&os.ModeSymlink != 0 {
		return ErrSymlinkTarget
	}
	if !oldInfo.Mode().IsRegular() {
		return fmt.Errorf("rotated log is not a regular file: %s", r.pendingFile)
	}
	tmp, err := createInheritedTemp(r.path, oldInfo)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, r.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func recordFromSnapshot(st snapshotTarget) (*targetRecord, error) {
	if st.Sequence < 0 {
		return nil, ErrBadSnapshot
	}
	current := st.Path
	if st.Pending {
		if st.Sequence == 0 || st.PendingFile == "" || st.CurrentPath != st.PendingFile {
			return nil, ErrBadSnapshot
		}
		current = st.PendingFile
	} else if st.PendingFile != "" || st.CurrentPath != st.Path {
		return nil, ErrBadSnapshot
	}

	lastSeq := 0
	seen := make(map[string]struct{}, len(st.History))
	for _, file := range st.History {
		seq, ok := archiveSequence(st.Path, file)
		if !ok || seq <= lastSeq {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := seen[file]; duplicate {
			return nil, ErrBadSnapshot
		}
		seen[file] = struct{}{}
		lastSeq = seq
	}
	if lastSeq != st.Sequence {
		return nil, ErrBadSnapshot
	}
	if st.Pending {
		if _, ok := seen[st.PendingFile]; !ok {
			return nil, ErrBadSnapshot
		}
	}
	if current != st.Path && current != st.PendingFile {
		return nil, ErrBadSnapshot
	}
	for file, size := range st.Sizes {
		if size < 0 {
			return nil, ErrBadSnapshot
		}
		if _, ok := seen[file]; !ok {
			return nil, ErrBadSnapshot
		}
	}

	sizes := make(map[string]int64, len(st.Sizes))
	for file, size := range st.Sizes {
		sizes[file] = size
	}
	record := &targetRecord{
		policy:      st.Policy,
		path:        st.Path,
		seq:         st.Sequence,
		pending:     st.Pending,
		pendingFile: st.PendingFile,
		files:       append([]string(nil), st.History...),
		sizes:       sizes,
		planned:     make(map[int]int64),
		diskBacked:  st.DiskBacked,
	}
	if info, err := os.Stat(filepath.Dir(st.Path)); err == nil {
		record.parentInfo = info
	}
	return record, nil
}

func archiveSequence(base, file string) (int, bool) {
	prefix := base + "."
	if !strings.HasPrefix(file, prefix) {
		return 0, false
	}
	suffix := strings.TrimPrefix(file, prefix)
	if suffix == "" || strings.ContainsAny(suffix, "+- .") {
		return 0, false
	}
	seq, err := strconv.Atoi(suffix)
	if err != nil || seq < 1 || strconv.Itoa(seq) != suffix {
		return 0, false
	}
	return seq, true
}

type diskArchive struct {
	path string
	seq  int
	size int64
}

func reconcileWithDisk(r *targetRecord) {
	archives := discoverArchives(r)
	known := make(map[string]struct{}, len(r.files))
	for _, file := range r.files {
		known[file] = struct{}{}
	}
	filtered := archives[:0]
	for _, archive := range archives {
		if _, tracked := known[archive.path]; tracked || archive.size > 0 {
			filtered = append(filtered, archive)
		}
	}
	archives = filtered
	for _, archive := range archives {
		if _, ok := known[archive.path]; !ok {
			r.files = append(r.files, archive.path)
			known[archive.path] = struct{}{}
		}
		if r.sizes == nil {
			r.sizes = make(map[string]int64)
		}
		r.sizes[archive.path] = archive.size
	}
	sort.Slice(r.files, func(i, j int) bool {
		left, _ := archiveSequence(r.path, r.files[i])
		right, _ := archiveSequence(r.path, r.files[j])
		return left < right
	})

	lastSeq := 0
	for _, file := range r.files {
		if seq, ok := archiveSequence(r.path, file); ok && seq > lastSeq {
			lastSeq = seq
		}
	}
	if lastSeq > r.seq {
		r.seq = lastSeq
		if r.pendingFile == "" || r.pendingFile != highestArchive(r.files, r.path, archives) {
			r.pending = true
		}
	}
	if len(archives) > 0 && r.pending {
		r.pendingFile = archives[0].path
	}
	if len(archives) > 0 {
		r.diskBacked = true
	}

	info, err := os.Lstat(r.path)
	baseOK := err == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0
	if err != nil && os.IsNotExist(err) && len(archives) > 0 {
		if r.pendingFile == "" {
			r.pendingFile = archives[0].path
		}
		r.pending = true
	}
	if err == nil && !baseOK && len(archives) > 0 {
		r.pending = true
		r.pendingFile = archives[0].path
	}
	if baseOK {
		r.diskBacked = true
		if !r.pending {
			r.pendingFile = ""
		}
	}
	if r.pending && len(archives) == 0 && baseOK {
		pendingInfo, pendingErr := os.Lstat(r.pendingFile)
		if os.IsNotExist(pendingErr) || (pendingErr == nil && (pendingInfo.Mode()&os.ModeSymlink != 0 || !pendingInfo.Mode().IsRegular())) {
			r.pending = false
			r.pendingFile = ""
		}
	}
}

func highestArchive(files []string, base string, archives []diskArchive) string {
	if len(archives) > 0 {
		return archives[0].path
	}
	maxSeq := 0
	chosen := ""
	for _, file := range files {
		if seq, ok := archiveSequence(base, file); ok && seq > maxSeq {
			maxSeq = seq
			chosen = file
		}
	}
	return chosen
}

func discoverArchives(r *targetRecord) []diskArchive {
	dir := filepath.Dir(r.path)
	base := filepath.Base(r.path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	prefix := base + "."
	archives := make([]diskArchive, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(name, prefix)
		if suffix == "" || strings.ContainsAny(suffix, "+- .") {
			continue
		}
		seq, err := strconv.Atoi(suffix)
		if err != nil || seq < 1 || strconv.Itoa(seq) != suffix {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		if !matchesPolicy(info, r.policy) {
			continue
		}
		archives = append(archives, diskArchive{path: path, seq: seq, size: info.Size()})
	}
	sort.Slice(archives, func(i, j int) bool { return archives[i].seq > archives[j].seq })
	return archives
}

func matchesPolicy(info os.FileInfo, policy Policy) bool {
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	if uint32(info.Mode().Perm())&0o777 != policy.Mode&0o777 {
		return false
	}
	uid, gid, ok := fileOwnership(info)
	return ok && uid == policy.UID && gid == policy.GID
}

func (r *targetRecord) fileSize(path string) int64 {
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return info.Size()
	}
	if size, ok := r.sizes[path]; ok {
		return size
	}
	return 0
}
