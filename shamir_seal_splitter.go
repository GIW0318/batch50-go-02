package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidThreshold       = errors.New("invalid share threshold")
	ErrInvalidTotal           = errors.New("invalid share total")
	ErrShareLimit             = errors.New("share total limit reached")
	ErrEmptySecret            = errors.New("secret is empty")
	ErrSecretTooLarge         = errors.New("secret exceeds size limit")
	ErrInvalidShareIndex      = errors.New("share index out of range")
	ErrShareTampered          = errors.New("share digest mismatch")
	ErrInsufficientShares     = errors.New("not enough shares")
	ErrShareMismatch          = errors.New("shares belong to another batch")
	ErrThresholdMismatch      = errors.New("share threshold does not match")
	ErrThresholdLocked        = errors.New("threshold is locked by existing shares")
	ErrBlankEnvelope          = errors.New("envelope id is required")
	ErrEnvelopeExists         = errors.New("envelope already sealed")
	ErrEnvelopeNotFound       = errors.New("envelope not found")
	ErrEnvelopeDigestMismatch = errors.New("recovered secret does not match envelope digest")
	ErrBadSnapshot            = errors.New("invalid splitter snapshot")
)

type SplitterConfig struct {
	MaxShares      int
	MaxThreshold   int
	MaxSecretBytes int
}

type Share struct {
	Index      int    `json:"index"`
	Threshold  int    `json:"threshold"`
	Total      int    `json:"total"`
	Generation string `json:"generation"`
	Payload    []byte `json:"payload"`
	Digest     string `json:"digest"`
}

type Envelope struct {
	ID        string `json:"id"`
	Threshold int    `json:"threshold"`
	Total     int    `json:"total"`
	Opened    bool   `json:"opened"`
	Digest    string `json:"digest"`
}

type SplitterStats struct {
	Threshold int `json:"threshold"`
	Shares    int `json:"shares"`
	Sealed    int `json:"sealed"`
	Unsealed  int `json:"unsealed"`
	Rotations int `json:"rotations"`
	Tampered  int `json:"tampered"`
}

type ShamirSealSplitter struct {
	cfg SplitterConfig
}

func NewShamirSealSplitter(cfg SplitterConfig) *ShamirSealSplitter {
	return &ShamirSealSplitter{cfg: cfg}
}

func (s *ShamirSealSplitter) SetThreshold(n int) error {
	return errNotImplemented
}

func (s *ShamirSealSplitter) Split(secret []byte, threshold, total int) ([]Share, error) {
	return nil, errNotImplemented
}

func (s *ShamirSealSplitter) Combine(shares []Share) ([]byte, error) {
	return nil, errNotImplemented
}

func (s *ShamirSealSplitter) VerifyShare(share Share) error {
	return errNotImplemented
}

func (s *ShamirSealSplitter) Rotate(secret []byte) ([]Share, error) {
	return nil, errNotImplemented
}

func (s *ShamirSealSplitter) Seal(id string, secret []byte) (Envelope, error) {
	return Envelope{}, errNotImplemented
}

func (s *ShamirSealSplitter) Unseal(env Envelope, shares []Share) ([]byte, error) {
	return nil, errNotImplemented
}

func (s *ShamirSealSplitter) Stats() SplitterStats {
	return SplitterStats{}
}

func (s *ShamirSealSplitter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (s *ShamirSealSplitter) Restore(data []byte) error {
	return errNotImplemented
}
