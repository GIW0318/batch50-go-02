package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// 判定原因，供 Explain 回填。
const (
	ReasonLongestMatch = "longest_match"
	ReasonNoRule       = "no_rule"
	ReasonStarFallback = "star_fallback"
	ReasonParseFailed  = "parse_failed"
)

var (
	ErrBlankHost     = errors.New("host is required")
	ErrHostNotFound  = errors.New("host policy not found")
	ErrParseFailed   = errors.New("robots content could not be parsed")
	ErrGroupLimit    = errors.New("group budget exceeded")
	ErrRuleLimit     = errors.New("rule budget exceeded")
	ErrRuleTooLong   = errors.New("rule pattern exceeds length budget")
	ErrInvalidDelay  = errors.New("delay must not be negative")
	ErrInvalidBudget = errors.New("budget limits must be positive")
	ErrPolicyDenied  = errors.New("policy is unavailable")
	ErrBadSnapshot   = errors.New("invalid policy snapshot")
)

// Budget 是单份文件的硬上限。
type Budget struct {
	MaxGroups     int
	MaxRules      int
	MaxRuleLength int
}

// Config 是解析器的静态配置。
type Config struct {
	Budget       Budget
	DefaultDelay time.Duration
	TTL          time.Duration
}

// Group 是命中的用户代理分组。
type Group struct {
	Agent      string
	RuleCount  int
	CrawlDelay time.Duration
	Sitemaps   []string
}

// Rule 是一条判定结论。
type Rule struct {
	Agent      string
	Pattern    string
	Allow      bool
	Reason     string
	GroupIndex int
}

type RobotsPolicyPlanner struct {
	cfg Config
	now time.Time
}

func NewRobotsPolicyPlanner(cfg Config) *RobotsPolicyPlanner {
	return &RobotsPolicyPlanner{cfg: cfg}
}

func (p *RobotsPolicyPlanner) SetNow(now time.Time) {
	p.now = now
}

func (p *RobotsPolicyPlanner) Load(host, body string) error {
	return errNotImplemented
}

func (p *RobotsPolicyPlanner) SelectHost(host string) error {
	return errNotImplemented
}

func (p *RobotsPolicyPlanner) Group(agent string) (Group, error) {
	return Group{}, errNotImplemented
}

func (p *RobotsPolicyPlanner) Allows(agent, path string) (bool, error) {
	return false, errNotImplemented
}

func (p *RobotsPolicyPlanner) CrawlDelay(agent string) (time.Duration, error) {
	return 0, errNotImplemented
}

func (p *RobotsPolicyPlanner) Sitemaps() []string {
	return nil
}

func (p *RobotsPolicyPlanner) Explain(agent, path string) (Rule, error) {
	return Rule{}, errNotImplemented
}

func (p *RobotsPolicyPlanner) SetDefaultDelay(d time.Duration) error {
	return errNotImplemented
}

func (p *RobotsPolicyPlanner) SetBudget(b Budget) error {
	return errNotImplemented
}

func (p *RobotsPolicyPlanner) Expire(now time.Time) int {
	return 0
}

func (p *RobotsPolicyPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *RobotsPolicyPlanner) Restore(data []byte) error {
	return errNotImplemented
}
