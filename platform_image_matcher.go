package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrBlankRef 表示镜像引用为空白。
	ErrBlankRef = errors.New("blank reference")
	// ErrDuplicateRef 表示镜像引用重复登记。
	ErrDuplicateRef = errors.New("duplicate reference")
	// ErrInvalidPlatform 表示平台字段不完整或声明不合法。
	ErrInvalidPlatform = errors.New("invalid platform")
	// ErrMatcherLimit 表示清单数或条目数超过配置上限。
	ErrMatcherLimit = errors.New("matcher capacity exceeded")
	// ErrNoMatch 表示没有可用的匹配条目。
	ErrNoMatch = errors.New("no matching entry")
	// ErrUnknownDigest 表示摘要未在清单中出现。
	ErrUnknownDigest = errors.New("unknown digest")
	// ErrBadSnapshot 表示快照损坏。
	ErrBadSnapshot = errors.New("bad snapshot")
)

// Platform 描述目标平台与最低内核版本要求。
type Platform struct {
	OS        string
	Arch      string
	Variant   string
	MinKernel int
}

// Entry 是清单中的一个平台条目。
type Entry struct {
	Ref      string
	Digest   string
	Platform Platform
	Kernel   int
}

// Manifest 是一份多平台镜像清单。
type Manifest struct {
	Ref     string
	Entries []Entry
}

// MatcherLimits 约束清单数与条目数。
type MatcherLimits struct {
	MaxManifests int
	MaxEntries   int
}

// PlatformImageMatcher 在多平台清单中为目标平台挑选条目。
type PlatformImageMatcher struct {
	mu     sync.RWMutex
	limits MatcherLimits

	manifests  []Manifest
	byRef      map[string]int
	digests    map[string]struct{}
	chain      []Platform
	pins       map[platformKey]string
	entryCount int
}

type platformKey struct {
	OS      string
	Arch    string
	Variant string
}

type pinRecord struct {
	OS      string
	Arch    string
	Variant string
	Digest  string
}

type snapshotData struct {
	Manifests []Manifest  `json:"manifests"`
	Chain     []Platform  `json:"chain"`
	Pins      []pinRecord `json:"pins"`
}

// NewPlatformImageMatcher 按上限构造匹配器。
func NewPlatformImageMatcher(limits MatcherLimits) *PlatformImageMatcher {
	return &PlatformImageMatcher{
		limits:  limits,
		byRef:   make(map[string]int),
		digests: make(map[string]struct{}),
		pins:    make(map[platformKey]string),
	}
}

// AddManifest 登记一份多平台清单。
func (m *PlatformImageMatcher) AddManifest(manifest Manifest) error {
	if strings.TrimSpace(manifest.Ref) == "" {
		return ErrBlankRef
	}
	if len(manifest.Entries) == 0 {
		return ErrInvalidPlatform
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.byRef[manifest.Ref]; ok {
		return ErrDuplicateRef
	}
	if m.limits.MaxManifests > 0 && len(m.manifests) >= m.limits.MaxManifests {
		return ErrMatcherLimit
	}
	if m.limits.MaxEntries > 0 && m.entryCount+len(manifest.Entries) > m.limits.MaxEntries {
		return ErrMatcherLimit
	}

	entries := make([]Entry, len(manifest.Entries))
	copy(entries, manifest.Entries)
	m.byRef[manifest.Ref] = len(m.manifests)
	m.manifests = append(m.manifests, Manifest{Ref: manifest.Ref, Entries: entries})
	m.entryCount += len(entries)
	for _, entry := range entries {
		m.digests[entry.Digest] = struct{}{}
	}
	return nil
}

// Match 返回与目标平台精确匹配且内核版本满足要求的条目。
func (m *PlatformImageMatcher) Match(platform Platform) (Entry, error) {
	if !validPlatform(platform) {
		return Entry{}, ErrInvalidPlatform
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.matchLocked(platform)
}

// Rank 返回全部兼容条目，按兼容度降序排列。
func (m *PlatformImageMatcher) Rank(platform Platform) ([]Entry, error) {
	if !validPlatform(platform) {
		return nil, ErrInvalidPlatform
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	candidates := m.candidatesLocked(platform)
	ranked := make([]Entry, len(candidates))
	copy(ranked, candidates)
	return ranked, nil
}

// SetFallbackChain 设置显式声明的回退链。
func (m *PlatformImageMatcher) SetFallbackChain(chain []Platform) error {
	if len(chain) == 0 {
		return ErrInvalidPlatform
	}
	seen := make(map[platformKey]struct{}, len(chain))
	for _, platform := range chain {
		if !validPlatform(platform) {
			return ErrInvalidPlatform
		}
		key := keyOf(platform)
		if _, ok := seen[key]; ok {
			return ErrInvalidPlatform
		}
		seen[key] = struct{}{}
	}

	replacement := make([]Platform, len(chain))
	copy(replacement, chain)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.chain = replacement
	return nil
}

// Fallback 在无精确匹配时按声明链降级。
func (m *PlatformImageMatcher) Fallback(platform Platform) (Entry, error) {
	if !validPlatform(platform) {
		return Entry{}, ErrInvalidPlatform
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if entry, err := m.matchLocked(platform); err == nil {
		return entry, nil
	}
	for _, fallback := range m.chain {
		if entry, err := m.matchLocked(fallback); err == nil {
			return entry, nil
		}
	}
	return Entry{}, ErrNoMatch
}

// Pin 把摘要钉扎到指定平台。
func (m *PlatformImageMatcher) Pin(digest string, platform Platform) error {
	if !validPlatform(platform) {
		return ErrInvalidPlatform
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.digests[digest]; !ok {
		return ErrUnknownDigest
	}
	m.pins[keyOf(platform)] = digest
	return nil
}

// Verify 校验摘要是否存在于已登记清单中。
func (m *PlatformImageMatcher) Verify(digest string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.digests[digest]; !ok {
		return ErrUnknownDigest
	}
	return nil
}

// Resolve 按引用返回单一条目。
func (m *PlatformImageMatcher) Resolve(ref string) (Entry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	index, ok := m.byRef[ref]
	if !ok {
		return Entry{}, ErrNoMatch
	}
	entries := append([]Entry(nil), m.manifests[index].Entries...)
	if len(entries) == 0 {
		return Entry{}, ErrNoMatch
	}
	sortEntries(entries)
	return entries[0], nil
}

// Count 返回已登记的条目总数。
func (m *PlatformImageMatcher) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.entryCount
}

// Snapshot 序列化清单、回退链与钉扎。
func (m *PlatformImageMatcher) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	manifests := make([]Manifest, len(m.manifests))
	copy(manifests, m.manifests)
	chain := make([]Platform, len(m.chain))
	copy(chain, m.chain)

	pins := make([]pinRecord, 0, len(m.pins))
	for key, digest := range m.pins {
		pins = append(pins, pinRecord{
			OS:      key.OS,
			Arch:    key.Arch,
			Variant: key.Variant,
			Digest:  digest,
		})
	}
	sort.Slice(pins, func(i, j int) bool {
		if pins[i].OS != pins[j].OS {
			return pins[i].OS < pins[j].OS
		}
		if pins[i].Arch != pins[j].Arch {
			return pins[i].Arch < pins[j].Arch
		}
		return pins[i].Variant < pins[j].Variant
	})

	return json.Marshal(snapshotData{
		Manifests: manifests,
		Chain:     chain,
		Pins:      pins,
	})
}

// Restore 用快照整份替换当前状态。
func (m *PlatformImageMatcher) Restore(data []byte) error {
	var snapshot snapshotData
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}

	next := NewPlatformImageMatcher(m.limits)
	for _, manifest := range snapshot.Manifests {
		if err := next.AddManifest(manifest); err != nil {
			return ErrBadSnapshot
		}
	}
	if len(snapshot.Chain) > 0 {
		if err := next.SetFallbackChain(snapshot.Chain); err != nil {
			return ErrBadSnapshot
		}
	}
	for _, pin := range snapshot.Pins {
		platform := Platform{OS: pin.OS, Arch: pin.Arch, Variant: pin.Variant}
		if err := next.Pin(pin.Digest, platform); err != nil {
			return ErrBadSnapshot
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.manifests = next.manifests
	m.byRef = next.byRef
	m.digests = next.digests
	m.chain = next.chain
	m.pins = next.pins
	m.entryCount = next.entryCount
	return nil
}

func validPlatform(platform Platform) bool {
	return strings.TrimSpace(platform.OS) != "" && strings.TrimSpace(platform.Arch) != ""
}

func keyOf(platform Platform) platformKey {
	return platformKey{OS: platform.OS, Arch: platform.Arch, Variant: platform.Variant}
}

func sortEntries(entries []Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Kernel != entries[j].Kernel {
			return entries[i].Kernel > entries[j].Kernel
		}
		return entries[i].Digest < entries[j].Digest
	})
}

func (m *PlatformImageMatcher) candidatesLocked(platform Platform) []Entry {
	key := keyOf(platform)
	var candidates []Entry
	for _, manifest := range m.manifests {
		for _, entry := range manifest.Entries {
			if keyOf(entry.Platform) != key {
				continue
			}
			if platform.MinKernel > 0 && entry.Kernel < platform.MinKernel {
				continue
			}
			candidates = append(candidates, entry)
		}
	}
	sortEntries(candidates)
	return candidates
}

func (m *PlatformImageMatcher) matchLocked(platform Platform) (Entry, error) {
	candidates := m.candidatesLocked(platform)
	if len(candidates) == 0 {
		return Entry{}, ErrNoMatch
	}
	if pinnedDigest, ok := m.pins[keyOf(platform)]; ok {
		for _, entry := range candidates {
			if entry.Digest == pinnedDigest {
				return entry, nil
			}
		}
		return Entry{}, ErrNoMatch
	}
	return candidates[0], nil
}
