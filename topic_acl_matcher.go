package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Access 表示授权动作，仅区分读与写。
type Access string

const (
	AccessRead  Access = "read"
	AccessWrite Access = "write"
)

var (
	ErrBlankPrincipal = errors.New("principal is required")
	ErrBlankFilter    = errors.New("filter is required")
	ErrFilterTooLong  = errors.New("filter exceeds maximum length")
	ErrBadFilter      = errors.New("malformed topic filter")
	ErrBlankTopic     = errors.New("topic is required")
	ErrTopicTooLong   = errors.New("topic exceeds maximum length")
	ErrTopicWildcard  = errors.New("topic must not contain wildcards")
	ErrBadAccess      = errors.New("unsupported access mode")
	ErrGrantExists    = errors.New("grant already recorded")
	ErrGrantNotFound  = errors.New("grant not found")
	ErrInvalidQuota   = errors.New("quota must be positive")
	ErrQuotaExceeded  = errors.New("subscription quota exceeded")
	ErrBadSnapshot    = errors.New("invalid matcher snapshot")
)

// AclConfig 是授权台账的硬上限配置。
type AclConfig struct {
	MaxFilterLen int
	MaxTopicLen  int
	DefaultQuota int
}

// Grant 是一条主体到过滤器与访问模式的授权。
type Grant struct {
	Principal string `json:"principal"`
	Filter    string `json:"filter"`
	Access    Access `json:"access"`
	Seq       int64  `json:"seq"`
}

// Decision 是授权裁决结果。
type Decision struct {
	Allowed       bool   `json:"allowed"`
	MatchedFilter string `json:"matched_filter"`
	Reason        string `json:"reason"`
}

// TopicAclMatcher 维护主题授权台账。
type TopicAclMatcher struct {
	cfg AclConfig
}

func NewTopicAclMatcher(cfg AclConfig) *TopicAclMatcher {
	return &TopicAclMatcher{cfg: cfg}
}

func (m *TopicAclMatcher) Grant(principal, filter string, access Access) error {
	return errNotImplemented
}

func (m *TopicAclMatcher) Revoke(principal, filter string) error {
	return errNotImplemented
}

func (m *TopicAclMatcher) Authorize(principal, topic string, access Access) (Decision, error) {
	return Decision{}, errNotImplemented
}

func (m *TopicAclMatcher) Match(filter, topic string) (bool, error) {
	return false, errNotImplemented
}

func (m *TopicAclMatcher) Grants(principal string) []Grant {
	return nil
}

func (m *TopicAclMatcher) SetQuota(principal string, maxSubs int) error {
	return errNotImplemented
}

func (m *TopicAclMatcher) Quota(principal string) (int, bool) {
	return 0, false
}

func (m *TopicAclMatcher) Principals() []string {
	return nil
}

func (m *TopicAclMatcher) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (m *TopicAclMatcher) Restore(data []byte) error {
	return errNotImplemented
}
