package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidDigest   = errors.New("invalid digest")
	ErrBlobExists      = errors.New("blob already stored")
	ErrBlobMissing     = errors.New("blob not stored")
	ErrBlobLimit       = errors.New("blob limit reached")
	ErrManifestExists  = errors.New("manifest already stored")
	ErrManifestMissing = errors.New("manifest not stored")
	ErrLayerLimit      = errors.New("layer count limit reached")
	ErrManifestLimit   = errors.New("manifest limit reached")
	ErrTagLimit        = errors.New("tag limit reached")
	ErrTagMissing      = errors.New("tag not found")
	ErrInvalidTTL      = errors.New("lease ttl must be positive")
	ErrLeaseUnknown    = errors.New("lease not found")
	ErrBadRetention    = errors.New("invalid retention policy")
	ErrBudgetNegative  = errors.New("sweep budget must not be negative")
	ErrBadSnapshot     = errors.New("invalid registry snapshot")
)

// Limits caps registry bookkeeping.
type Limits struct {
	MaxBlobs     int
	MaxManifests int
	MaxLayers    int
	MaxTags      int
}

// Retention keeps freshly written blobs alive for a grace period.
type Retention struct {
	KeepBlobs time.Duration
}

// MarkSet is the reachability result of one marking pass.
type MarkSet struct {
	Roots     []string
	Reachable []string
	Dangling  []string
	Missing   []string
	Cycles    []string
}

// Report is the outcome of one sweep pass.
type Report struct {
	Deleted    []string
	FreedBytes int64
	Remaining  int
	Skipped    int
}

// Lease pins one blob for an in-flight upload or copy.
type Lease struct {
	ID        string
	Blob      string
	ExpiresAt time.Time
}

type blobRecord struct {
	size      int64
	createdAt time.Time
}

type manifestRecord struct {
	refs    []string
	layers  []string
	counted bool
}

type tagKey struct {
	repo string
	tag  string
}

type leaseRecord struct {
	blob      string
	expiresAt time.Time
}

type ImageLayerGc struct {
	mu sync.Mutex

	limits    Limits
	now       time.Time
	retention Retention

	blobs     map[string]blobRecord
	manifests map[string]manifestRecord
	tags      map[tagKey]string
	leases    map[string]leaseRecord

	rawRefs      map[string]int
	manifestTags map[string]int
	nextLeaseID  int64
}

func NewImageLayerGc(limits Limits) *ImageLayerGc {
	return &ImageLayerGc{
		limits:       limits,
		now:          time.Now(),
		blobs:        make(map[string]blobRecord),
		manifests:    make(map[string]manifestRecord),
		tags:         make(map[tagKey]string),
		leases:       make(map[string]leaseRecord),
		rawRefs:      make(map[string]int),
		manifestTags: make(map[string]int),
	}
}

func (g *ImageLayerGc) SetClock(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

func (g *ImageLayerGc) PutBlob(digest string, size int64) error {
	if !isDigest(digest) {
		return ErrInvalidDigest
	}
	if size < 0 {
		return ErrInvalidDigest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.blobs[digest]; ok {
		return ErrBlobExists
	}
	if g.limits.MaxBlobs <= 0 || len(g.blobs) >= g.limits.MaxBlobs {
		return ErrBlobLimit
	}
	g.blobs[digest] = blobRecord{size: size, createdAt: g.now}
	return nil
}

func (g *ImageLayerGc) PutManifest(digest string, refs []string, layers []string) error {
	if !isDigest(digest) {
		return ErrInvalidDigest
	}
	for _, ref := range refs {
		if !isDigest(ref) {
			return ErrInvalidDigest
		}
	}
	for _, layer := range layers {
		if !isDigest(layer) {
			return ErrInvalidDigest
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.manifests[digest]; ok {
		return ErrManifestExists
	}
	if g.limits.MaxLayers < 0 || len(layers) > g.limits.MaxLayers {
		return ErrLayerLimit
	}
	if g.limits.MaxManifests <= 0 || len(g.manifests) >= g.limits.MaxManifests {
		return ErrManifestLimit
	}

	record := manifestRecord{
		refs:    append([]string(nil), refs...),
		layers:  append([]string(nil), layers...),
		counted: true,
	}
	g.manifests[digest] = record
	g.addManifestRefsLocked(record)
	return nil
}

func (g *ImageLayerGc) Tag(repo, tag, digest string) error {
	if !isDigest(digest) {
		return ErrInvalidDigest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.manifests[digest]; !ok {
		return ErrManifestMissing
	}

	key := tagKey{repo: repo, tag: tag}
	if old, ok := g.tags[key]; ok {
		if old == digest {
			g.activateManifestLocked(digest)
			return nil
		}
		g.tags[key] = digest
		g.manifestTags[old]--
		if g.manifestTags[old] == 0 {
			g.deactivateManifestLocked(old)
		}
		g.manifestTags[digest]++
		g.activateManifestLocked(digest)
		return nil
	}

	if g.limits.MaxTags <= 0 || len(g.tags) >= g.limits.MaxTags {
		return ErrTagLimit
	}
	g.tags[key] = digest
	g.manifestTags[digest]++
	g.activateManifestLocked(digest)
	return nil
}

func (g *ImageLayerGc) Untag(repo, tag string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := tagKey{repo: repo, tag: tag}
	digest, ok := g.tags[key]
	if !ok {
		return ErrTagMissing
	}
	delete(g.tags, key)
	g.manifestTags[digest]--
	if g.manifestTags[digest] == 0 {
		g.deactivateManifestLocked(digest)
	}
	return nil
}

func (g *ImageLayerGc) RefCount(blob string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.blobs[blob]; !ok {
		return 0
	}
	return g.rawRefs[blob]
}

func (g *ImageLayerGc) Mark() (MarkSet, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	roots := g.rootManifestsLocked()
	cycles := g.cyclicManifestsLocked()
	_, reachable, missing := g.walkLocked(roots)

	dangling := make(map[string]struct{})
	for digest := range g.manifests {
		_, cyclic := cycles[digest]
		if g.manifestTags[digest] == 0 && !cyclic {
			dangling[digest] = struct{}{}
		}
	}

	return MarkSet{
		Roots:     roots,
		Reachable: sortedSet(reachable),
		Dangling:  sortedSet(dangling),
		Missing:   sortedSet(missing),
		Cycles:    sortedSet(cycles),
	}, nil
}

func (g *ImageLayerGc) Sweep(now time.Time, budget int64) (Report, error) {
	if budget < 0 {
		return Report{}, ErrBudgetNegative
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	activeLeases := make(map[string]bool)
	for id, lease := range g.leases {
		if lease.expiresAt.After(now) {
			activeLeases[lease.blob] = true
			continue
		}
		delete(g.leases, id)
	}

	refCounts := g.reachableRefCountsLocked()
	digests := make([]string, 0, len(g.blobs))
	for digest := range g.blobs {
		digests = append(digests, digest)
	}
	sort.Strings(digests)

	report := Report{}
	for _, digest := range digests {
		blob := g.blobs[digest]
		if refCounts[digest] > 0 || activeLeases[digest] {
			report.Skipped++
			continue
		}
		if now.Before(blob.createdAt.Add(g.retention.KeepBlobs)) {
			report.Skipped++
			continue
		}
		if blob.size > budget-report.FreedBytes {
			continue
		}

		delete(g.blobs, digest)
		for id, lease := range g.leases {
			if lease.blob == digest {
				delete(g.leases, id)
			}
		}
		report.Deleted = append(report.Deleted, digest)
		report.FreedBytes += blob.size
	}
	report.Remaining = len(g.blobs)
	return report, nil
}

func (g *ImageLayerGc) Acquire(blob string, ttl time.Duration) (Lease, error) {
	if !isDigest(blob) {
		return Lease{}, ErrInvalidDigest
	}
	if ttl <= 0 {
		return Lease{}, ErrInvalidTTL
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.blobs[blob]; !ok {
		return Lease{}, ErrBlobMissing
	}

	g.nextLeaseID++
	id := fmt.Sprintf("lease-%d", g.nextLeaseID)
	for {
		if _, ok := g.leases[id]; !ok {
			break
		}
		g.nextLeaseID++
		id = fmt.Sprintf("lease-%d", g.nextLeaseID)
	}

	expiresAt := g.now.Add(ttl)
	g.leases[id] = leaseRecord{blob: blob, expiresAt: expiresAt}
	return Lease{ID: id, Blob: blob, ExpiresAt: expiresAt}, nil
}

func (g *ImageLayerGc) Release(lease string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.leases[lease]; !ok {
		return ErrLeaseUnknown
	}
	delete(g.leases, lease)
	return nil
}

func (g *ImageLayerGc) SetRetention(r Retention) error {
	if r.KeepBlobs < 0 {
		return ErrBadRetention
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.retention = r
	return nil
}

const snapshotVersion = 1

type snapshotBlob struct {
	Digest    string    `json:"digest"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

type snapshotManifest struct {
	Digest  string   `json:"digest"`
	Refs    []string `json:"refs"`
	Layers  []string `json:"layers"`
	Counted bool     `json:"counted"`
}

type snapshotTag struct {
	Repo   string `json:"repo"`
	Tag    string `json:"tag"`
	Digest string `json:"digest"`
}

type snapshotLease struct {
	ID        string    `json:"id"`
	Blob      string    `json:"blob"`
	ExpiresAt time.Time `json:"expires_at"`
}

type snapshotState struct {
	Version     int                `json:"version"`
	Clock       time.Time          `json:"clock"`
	Retention   Retention          `json:"retention"`
	NextLeaseID int64              `json:"next_lease_id"`
	Blobs       []snapshotBlob     `json:"blobs"`
	Manifests   []snapshotManifest `json:"manifests"`
	Tags        []snapshotTag      `json:"tags"`
	Leases      []snapshotLease    `json:"leases"`
}

func (g *ImageLayerGc) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state := snapshotState{
		Version:     snapshotVersion,
		Clock:       g.now,
		Retention:   g.retention,
		NextLeaseID: g.nextLeaseID,
		Blobs:       make([]snapshotBlob, 0, len(g.blobs)),
		Manifests:   make([]snapshotManifest, 0, len(g.manifests)),
		Tags:        make([]snapshotTag, 0, len(g.tags)),
		Leases:      make([]snapshotLease, 0, len(g.leases)),
	}
	for digest, blob := range g.blobs {
		state.Blobs = append(state.Blobs, snapshotBlob{
			Digest:    digest,
			Size:      blob.size,
			CreatedAt: blob.createdAt,
		})
	}
	for digest, manifest := range g.manifests {
		state.Manifests = append(state.Manifests, snapshotManifest{
			Digest:  digest,
			Refs:    cloneStrings(manifest.refs),
			Layers:  cloneStrings(manifest.layers),
			Counted: manifest.counted,
		})
	}
	for key, digest := range g.tags {
		state.Tags = append(state.Tags, snapshotTag{Repo: key.repo, Tag: key.tag, Digest: digest})
	}
	for id, lease := range g.leases {
		state.Leases = append(state.Leases, snapshotLease{ID: id, Blob: lease.blob, ExpiresAt: lease.expiresAt})
	}

	sort.Slice(state.Blobs, func(i, j int) bool { return state.Blobs[i].Digest < state.Blobs[j].Digest })
	sort.Slice(state.Manifests, func(i, j int) bool { return state.Manifests[i].Digest < state.Manifests[j].Digest })
	sort.Slice(state.Tags, func(i, j int) bool {
		if state.Tags[i].Repo != state.Tags[j].Repo {
			return state.Tags[i].Repo < state.Tags[j].Repo
		}
		return state.Tags[i].Tag < state.Tags[j].Tag
	})
	sort.Slice(state.Leases, func(i, j int) bool { return state.Leases[i].ID < state.Leases[j].ID })

	return json.Marshal(state)
}

func (g *ImageLayerGc) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if state.Version != snapshotVersion || state.Blobs == nil || state.Manifests == nil || state.Tags == nil || state.Leases == nil {
		return ErrBadSnapshot
	}
	if state.Retention.KeepBlobs < 0 || state.NextLeaseID < 0 {
		return ErrBadSnapshot
	}

	blobs := make(map[string]blobRecord, len(state.Blobs))
	for _, blob := range state.Blobs {
		if !isDigest(blob.Digest) || blob.Size < 0 {
			return ErrBadSnapshot
		}
		if _, ok := blobs[blob.Digest]; ok {
			return ErrBadSnapshot
		}
		blobs[blob.Digest] = blobRecord{size: blob.Size, createdAt: blob.CreatedAt}
	}
	if g.limits.MaxBlobs < 0 || len(blobs) > g.limits.MaxBlobs {
		return ErrBadSnapshot
	}

	manifests := make(map[string]manifestRecord, len(state.Manifests))
	rawRefs := make(map[string]int)
	for _, manifest := range state.Manifests {
		if !isDigest(manifest.Digest) {
			return ErrBadSnapshot
		}
		if _, ok := manifests[manifest.Digest]; ok {
			return ErrBadSnapshot
		}
		for _, ref := range manifest.Refs {
			if !isDigest(ref) {
				return ErrBadSnapshot
			}
		}
		for _, layer := range manifest.Layers {
			if !isDigest(layer) {
				return ErrBadSnapshot
			}
		}
		if g.limits.MaxLayers < 0 || len(manifest.Layers) > g.limits.MaxLayers {
			return ErrBadSnapshot
		}

		record := manifestRecord{
			refs:    cloneStrings(manifest.Refs),
			layers:  cloneStrings(manifest.Layers),
			counted: manifest.Counted,
		}
		manifests[manifest.Digest] = record
		if record.counted {
			for digest := range manifestRefSet(record) {
				rawRefs[digest]++
			}
		}
	}
	if g.limits.MaxManifests < 0 || len(manifests) > g.limits.MaxManifests {
		return ErrBadSnapshot
	}

	tags := make(map[tagKey]string, len(state.Tags))
	manifestTags := make(map[string]int)
	for _, tag := range state.Tags {
		if !isDigest(tag.Digest) {
			return ErrBadSnapshot
		}
		if _, ok := manifests[tag.Digest]; !ok {
			return ErrBadSnapshot
		}
		key := tagKey{repo: tag.Repo, tag: tag.Tag}
		if _, ok := tags[key]; ok {
			return ErrBadSnapshot
		}
		tags[key] = tag.Digest
		manifestTags[tag.Digest]++
	}
	if g.limits.MaxTags < 0 || len(tags) > g.limits.MaxTags {
		return ErrBadSnapshot
	}
	for digest, count := range manifestTags {
		manifest := manifests[digest]
		if count > 0 && !manifest.counted {
			return ErrBadSnapshot
		}
	}

	leases := make(map[string]leaseRecord, len(state.Leases))
	for _, lease := range state.Leases {
		if lease.ID == "" || !isDigest(lease.Blob) {
			return ErrBadSnapshot
		}
		if _, ok := blobs[lease.Blob]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := leases[lease.ID]; ok {
			return ErrBadSnapshot
		}
		leases[lease.ID] = leaseRecord{blob: lease.Blob, expiresAt: lease.ExpiresAt}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = state.Clock
	g.retention = state.Retention
	g.nextLeaseID = state.NextLeaseID
	g.blobs = blobs
	g.manifests = manifests
	g.tags = tags
	g.leases = leases
	g.rawRefs = rawRefs
	g.manifestTags = manifestTags
	return nil
}

func (g *ImageLayerGc) addManifestRefsLocked(manifest manifestRecord) {
	for digest := range manifestRefSet(manifest) {
		g.rawRefs[digest]++
	}
}

func (g *ImageLayerGc) removeManifestRefsLocked(manifest manifestRecord) {
	for digest := range manifestRefSet(manifest) {
		if g.rawRefs[digest] <= 1 {
			delete(g.rawRefs, digest)
			continue
		}
		g.rawRefs[digest]--
	}
}

func (g *ImageLayerGc) activateManifestLocked(digest string) {
	manifest, ok := g.manifests[digest]
	if !ok || manifest.counted {
		return
	}
	manifest.counted = true
	g.manifests[digest] = manifest
	g.addManifestRefsLocked(manifest)
}

func (g *ImageLayerGc) deactivateManifestLocked(digest string) {
	manifest, ok := g.manifests[digest]
	if !ok || !manifest.counted {
		return
	}
	manifest.counted = false
	g.manifests[digest] = manifest
	g.removeManifestRefsLocked(manifest)
}

func (g *ImageLayerGc) rootManifestsLocked() []string {
	roots := make([]string, 0, len(g.manifestTags))
	for digest, count := range g.manifestTags {
		if count > 0 {
			roots = append(roots, digest)
		}
	}
	sort.Strings(roots)
	return roots
}

func (g *ImageLayerGc) walkLocked(roots []string) (map[string]bool, map[string]struct{}, map[string]struct{}) {
	visited := make(map[string]bool)
	reachable := make(map[string]struct{})
	missing := make(map[string]struct{})
	queue := append([]string(nil), roots...)

	for len(queue) > 0 {
		digest := queue[0]
		queue = queue[1:]
		if visited[digest] {
			continue
		}
		manifest, ok := g.manifests[digest]
		if !ok {
			continue
		}
		visited[digest] = true
		for ref := range manifestRefSet(manifest) {
			_, isManifest := g.manifests[ref]
			_, isBlob := g.blobs[ref]
			if isManifest || isBlob {
				reachable[ref] = struct{}{}
			}
			if isManifest {
				if !visited[ref] {
					queue = append(queue, ref)
				}
				continue
			}
			if isBlob {
				continue
			}
			missing[ref] = struct{}{}
		}
	}
	return visited, reachable, missing
}

func (g *ImageLayerGc) reachableRefCountsLocked() map[string]int {
	roots := g.rootManifestsLocked()
	visited, _, _ := g.walkLocked(roots)
	counts := make(map[string]int)
	for digest := range visited {
		manifest := g.manifests[digest]
		for ref := range manifestRefSet(manifest) {
			if _, ok := g.blobs[ref]; ok {
				counts[ref]++
			}
		}
	}
	return counts
}

func (g *ImageLayerGc) cyclicManifestsLocked() map[string]struct{} {
	indices := make(map[string]int)
	lowlink := make(map[string]int)
	onStack := make(map[string]bool)
	cycles := make(map[string]struct{})
	stack := make([]string, 0, len(g.manifests))
	nextIndex := 0

	var visit func(string)
	visit = func(digest string) {
		indices[digest] = nextIndex
		lowlink[digest] = nextIndex
		nextIndex++
		stack = append(stack, digest)
		onStack[digest] = true

		for _, child := range g.manifestNeighborsLocked(digest) {
			if _, seen := indices[child]; !seen {
				visit(child)
				if lowlink[child] < lowlink[digest] {
					lowlink[digest] = lowlink[child]
				}
			} else if onStack[child] && indices[child] < lowlink[digest] {
				lowlink[digest] = indices[child]
			}
		}

		if lowlink[digest] != indices[digest] {
			return
		}
		component := make([]string, 0)
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			component = append(component, last)
			if last == digest {
				break
			}
		}
		cyclic := len(component) > 1
		if len(component) == 1 {
			for _, child := range g.manifestNeighborsLocked(component[0]) {
				if child == component[0] {
					cyclic = true
					break
				}
			}
		}
		if cyclic {
			for _, member := range component {
				cycles[member] = struct{}{}
			}
		}
	}

	for digest := range g.manifests {
		if _, seen := indices[digest]; !seen {
			visit(digest)
		}
	}
	return cycles
}

func (g *ImageLayerGc) manifestNeighborsLocked(digest string) []string {
	manifest, ok := g.manifests[digest]
	if !ok {
		return nil
	}
	neighbors := make([]string, 0)
	for ref := range manifestRefSet(manifest) {
		if _, ok := g.manifests[ref]; ok {
			neighbors = append(neighbors, ref)
		}
	}
	return neighbors
}

func manifestRefSet(manifest manifestRecord) map[string]struct{} {
	refs := make(map[string]struct{}, len(manifest.refs)+len(manifest.layers))
	for _, ref := range manifest.refs {
		refs[ref] = struct{}{}
	}
	for _, layer := range manifest.layers {
		refs[layer] = struct{}{}
	}
	return refs
}

func sortedSet(set map[string]struct{}) []string {
	values := make([]string, 0, len(set))
	for value := range set {
		values = append(values, value)
	}
	sort.Strings(values)
	if len(values) == 0 {
		return nil
	}
	return values
}

func cloneStrings(values []string) []string {
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func isDigest(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	for i := 0; i < len(digest); i++ {
		switch digest[i] {
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 'a', 'b', 'c', 'd', 'e', 'f':
		default:
			return false
		}
	}
	return true
}
