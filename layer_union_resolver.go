package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
)

const (
	KindFile = "file"
	KindDir  = "dir"
)

var (
	ErrBlankLayer    = errors.New("layer id is required")
	ErrInvalidPath   = errors.New("invalid path")
	ErrPathTooDeep   = errors.New("path exceeds max depth")
	ErrInvalidKind   = errors.New("invalid entry kind")
	ErrLayerExists   = errors.New("layer already exists")
	ErrLayerNotFound = errors.New("layer not found")
	ErrLayerLimit    = errors.New("layer limit reached")
	ErrEntryLimit    = errors.New("layer entry limit reached")
	ErrTypeConflict  = errors.New("path kind conflicts with existing entry")
	ErrNoUpper       = errors.New("no writable upper layer")
	ErrNotVisible    = errors.New("path is not visible in merged view")
	ErrBadSnapshot   = errors.New("invalid union snapshot")
)

type Limits struct {
	MaxLayers          int `json:"max_layers"`
	MaxEntriesPerLayer int `json:"max_entries_per_layer"`
	MaxPathDepth       int `json:"max_path_depth"`
}

type Entry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	Mode uint32 `json:"mode"`
}

type Trace struct {
	Path     string   `json:"path"`
	Visible  bool     `json:"visible"`
	Winner   string   `json:"winner"`
	Kind     string   `json:"kind"`
	Shadowed []string `json:"shadowed"`
	Opaque   bool     `json:"opaque"`
	Whiteout bool     `json:"whiteout"`
}

type LayerInfo struct {
	ID      string `json:"id"`
	Upper   bool   `json:"upper"`
	Entries int    `json:"entries"`
}

type LayerUnionResolver struct {
	mu        sync.Mutex
	limits    Limits
	layers    map[string][]Entry
	order     []string
	upper     string
	whiteouts map[string]bool
	opaques   map[string]bool
}

type snapshotLayer struct {
	ID      string  `json:"id"`
	Entries []Entry `json:"entries"`
}

type snapshotData struct {
	Layers    []snapshotLayer `json:"layers"`
	Upper     string          `json:"upper"`
	Whiteouts []string        `json:"whiteouts"`
	Opaques   []string        `json:"opaques"`
	Checksum  string          `json:"checksum,omitempty"`
}

type resolution struct {
	entry     Entry
	visible   bool
	winner    string
	winnerIdx int
	shadowed  []string
	opaque    bool
	whiteout  bool
}

func NewLayerUnionResolver(limits Limits) *LayerUnionResolver {
	return &LayerUnionResolver{
		limits:    limits,
		layers:    map[string][]Entry{},
		whiteouts: map[string]bool{},
		opaques:   map[string]bool{},
	}
}

func (r *LayerUnionResolver) AddLayer(id string, entries []Entry) error {
	if strings.TrimSpace(id) == "" {
		return ErrBlankLayer
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.layers[id]; ok {
		return ErrLayerExists
	}
	if r.limits.MaxLayers > 0 && len(r.order) >= r.limits.MaxLayers {
		return ErrLayerLimit
	}
	if r.limits.MaxEntriesPerLayer > 0 && capacityCount(entries) > r.limits.MaxEntriesPerLayer {
		return ErrEntryLimit
	}

	clean := make([]Entry, len(entries))
	for i, entry := range entries {
		validated, err := r.validateEntryLocked(entry)
		if err != nil {
			return err
		}
		clean[i] = validated
	}

	r.layers[id] = clean
	r.order = append(r.order, id)
	return nil
}

func (r *LayerUnionResolver) SetUpper(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.layers[id]; !ok {
		return ErrLayerNotFound
	}
	r.upper = id
	return nil
}

func (r *LayerUnionResolver) Lookup(path string) (Entry, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	clean, err := r.validatePathLocked(path)
	if err != nil {
		return Entry{}, false, err
	}
	res := r.resolveLocked(clean)
	if !res.visible {
		return Entry{}, false, nil
	}
	return res.entry, true, nil
}

func (r *LayerUnionResolver) List(dir string) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	clean, err := r.validatePathLocked(dir)
	if err != nil {
		return nil, err
	}
	res := r.resolveLocked(clean)
	if !res.visible {
		return nil, ErrNotVisible
	}
	if res.entry.Kind != KindDir {
		return nil, ErrTypeConflict
	}

	candidates := map[string]struct{}{}
	for _, id := range r.order {
		for _, entry := range r.layers[id] {
			if parentPath(entry.Path) == clean {
				candidates[entry.Path] = struct{}{}
			}
		}
	}

	children := make([]Entry, 0, len(candidates))
	for child := range candidates {
		childRes := r.resolveLocked(child)
		if childRes.visible && parentPath(childRes.entry.Path) == clean {
			children = append(children, childRes.entry)
		}
	}
	sort.Slice(children, func(i, j int) bool {
		return children[i].Path < children[j].Path
	})
	return children, nil
}

func (r *LayerUnionResolver) Whiteout(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.upper == "" {
		return ErrNoUpper
	}
	clean, err := r.validatePathLocked(path)
	if err != nil {
		return err
	}
	if r.whiteouts[clean] {
		return nil
	}
	if !r.resolveLocked(clean).visible {
		return ErrNotVisible
	}
	r.whiteouts[clean] = true
	return nil
}

func (r *LayerUnionResolver) SetOpaque(dir string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.upper == "" {
		return ErrNoUpper
	}
	clean, err := r.validatePathLocked(dir)
	if err != nil {
		return err
	}
	res := r.resolveLocked(clean)
	if !res.visible {
		return ErrNotVisible
	}
	if res.entry.Kind != KindDir {
		return ErrTypeConflict
	}
	r.opaques[clean] = true
	return nil
}

func (r *LayerUnionResolver) Create(path string, e Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.upper == "" {
		return ErrNoUpper
	}
	if e.Kind != KindFile && e.Kind != KindDir {
		return ErrInvalidKind
	}
	clean, err := r.validatePathLocked(path)
	if err != nil {
		return err
	}
	existing := r.resolveLocked(clean)
	if existing.visible && existing.entry.Kind != e.Kind {
		return ErrTypeConflict
	}
	if clean != "/" {
		parent := r.resolveLocked(parentPath(clean))
		if !parent.visible || parent.entry.Kind != KindDir {
			return ErrNotVisible
		}
	}

	upperEntries := r.layers[r.upper]
	index := lastEntryIndex(upperEntries, clean)
	if index < 0 && r.limits.MaxEntriesPerLayer > 0 && len(upperEntries) >= r.limits.MaxEntriesPerLayer {
		return ErrEntryLimit
	}

	entry := e
	entry.Path = clean
	if index >= 0 {
		upperEntries[index] = entry
	} else {
		upperEntries = append(upperEntries, entry)
	}
	r.layers[r.upper] = upperEntries

	delete(r.whiteouts, clean)
	if entry.Kind == KindFile {
		delete(r.opaques, clean)
	}
	return nil
}

func (r *LayerUnionResolver) Rename(oldPath, newPath string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.upper == "" {
		return ErrNoUpper
	}
	oldClean, err := r.validatePathLocked(oldPath)
	if err != nil {
		return err
	}
	newClean, err := r.validatePathLocked(newPath)
	if err != nil {
		return err
	}

	source := r.resolveLocked(oldClean)
	if !source.visible {
		return ErrNotVisible
	}
	if oldClean == newClean {
		return nil
	}
	if strictDescendant(oldClean, newClean) {
		return ErrInvalidPath
	}
	if newClean != "/" {
		parent := r.resolveLocked(parentPath(newClean))
		if !parent.visible || parent.entry.Kind != KindDir {
			return ErrNotVisible
		}
	}

	target := r.resolveLocked(newClean)
	sourceEntry := source.entry
	sourceEntry.Path = newClean
	isDir := sourceEntry.Kind == KindDir

	moved := map[string]Entry{newClean: sourceEntry}
	if isDir {
		for _, id := range r.order {
			for _, entry := range r.layers[id] {
				if !strictDescendant(oldClean, entry.Path) {
					continue
				}
				res := r.resolveLocked(entry.Path)
				if !res.visible {
					continue
				}
				suffix := strings.TrimPrefix(res.entry.Path, oldClean)
				moved[newClean+suffix] = Entry{
					Path: newClean + suffix,
					Kind: res.entry.Kind,
					Size: res.entry.Size,
					Mode: res.entry.Mode,
				}
			}
		}
	}

	currentUpper := r.layers[r.upper]
	nextUpper := make([]Entry, 0, len(currentUpper)+len(moved))
	for _, entry := range currentUpper {
		if entry.Path == oldClean || (isDir && strictDescendant(oldClean, entry.Path)) {
			continue
		}
		if entry.Path == newClean || strictDescendant(newClean, entry.Path) {
			continue
		}
		nextUpper = append(nextUpper, entry)
	}
	movedPaths := make([]string, 0, len(moved))
	for movedPath := range moved {
		movedPaths = append(movedPaths, movedPath)
	}
	sort.Strings(movedPaths)
	for _, movedPath := range movedPaths {
		nextUpper = append(nextUpper, moved[movedPath])
	}
	if r.limits.MaxEntriesPerLayer > 0 && len(nextUpper) > r.limits.MaxEntriesPerLayer {
		return ErrEntryLimit
	}

	nextWhiteouts := cloneBoolMap(r.whiteouts)
	nextOpaques := cloneBoolMap(r.opaques)

	for marker := range nextWhiteouts {
		if marker == newClean || strictDescendant(newClean, marker) {
			delete(nextWhiteouts, marker)
		}
	}
	for marker := range nextOpaques {
		if marker == newClean || strictDescendant(newClean, marker) {
			delete(nextOpaques, marker)
		}
	}

	for marker := range r.whiteouts {
		if marker == oldClean {
			continue
		}
		if strictDescendant(oldClean, marker) {
			suffix := strings.TrimPrefix(marker, oldClean)
			delete(nextWhiteouts, marker)
			nextWhiteouts[newClean+suffix] = true
		}
	}
	for marker := range r.opaques {
		if marker == oldClean {
			continue
		}
		if strictDescendant(oldClean, marker) {
			suffix := strings.TrimPrefix(marker, oldClean)
			delete(nextOpaques, marker)
			nextOpaques[newClean+suffix] = true
		}
	}

	nextWhiteouts[oldClean] = true
	if isDir {
		if r.opaques[oldClean] || target.visible {
			delete(nextOpaques, oldClean)
			nextOpaques[newClean] = true
		}
	} else {
		delete(nextOpaques, oldClean)
		delete(nextOpaques, newClean)
		for marker := range nextOpaques {
			if strictDescendant(oldClean, marker) {
				delete(nextOpaques, marker)
			}
		}
	}

	r.layers[r.upper] = nextUpper
	r.whiteouts = nextWhiteouts
	r.opaques = nextOpaques
	return nil
}

func (r *LayerUnionResolver) Explain(path string) (Trace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	clean, err := r.validatePathLocked(path)
	if err != nil {
		return Trace{}, err
	}
	res := r.resolveLocked(clean)
	trace := Trace{
		Path:     clean,
		Visible:  res.visible,
		Winner:   res.winner,
		Shadowed: res.shadowed,
		Opaque:   res.opaque,
		Whiteout: res.whiteout,
	}
	if res.visible {
		trace.Kind = res.entry.Kind
	}
	return trace, nil
}

func (r *LayerUnionResolver) Layers() []LayerInfo {
	r.mu.Lock()
	defer r.mu.Unlock()

	infos := make([]LayerInfo, 0, len(r.order))
	for _, id := range r.order {
		infos = append(infos, LayerInfo{
			ID:      id,
			Upper:   id == r.upper,
			Entries: len(r.layers[id]),
		})
	}
	return infos
}

func (r *LayerUnionResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	snapshot := snapshotData{
		Layers:    make([]snapshotLayer, 0, len(r.order)),
		Upper:     r.upper,
		Whiteouts: sortedKeys(r.whiteouts),
		Opaques:   sortedKeys(r.opaques),
	}
	for _, id := range r.order {
		entries := make([]Entry, len(r.layers[id]))
		copy(entries, r.layers[id])
		snapshot.Layers = append(snapshot.Layers, snapshotLayer{ID: id, Entries: entries})
	}
	r.mu.Unlock()

	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	snapshot.Checksum = hex.EncodeToString(sum[:])
	return json.Marshal(snapshot)
}

func (r *LayerUnionResolver) Restore(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return ErrBadSnapshot
	}
	for _, key := range []string{"layers", "upper", "whiteouts", "opaques"} {
		if _, ok := fields[key]; !ok {
			return ErrBadSnapshot
		}
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Checksum != "" {
		checksum := snapshot.Checksum
		snapshot.Checksum = ""
		payload, err := json.Marshal(snapshot)
		if err != nil {
			return ErrBadSnapshot
		}
		sum := sha256.Sum256(payload)
		if checksum != hex.EncodeToString(sum[:]) {
			return ErrBadSnapshot
		}
	}
	if r.limits.MaxLayers > 0 && len(snapshot.Layers) > r.limits.MaxLayers {
		return ErrBadSnapshot
	}

	layers := make(map[string][]Entry, len(snapshot.Layers))
	order := make([]string, 0, len(snapshot.Layers))
	for _, layer := range snapshot.Layers {
		if strings.TrimSpace(layer.ID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := layers[layer.ID]; exists {
			return ErrBadSnapshot
		}
		if r.limits.MaxEntriesPerLayer > 0 && capacityCount(layer.Entries) > r.limits.MaxEntriesPerLayer {
			return ErrBadSnapshot
		}
		entries := make([]Entry, len(layer.Entries))
		for i, entry := range layer.Entries {
			validated, err := r.validateEntryLocked(entry)
			if err != nil {
				return ErrBadSnapshot
			}
			entries[i] = validated
		}
		layers[layer.ID] = entries
		order = append(order, layer.ID)
	}

	if snapshot.Upper != "" {
		if _, ok := layers[snapshot.Upper]; !ok {
			return ErrBadSnapshot
		}
	}
	if snapshot.Upper == "" && (len(snapshot.Whiteouts) > 0 || len(snapshot.Opaques) > 0) {
		return ErrBadSnapshot
	}

	whiteouts := make(map[string]bool, len(snapshot.Whiteouts))
	for _, marker := range snapshot.Whiteouts {
		clean, err := r.validatePathLocked(marker)
		if err != nil {
			return ErrBadSnapshot
		}
		whiteouts[clean] = true
	}
	opaques := make(map[string]bool, len(snapshot.Opaques))
	for _, marker := range snapshot.Opaques {
		clean, err := r.validatePathLocked(marker)
		if err != nil {
			return ErrBadSnapshot
		}
		opaques[clean] = true
	}

	r.mu.Lock()
	r.layers = layers
	r.order = order
	r.upper = snapshot.Upper
	r.whiteouts = whiteouts
	r.opaques = opaques
	r.mu.Unlock()
	return nil
}

func (r *LayerUnionResolver) validateEntryLocked(entry Entry) (Entry, error) {
	if entry.Kind != KindFile && entry.Kind != KindDir {
		return Entry{}, ErrInvalidKind
	}
	clean, err := r.validatePathLocked(entry.Path)
	if err != nil {
		return Entry{}, err
	}
	entry.Path = clean
	return entry, nil
}

func (r *LayerUnionResolver) validatePathLocked(value string) (string, error) {
	if strings.TrimSpace(value) == "" || !strings.HasPrefix(value, "/") {
		return "", ErrInvalidPath
	}
	clean := path.Clean(value)
	if clean != value {
		return "", ErrInvalidPath
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." {
			return "", ErrInvalidPath
		}
	}
	if r.limits.MaxPathDepth > 0 && pathDepth(clean) > r.limits.MaxPathDepth {
		return "", ErrPathTooDeep
	}
	return clean, nil
}

func (r *LayerUnionResolver) resolveLocked(value string) resolution {
	res := resolution{opaque: r.markerOpaque(value)}
	if r.markerWhiteout(value) {
		res.whiteout = true
		res.shadowed = r.layersWithPathLocked(value, len(r.order))
		return res
	}

	opaqueHides := r.hasOpaqueAncestor(value)
	upperIndex := r.upperIndexLocked()
	lowerCut := upperIndex
	if lowerCut < 0 {
		lowerCut = len(r.order)
	}
	for i := len(r.order) - 1; i >= 0; i-- {
		entry, ok := lastEntry(r.layers[r.order[i]], value)
		if !ok {
			continue
		}
		if opaqueHides && i < lowerCut {
			continue
		}
		res.entry = entry
		res.visible = true
		res.winner = r.order[i]
		res.winnerIdx = i
		break
	}
	if !res.visible && value == "/" {
		res.entry = Entry{Path: "/", Kind: KindDir, Mode: 0o755}
		res.visible = true
	}
	if res.visible {
		res.shadowed = r.layersWithPathLocked(value, res.winnerIdx)
	} else {
		res.shadowed = r.layersWithPathLocked(value, len(r.order))
	}
	return res
}

func (r *LayerUnionResolver) layersWithPathLocked(value string, end int) []string {
	var ids []string
	for i := 0; i < end && i < len(r.order); i++ {
		if _, ok := lastEntry(r.layers[r.order[i]], value); ok {
			ids = append(ids, r.order[i])
		}
	}
	return ids
}

func (r *LayerUnionResolver) markerWhiteout(value string) bool {
	for marker := value; ; marker = path.Dir(marker) {
		if r.whiteouts[marker] {
			return true
		}
		if marker == "/" {
			return false
		}
	}
}

func (r *LayerUnionResolver) markerOpaque(value string) bool {
	for marker := value; ; marker = path.Dir(marker) {
		if r.opaques[marker] {
			return true
		}
		if marker == "/" {
			return false
		}
	}
}

func (r *LayerUnionResolver) hasOpaqueAncestor(value string) bool {
	for marker := value; marker != "/"; {
		marker = path.Dir(marker)
		if r.opaques[marker] {
			return true
		}
	}
	return false
}

func (r *LayerUnionResolver) upperIndexLocked() int {
	if r.upper == "" {
		return -1
	}
	for i, id := range r.order {
		if id == r.upper {
			return i
		}
	}
	return -1
}

func lastEntry(entries []Entry, value string) (Entry, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Path == value {
			return entries[i], true
		}
	}
	return Entry{}, false
}

func lastEntryIndex(entries []Entry, value string) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Path == value {
			return i
		}
	}
	return -1
}

func parentPath(value string) string {
	if value == "/" {
		return ""
	}
	return path.Dir(value)
}

func strictDescendant(dir, value string) bool {
	if dir == "/" {
		return value != "/" && strings.HasPrefix(value, "/")
	}
	return strings.HasPrefix(value, dir+"/")
}

func pathDepth(value string) int {
	if value == "/" {
		return 0
	}
	return strings.Count(value, "/")
}

func capacityCount(entries []Entry) int {
	paths := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		paths[entry.Path] = struct{}{}
	}
	count := 0
	for _, entry := range entries {
		ancestor := false
		for candidate := range paths {
			if strictDescendant(entry.Path, candidate) {
				ancestor = true
				break
			}
		}
		if !ancestor {
			count++
		}
	}
	return count
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneBoolMap(values map[string]bool) map[string]bool {
	clone := make(map[string]bool, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}
