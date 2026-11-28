package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidVersion  = errors.New("invalid schema version")
	ErrStepExists      = errors.New("migration step already registered")
	ErrEmptyStep       = errors.New("migration step has no operations")
	ErrStepTooWide     = errors.New("migration step exceeds the field limit")
	ErrMissingStep     = errors.New("migration step is missing")
	ErrUnknownVersion  = errors.New("unknown schema version")
	ErrChainTooLong    = errors.New("migration chain exceeds the jump limit")
	ErrInvalidLimit    = errors.New("invalid limit")
	ErrMalformedSave   = errors.New("malformed save payload")
	ErrChecksum        = errors.New("save checksum mismatch")
	ErrPayloadTooLarge = errors.New("save payload exceeds the size limit")
	ErrBadSnapshot     = errors.New("invalid stepper snapshot")
)

// Step is one data-driven migration from a source version to the next one.
type Step struct {
	Rename map[string]string `json:"rename,omitempty"`
	Add    map[string]any    `json:"add,omitempty"`
	Drop   []string          `json:"drop,omitempty"`
}

// Envelope is the wire form of one save payload.
type Envelope struct {
	Version  int            `json:"version"`
	Checksum string         `json:"checksum"`
	Doc      map[string]any `json:"doc"`
}

// Result describes one completed migration.
type Result struct {
	From   int            `json:"from"`
	To     int            `json:"to"`
	Steps  []int          `json:"steps"`
	Digest string         `json:"digest"`
	Doc    map[string]any `json:"doc"`
}

// StepperConfig carries the hard limits of one stepper instance.
type StepperConfig struct {
	MaxPayloadBytes int
	MaxStepFields   int
	MaxChain        int
	MaxJump         int
}

// SaveSchemaStepper migrates save documents version by version.
type SaveSchemaStepper struct {
	cfg StepperConfig
}

func NewSaveSchemaStepper(cfg StepperConfig) *SaveSchemaStepper {
	return &SaveSchemaStepper{cfg: cfg}
}

func (s *SaveSchemaStepper) Register(from int, step Step) error {
	return errNotImplemented
}

func (s *SaveSchemaStepper) Current() int {
	return 0
}

func (s *SaveSchemaStepper) Plan(from int) ([]int, error) {
	return nil, errNotImplemented
}

func (s *SaveSchemaStepper) Migrate(payload []byte) (Result, error) {
	return Result{}, errNotImplemented
}

func (s *SaveSchemaStepper) DryRun(payload []byte) (Result, error) {
	return Result{}, errNotImplemented
}

func (s *SaveSchemaStepper) Verify(payload []byte) error {
	return errNotImplemented
}

func (s *SaveSchemaStepper) PreserveUnknown(on bool) error {
	return errNotImplemented
}

func (s *SaveSchemaStepper) SetMaxJump(n int) error {
	return errNotImplemented
}

func (s *SaveSchemaStepper) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *SaveSchemaStepper) Restore(data []byte) error {
	return errNotImplemented
}

// Encode builds a save payload with a freshly computed checksum.
func Encode(version int, doc map[string]any) ([]byte, error) {
	return nil, errNotImplemented
}

// Checksum returns the stable digest of a save document.
func Checksum(doc map[string]any) (string, error) {
	return "", errNotImplemented
}
