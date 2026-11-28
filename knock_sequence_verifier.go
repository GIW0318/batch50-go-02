package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankPolicy         = errors.New("policy name is required")
	ErrEmptySequence       = errors.New("policy port sequence is empty")
	ErrInvalidPort         = errors.New("knock port is invalid")
	ErrDuplicatePort       = errors.New("policy contains a duplicate port")
	ErrPolicyPortsExceeded = errors.New("policy port count exceeds limit")
	ErrDuplicatePolicy     = errors.New("policy name already registered")
	ErrFirstPortConflict   = errors.New("policy first port already used")
	ErrPolicyNotFound      = errors.New("policy not found")
	ErrSourceNotFound      = errors.New("source not tracked")
	ErrSourceLimit         = errors.New("tracked source limit reached")
	ErrNoPolicyMatch       = errors.New("no policy starts with this port")
	ErrOutOfOrder          = errors.New("knock port is out of order")
	ErrWindowExpired       = errors.New("knock arrived outside the sequence window")
	ErrSourceLocked        = errors.New("source is locked")
	ErrIncompleteSequence  = errors.New("knock sequence is not complete")
	ErrTicketNotFound      = errors.New("ticket not found")
	ErrTicketMismatch      = errors.New("ticket belongs to another source")
	ErrTicketUsed          = errors.New("ticket already used")
	ErrTicketExpired       = errors.New("ticket expired")
	ErrBadSnapshot         = errors.New("invalid knock verifier snapshot")
)

// VerifierConfig 是敲门校验器的硬上限配置。
type VerifierConfig struct {
	MaxSources     int
	MaxFailures    int
	LockDuration   time.Duration
	MaxPolicyPorts int
	DefaultWindow  time.Duration
	IdleRetention  time.Duration
}

// Progress 是单个源地址的敲门进度。
type Progress struct {
	Source      string    `json:"source"`
	Policy      string    `json:"policy"`
	Step        int       `json:"step"`
	Ignored     int       `json:"ignored"`
	Failures    int       `json:"failures"`
	Completed   bool      `json:"completed"`
	Locked      bool      `json:"locked"`
	LastKnockAt time.Time `json:"last_knock_at"`
}

// KnockSequenceVerifier 按源地址维护敲门序列与放行票据。
type KnockSequenceVerifier struct {
	cfg VerifierConfig
}

func NewKnockSequenceVerifier(cfg VerifierConfig) *KnockSequenceVerifier {
	return &KnockSequenceVerifier{cfg: cfg}
}

func (v *KnockSequenceVerifier) RegisterPolicy(name string, ports []int, window time.Duration) error {
	return errNotImplemented
}

func (v *KnockSequenceVerifier) Policies() []string {
	return nil
}

func (v *KnockSequenceVerifier) Knock(source string, port int, at time.Time) (Progress, error) {
	return Progress{}, errNotImplemented
}

func (v *KnockSequenceVerifier) Status(source string) (Progress, error) {
	return Progress{}, errNotImplemented
}

func (v *KnockSequenceVerifier) IssueTicket(source string) (string, error) {
	return "", errNotImplemented
}

func (v *KnockSequenceVerifier) ConsumeTicket(source, ticket string) error {
	return errNotImplemented
}

func (v *KnockSequenceVerifier) Lock(source string) error {
	return errNotImplemented
}

func (v *KnockSequenceVerifier) Sweep(now time.Time) int {
	return 0
}

func (v *KnockSequenceVerifier) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (v *KnockSequenceVerifier) Restore(data []byte) error {
	return errNotImplemented
}
