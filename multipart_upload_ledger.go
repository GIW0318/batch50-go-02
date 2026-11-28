package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	UploadStateUploading = "uploading"
	UploadStateCompleted = "completed"
	UploadStateAborted   = "aborted"
)

var (
	ErrBlankObjectKey     = errors.New("object key is required")
	ErrInvalidPartNumber  = errors.New("invalid part number")
	ErrSessionNotFound    = errors.New("upload session not found")
	ErrSessionCompleted   = errors.New("upload session already completed")
	ErrSessionAborted     = errors.New("upload session aborted")
	ErrDigestConflict     = errors.New("part digest conflict")
	ErrPartLimit          = errors.New("part limit reached")
	ErrTotalBytesExceeded = errors.New("upload size limit exceeded")
	ErrPartsNotContiguous = errors.New("part numbers are not contiguous")
	ErrNoParts            = errors.New("upload session has no parts")
	ErrPartTooSmall       = errors.New("non-final part below minimum size")
	ErrBadSnapshot        = errors.New("invalid upload snapshot")
)

type UploadLimits struct {
	MinPartSize   int64
	MaxParts      int
	MaxTotalBytes int64
	SessionTTL    time.Duration
}

type Part struct {
	Number int    `json:"number"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type UploadSession struct {
	UploadID   string    `json:"upload_id"`
	ObjectKey  string    `json:"object_key"`
	State      string    `json:"state"`
	Parts      []Part    `json:"parts"`
	TotalBytes int64     `json:"total_bytes"`
	ETag       string    `json:"etag"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type MultipartUploadLedger struct {
	mu       sync.Mutex
	limits   UploadLimits
	sessions map[string]UploadSession
}

func NewMultipartUploadLedger(limits UploadLimits) *MultipartUploadLedger {
	return &MultipartUploadLedger{limits: limits}
}

func (l *MultipartUploadLedger) Create(objectKey string, now time.Time) (UploadSession, error) {
	return UploadSession{}, errNotImplemented
}

func (l *MultipartUploadLedger) PutPart(uploadID string, number int, digest string, size int64, now time.Time) (Part, error) {
	return Part{}, errNotImplemented
}

func (l *MultipartUploadLedger) Parts(uploadID string) ([]Part, error) {
	return nil, errNotImplemented
}

func (l *MultipartUploadLedger) TotalBytes(uploadID string) (int64, error) {
	return 0, errNotImplemented
}

func (l *MultipartUploadLedger) Complete(uploadID string, now time.Time) (UploadSession, error) {
	return UploadSession{}, errNotImplemented
}

func (l *MultipartUploadLedger) Abort(uploadID string, now time.Time) error {
	return errNotImplemented
}

func (l *MultipartUploadLedger) Session(uploadID string) (UploadSession, bool) {
	return UploadSession{}, false
}

func (l *MultipartUploadLedger) ETag(uploadID string) (string, error) {
	return "", errNotImplemented
}

func (l *MultipartUploadLedger) Reap(now time.Time) int {
	return 0
}

func (l *MultipartUploadLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *MultipartUploadLedger) Restore(data []byte) error {
	return errNotImplemented
}
