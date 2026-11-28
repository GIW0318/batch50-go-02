package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	CodeTokenReplay    = "token_replay"
	CodeTokenReuse     = "token_reuse"
	CodeQueryLeak      = "query_leak"
	CodeCookieScope    = "cookie_scope"
	CodeCookieSameSite = "cookie_samesite"
	CodeCookieHTTPOnly = "cookie_httponly"
	CodeCookieSecure   = "cookie_secure"
	CodeWeakEntropy    = "weak_entropy"
)

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

var (
	ErrBlankSession    = errors.New("session id is required")
	ErrBlankToken      = errors.New("token is required")
	ErrSampleLimit     = errors.New("sample limit reached")
	ErrUnknownSession  = errors.New("session not sampled")
	ErrBindingMismatch = errors.New("token does not match session")
	ErrBadSnapshot     = errors.New("invalid auditor snapshot")
)

type AuditConfig struct {
	MaxSamples     int
	MinTokenLength int
	MinEntropyBits int
}

type SessionID string

type Cookie struct {
	Name     string
	Domain   string
	SameSite string
	Secure   bool
	HTTPOnly bool
}

type Sample struct {
	Session    SessionID
	Token      string
	QueryToken string
	FormToken  string
	Cookie     Cookie
}

type TokenUse struct {
	Token     string
	Session   SessionID
	FromQuery bool
}

type Finding struct {
	Code     string
	Severity string
	Session  SessionID
	Detail   string
}

type Report struct {
	Samples  int
	Findings int
	Clean    bool
}

type CsrfTokenAuditor struct {
	cfg AuditConfig
}

func NewCsrfTokenAuditor(cfg AuditConfig) *CsrfTokenAuditor {
	return &CsrfTokenAuditor{cfg: cfg}
}

func (a *CsrfTokenAuditor) AddSample(s Sample) error {
	return errNotImplemented
}

func (a *CsrfTokenAuditor) SampleCount() int {
	return 0
}

func (a *CsrfTokenAuditor) Entropy(sess SessionID) int {
	return 0
}

func (a *CsrfTokenAuditor) EntropyTier(sess SessionID) string {
	return ""
}

func (a *CsrfTokenAuditor) CheckBinding(token string, sess SessionID) error {
	return errNotImplemented
}

func (a *CsrfTokenAuditor) CheckReuse(tokens []TokenUse) []Finding {
	return nil
}

func (a *CsrfTokenAuditor) CheckCookie(s Sample) []Finding {
	return nil
}

func (a *CsrfTokenAuditor) PlanSessions(ids []SessionID) ([]SessionID, []SessionID) {
	return nil, nil
}

func (a *CsrfTokenAuditor) Report() Report {
	return Report{}
}

func (a *CsrfTokenAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *CsrfTokenAuditor) Restore(data []byte) error {
	return errNotImplemented
}
