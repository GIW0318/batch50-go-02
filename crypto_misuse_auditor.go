package task

import "errors"

var errNotImplemented = errors.New("not implemented")

const (
	KindNonceReuse    = "nonce_reuse"
	KindShortTag      = "short_tag"
	KindECB           = "ecb_mode"
	KindStaticIV      = "static_iv"
	KindWeakSalt      = "weak_salt"
	KindLowIterations = "low_iterations"
)

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

var (
	ErrUnknownKind       = errors.New("unknown finding kind")
	ErrNegativeThreshold = errors.New("threshold must not be negative")
	ErrBlankKeyID        = errors.New("key id is required")
	ErrBlankFile         = errors.New("file name is required")
	ErrSitesPerKeyLimit  = errors.New("linked site limit reached")
	ErrBadSnapshot       = errors.New("invalid auditor snapshot")
)

type AuditConfig struct {
	MaxSitesPerRound   int
	MaxFindingsPerFile int
	MaxSitesPerKey     int
}

type CallSite struct {
	File       string
	Line       int
	Mode       string
	IV         string
	Nonce      string
	KeyID      string
	TagBits    int
	SaltBytes  int
	Iterations int
}

type Finding struct {
	Kind     string
	Severity string
	File     string
	Line     int
	KeyID    string
	Evidence []string
}

type Report struct {
	Scope      string
	Sites      int
	Findings   int
	Partial    int
	BySeverity map[string]int
}

type Coverage struct {
	Scanned int
	Partial int
	Skipped int
}

type CryptoMisuseAuditor struct {
	cfg AuditConfig
}

func NewCryptoMisuseAuditor(cfg AuditConfig) *CryptoMisuseAuditor {
	return &CryptoMisuseAuditor{cfg: cfg}
}

func (a *CryptoMisuseAuditor) SetThreshold(kind string, v int) error {
	return errNotImplemented
}

func (a *CryptoMisuseAuditor) Threshold(kind string) int {
	return 0
}

func (a *CryptoMisuseAuditor) ScanSite(site CallSite) []Finding {
	return nil
}

func (a *CryptoMisuseAuditor) ScanFile(path string, sites []CallSite) []Finding {
	return nil
}

func (a *CryptoMisuseAuditor) LinkKey(keyID string, sites []CallSite) error {
	return errNotImplemented
}

func (a *CryptoMisuseAuditor) LinkedSites(keyID string) []string {
	return nil
}

func (a *CryptoMisuseAuditor) Dedupe(findings []Finding) []Finding {
	return nil
}

func (a *CryptoMisuseAuditor) Report(scope string) Report {
	return Report{}
}

func (a *CryptoMisuseAuditor) Coverage() Coverage {
	return Coverage{}
}

func (a *CryptoMisuseAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *CryptoMisuseAuditor) Restore(data []byte) error {
	return errNotImplemented
}
