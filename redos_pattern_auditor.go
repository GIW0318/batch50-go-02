package task

import (
	"errors"
	"regexp"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

type Level int

const (
	LevelNone Level = iota
	LevelLow
	LevelMedium
	LevelHigh
	LevelCritical
)

type Budget struct {
	MaxPatternLen int
	MaxGroups     int
	MaxAudits     int
}

type Finding struct {
	ID             string
	Pattern        string
	Level          Level
	Reasons        []string
	Degraded       bool
	Suppressed     bool
	SuppressReason string
	Score          int
}

var (
	ErrBlankRuleID       = errors.New("rule id is required")
	ErrBlankPattern      = errors.New("pattern is required")
	ErrDuplicateRule     = errors.New("rule already exists")
	ErrRuleNotFound      = errors.New("rule not found")
	ErrBadPattern        = errors.New("pattern does not compile")
	ErrPatternTooLong    = errors.New("pattern exceeds length budget")
	ErrGroupLimit        = errors.New("capture group limit reached")
	ErrBadBudget         = errors.New("invalid audit budget")
	ErrRuleDegraded      = errors.New("rule degraded by audit budget")
	ErrSuppressed        = errors.New("rule is suppressed")
	ErrBlankReason       = errors.New("suppress reason is required")
	ErrAlreadySuppressed = errors.New("rule already suppressed")
	ErrBadSnapshot       = errors.New("invalid rule snapshot")
)

type RedosPatternAuditor struct {
	mu         sync.Mutex
	budget     Budget
	rules      map[string]string
	findings   map[string]Finding
	suppressed map[string]string
	audits     int
}

func NewRedosPatternAuditor(b Budget) *RedosPatternAuditor {
	return &RedosPatternAuditor{
		budget:     b,
		rules:      make(map[string]string),
		findings:   make(map[string]Finding),
		suppressed: make(map[string]string),
	}
}

func (a *RedosPatternAuditor) AddRule(id, pattern string) error {
	return errNotImplemented
}

func (a *RedosPatternAuditor) Analyze(id string) (Finding, error) {
	return Finding{}, errNotImplemented
}

func (a *RedosPatternAuditor) Risk(id string) Level {
	return LevelNone
}

func (a *RedosPatternAuditor) Rewrite(id string) (string, error) {
	return "", errNotImplemented
}

func (a *RedosPatternAuditor) SetBudget(b Budget) error {
	return errNotImplemented
}

func (a *RedosPatternAuditor) Compile(id string) (*regexp.Regexp, error) {
	return nil, errNotImplemented
}

func (a *RedosPatternAuditor) Report() []Finding {
	return nil
}

func (a *RedosPatternAuditor) Suppress(id, reason string) error {
	return errNotImplemented
}

func (a *RedosPatternAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *RedosPatternAuditor) Restore(data []byte) error {
	return errNotImplemented
}
