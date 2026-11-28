package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	TierCritical = "critical"
	TierHigh     = "high"
	TierMedium   = "medium"
	TierLow      = "low"
)

var (
	ErrBlankEcosystem     = errors.New("ecosystem is required")
	ErrBlankName          = errors.New("package name is required")
	ErrUnknownEcosystem   = errors.New("ecosystem has no protected packages")
	ErrDuplicateProtected = errors.New("protected package already registered")
	ErrProtectedLimit     = errors.New("protected package limit reached")
	ErrBadSnapshot        = errors.New("invalid auditor snapshot")
)

type AuditConfig struct {
	MaxProtectedPerEcosystem  int
	MaxCandidatesPerEcosystem int
	SimilarityThreshold       float64
}

type Dependency struct {
	Ecosystem string
	Name      string
	Manifest  string
}

type Score struct {
	Distance   int
	Similarity float64
	Tier       string
}

type Finding struct {
	Ecosystem  string
	Candidate  string
	Protected  string
	Distance   int
	Similarity float64
	Tier       string
	Manifests  []string
}

type PackageTyposquatAuditor struct {
	cfg AuditConfig
}

func NewPackageTyposquatAuditor(cfg AuditConfig) *PackageTyposquatAuditor {
	return &PackageTyposquatAuditor{cfg: cfg}
}

func (a *PackageTyposquatAuditor) AddProtected(ecosystem, name string) error {
	return errNotImplemented
}

func (a *PackageTyposquatAuditor) Allowlist(ecosystem, name string) error {
	return errNotImplemented
}

func (a *PackageTyposquatAuditor) IsAllowlisted(ecosystem, name string) bool {
	return false
}

func (a *PackageTyposquatAuditor) ProtectedCount(ecosystem string) int {
	return 0
}

func (a *PackageTyposquatAuditor) Normalize(name string) string {
	return ""
}

func (a *PackageTyposquatAuditor) Distance(left, right string) int {
	return 0
}

func (a *PackageTyposquatAuditor) Similarity(left, right string) float64 {
	return 0
}

func (a *PackageTyposquatAuditor) Score(candidate, protected string) (Score, error) {
	return Score{}, errNotImplemented
}

func (a *PackageTyposquatAuditor) Audit(deps []Dependency) []Finding {
	return nil
}

func (a *PackageTyposquatAuditor) Truncated(ecosystem string) bool {
	return false
}

func (a *PackageTyposquatAuditor) SortFindings(findings []Finding) []Finding {
	return nil
}

func (a *PackageTyposquatAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *PackageTyposquatAuditor) Restore(data []byte) error {
	return errNotImplemented
}
