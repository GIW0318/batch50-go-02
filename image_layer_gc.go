package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidDigest   = errors.New("invalid digest")
	ErrBlobExists      = errors.New("blob already stored")
	ErrBlobMissing     = errors.New("blob not stored")
	ErrManifestExists  = errors.New("manifest already stored")
	ErrManifestMissing = errors.New("manifest not stored")
	ErrLayerLimit      = errors.New("layer count limit reached")
	ErrManifestLimit   = errors.New("manifest limit reached")
	ErrTagLimit        = errors.New("tag limit reached")
	ErrTagMissing      = errors.New("tag not found")
	ErrInvalidTTL      = errors.New("lease ttl must be positive")
	ErrLeaseUnknown    = errors.New("lease not found")
	ErrBadRetention    = errors.New("invalid retention policy")
	ErrBudgetNegative  = errors.New("sweep budget must not be negative")
	ErrBadSnapshot     = errors.New("invalid registry snapshot")
)

// Limits caps registry bookkeeping.
type Limits struct {
	MaxBlobs     int
	MaxManifests int
	MaxLayers    int
	MaxTags      int
}

// Retention keeps freshly written blobs alive for a grace period.
type Retention struct {
	KeepBlobs time.Duration
}

// MarkSet is the reachability result of one marking pass.
type MarkSet struct {
	Roots     []string
	Reachable []string
	Dangling  []string
	Missing   []string
	Cycles    []string
}

// Report is the outcome of one sweep pass.
type Report struct {
	Deleted    []string
	FreedBytes int64
	Remaining  int
	Skipped    int
}

// Lease pins one blob for an in-flight upload or copy.
type Lease struct {
	ID        string
	Blob      string
	ExpiresAt time.Time
}

type ImageLayerGc struct {
	limits Limits
}

func NewImageLayerGc(limits Limits) *ImageLayerGc {
	return &ImageLayerGc{limits: limits}
}

func (g *ImageLayerGc) SetClock(now time.Time) {}

func (g *ImageLayerGc) PutBlob(digest string, size int64) error {
	return errNotImplemented
}

func (g *ImageLayerGc) PutManifest(digest string, refs []string, layers []string) error {
	return errNotImplemented
}

func (g *ImageLayerGc) Tag(repo, tag, digest string) error {
	return errNotImplemented
}

func (g *ImageLayerGc) Untag(repo, tag string) error {
	return errNotImplemented
}

func (g *ImageLayerGc) RefCount(blob string) int {
	return 0
}

func (g *ImageLayerGc) Mark() (MarkSet, error) {
	return MarkSet{}, errNotImplemented
}

func (g *ImageLayerGc) Sweep(now time.Time, budget int64) (Report, error) {
	return Report{}, errNotImplemented
}

func (g *ImageLayerGc) Acquire(blob string, ttl time.Duration) (Lease, error) {
	return Lease{}, errNotImplemented
}

func (g *ImageLayerGc) Release(lease string) error {
	return errNotImplemented
}

func (g *ImageLayerGc) SetRetention(r Retention) error {
	return errNotImplemented
}

func (g *ImageLayerGc) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *ImageLayerGc) Restore(data []byte) error {
	return errNotImplemented
}
