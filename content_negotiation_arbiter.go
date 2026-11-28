package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankOffer     = errors.New("offer id and media type are required")
	ErrOfferExists    = errors.New("offer already registered")
	ErrOfferNotFound  = errors.New("offer not found")
	ErrInvalidQuality = errors.New("quality must be between zero and one")
	ErrOfferLimit     = errors.New("offer limit reached")
	ErrDefaultUnknown = errors.New("default offer is not registered")
	ErrNotAcceptable  = errors.New("no acceptable representation")
	ErrBadSnapshot    = errors.New("invalid arbiter snapshot")
	ErrBadHeader      = errors.New("malformed accept header")
)

// Offer is one response representation the service is able to produce.
type Offer struct {
	ID        string  `json:"id"`
	MediaType string  `json:"media_type"`
	Language  string  `json:"language"`
	Charset   string  `json:"charset"`
	Quality   float64 `json:"quality"`
}

// Headers carries the three Accept family request headers.
type Headers struct {
	Accept         string `json:"accept"`
	AcceptLanguage string `json:"accept_language"`
	AcceptCharset  string `json:"accept_charset"`
}

// Choice is the representation selected for a request.
type Choice struct {
	ID          string  `json:"id"`
	MediaType   string  `json:"media_type"`
	Language    string  `json:"language"`
	Charset     string  `json:"charset"`
	Quality     float64 `json:"quality"`
	Specificity int     `json:"specificity"`
	Degraded    bool    `json:"degraded"`
	Reason      string  `json:"reason"`
}

// Rank is one line of the negotiation trace, ordered best first.
type Rank struct {
	ID          string  `json:"id"`
	Quality     float64 `json:"quality"`
	Specificity int     `json:"specificity"`
	Order       int     `json:"order"`
	Reason      string  `json:"reason"`
}

// Stats counts arbitration activity since the last reset.
type Stats struct {
	Negotiations     int `json:"negotiations"`
	AcceptableChecks int `json:"acceptable_checks"`
	Rejections       int `json:"rejections"`
	Degraded         int `json:"degraded"`
}

// ArbiterConfig configures defaults and limits of an arbiter.
type ArbiterConfig struct {
	DefaultID string `json:"default_id"`
	Strict    bool   `json:"strict"`
	MaxOffers int    `json:"max_offers"`
}

// ContentNegotiationArbiter selects a response representation for a request.
type ContentNegotiationArbiter struct {
	mu     sync.Mutex
	cfg    ArbiterConfig
	strict bool
	def    string
	offers map[string]Offer
	order  []string
	stats  Stats
}

func NewContentNegotiationArbiter(cfg ArbiterConfig) *ContentNegotiationArbiter {
	return &ContentNegotiationArbiter{cfg: cfg}
}

func (a *ContentNegotiationArbiter) AddOffer(o Offer) error {
	return errNotImplemented
}

func (a *ContentNegotiationArbiter) RemoveOffer(id string) error {
	return errNotImplemented
}

func (a *ContentNegotiationArbiter) Offer(id string) (Offer, bool) {
	return Offer{}, false
}

func (a *ContentNegotiationArbiter) Offers() []Offer {
	return nil
}

func (a *ContentNegotiationArbiter) Negotiate(h Headers) (Choice, error) {
	return Choice{}, errNotImplemented
}

func (a *ContentNegotiationArbiter) Acceptable(h Headers, id string) bool {
	return false
}

func (a *ContentNegotiationArbiter) SetDefault(id string) error {
	return errNotImplemented
}

func (a *ContentNegotiationArbiter) SetStrict(on bool) error {
	return errNotImplemented
}

func (a *ContentNegotiationArbiter) Explain(h Headers) []Rank {
	return nil
}

func (a *ContentNegotiationArbiter) Stats() Stats {
	return Stats{}
}

func (a *ContentNegotiationArbiter) ResetStats() error {
	return errNotImplemented
}

func (a *ContentNegotiationArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *ContentNegotiationArbiter) Restore(data []byte) error {
	return errNotImplemented
}
