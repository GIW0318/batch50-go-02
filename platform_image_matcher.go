package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	limits MatcherLimits
}

// NewPlatformImageMatcher 按上限构造匹配器。
func NewPlatformImageMatcher(limits MatcherLimits) *PlatformImageMatcher {
	return &PlatformImageMatcher{limits: limits}
}

// AddManifest 登记一份多平台清单。
func (m *PlatformImageMatcher) AddManifest(manifest Manifest) error {
	return errNotImplemented
}

// Match 返回与目标平台精确匹配且内核版本满足要求的条目。
func (m *PlatformImageMatcher) Match(platform Platform) (Entry, error) {
	return Entry{}, errNotImplemented
}

// Rank 返回全部兼容条目，按兼容度降序排列。
func (m *PlatformImageMatcher) Rank(platform Platform) ([]Entry, error) {
	return nil, errNotImplemented
}

// SetFallbackChain 设置显式声明的回退链。
func (m *PlatformImageMatcher) SetFallbackChain(chain []Platform) error {
	return errNotImplemented
}

// Fallback 在无精确匹配时按声明链降级。
func (m *PlatformImageMatcher) Fallback(platform Platform) (Entry, error) {
	return Entry{}, errNotImplemented
}

// Pin 把摘要钉扎到指定平台。
func (m *PlatformImageMatcher) Pin(digest string, platform Platform) error {
	return errNotImplemented
}

// Verify 校验摘要是否存在于已登记清单中。
func (m *PlatformImageMatcher) Verify(digest string) error {
	return errNotImplemented
}

// Resolve 按引用返回单一条目。
func (m *PlatformImageMatcher) Resolve(ref string) (Entry, error) {
	return Entry{}, errNotImplemented
}

// Count 返回已登记的条目总数。
func (m *PlatformImageMatcher) Count() int {
	return 0
}

// Snapshot 序列化清单、回退链与钉扎。
func (m *PlatformImageMatcher) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 用快照整份替换当前状态。
func (m *PlatformImageMatcher) Restore(data []byte) error {
	return errNotImplemented
}
