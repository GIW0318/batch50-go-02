package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Action kinds produced by the planner.
const (
	ActionExpire     = "expire"
	ActionTransition = "transition"
	ActionKeep       = "keep"
)

// Reasons recorded on actions.
const (
	ReasonNoRule        = "no_matching_rule"
	ReasonExpireDue     = "expire_due"
	ReasonTransitionDue = "transition_due"
)

var (
	ErrInvalidRule   = errors.New("invalid lifecycle rule")
	ErrDuplicateRule = errors.New("duplicate lifecycle rule")
	ErrRuleLimit     = errors.New("lifecycle rule limit reached")
	ErrPrefixTooLong = errors.New("rule prefix is too long")
	ErrInvalidKey    = errors.New("object key is required")
	ErrVersionLimit  = errors.New("version count limit reached")
	ErrInvalidSkew   = errors.New("clock skew is out of range")
	ErrBadSnapshot   = errors.New("invalid lifecycle snapshot")
)

// Limits caps planner bookkeeping.
type Limits struct {
	MaxRules     int
	MaxPrefixLen int
	MaxVersions  int
}

// Rule is one lifecycle rule. Days are counted in whole days from creation.
type Rule struct {
	ID                 string
	Prefix             string
	Tags               map[string]string
	ExpireDays         int
	TransitionDays     int
	StorageClass       string
	NoncurrentDays     int
	AbortMultipartDays int
}

// Meta describes one object version being planned.
type Meta struct {
	Key       string
	Size      int64
	CreatedAt time.Time
	Tags      map[string]string
}

// Action is the outcome of planning one object.
type Action struct {
	Kind         string
	RuleID       string
	At           time.Time
	StorageClass string
	Reason       string
}

// Version is one stored version of an object.
type Version struct {
	ID                 string
	CreatedAt          time.Time
	BecameNoncurrentAt time.Time
	IsDeleteMarker     bool
	Size               int64
	StorageClass       string
}

// Upload is one unfinished multipart upload.
type Upload struct {
	ID          string
	InitiatedAt time.Time
}

type ObjectLifecyclePlanner struct {
	limits Limits
	skew   time.Duration
}

func NewObjectLifecyclePlanner(limits Limits) *ObjectLifecyclePlanner {
	return &ObjectLifecyclePlanner{limits: limits}
}

func (p *ObjectLifecyclePlanner) AddRule(rule Rule) error {
	return errNotImplemented
}

func (p *ObjectLifecyclePlanner) Rules() []Rule {
	return nil
}

func (p *ObjectLifecyclePlanner) Match(key string, tags map[string]string) ([]Rule, error) {
	return nil, errNotImplemented
}

func (p *ObjectLifecyclePlanner) Plan(key string, meta Meta, now time.Time) (Action, error) {
	return Action{}, errNotImplemented
}

func (p *ObjectLifecyclePlanner) ExpireAt(rule Rule, meta Meta) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

func (p *ObjectLifecyclePlanner) NoncurrentPlan(key string, versions []Version, now time.Time) ([]Action, error) {
	return nil, errNotImplemented
}

func (p *ObjectLifecyclePlanner) AbortMultipart(key string, uploads []Upload, now time.Time) []string {
	return nil
}

func (p *ObjectLifecyclePlanner) Validate() error {
	return errNotImplemented
}

func (p *ObjectLifecyclePlanner) SetClockSkew(d time.Duration) error {
	return errNotImplemented
}

func (p *ObjectLifecyclePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *ObjectLifecyclePlanner) Restore(data []byte) error {
	return errNotImplemented
}
