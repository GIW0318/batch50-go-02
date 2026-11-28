package task

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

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

var errSessionNotCompleted = errors.New("upload session is not completed")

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
	return &MultipartUploadLedger{
		limits:   limits,
		sessions: make(map[string]UploadSession),
	}
}

func (l *MultipartUploadLedger) Create(objectKey string, now time.Time) (UploadSession, error) {
	if isBlankObjectKey(objectKey) {
		return UploadSession{}, ErrBlankObjectKey
	}

	uploadID, err := newUploadID()
	if err != nil {
		return UploadSession{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	session := UploadSession{
		UploadID:  uploadID,
		ObjectKey: objectKey,
		State:     UploadStateUploading,
		Parts:     []Part{},
		CreatedAt: now,
		ExpiresAt: now.Add(l.limits.SessionTTL),
	}
	l.sessions[uploadID] = session
	return cloneSession(session), nil
}

func (l *MultipartUploadLedger) PutPart(uploadID string, number int, digest string, size int64, now time.Time) (Part, error) {
	if number < 1 {
		return Part{}, ErrInvalidPartNumber
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return Part{}, ErrSessionNotFound
	}
	switch session.State {
	case UploadStateCompleted:
		return Part{}, ErrSessionCompleted
	case UploadStateAborted:
		return Part{}, ErrSessionAborted
	}

	for _, part := range session.Parts {
		if part.Number != number {
			continue
		}
		if part.Digest != digest {
			return Part{}, ErrDigestConflict
		}
		return part, nil
	}

	if len(session.Parts) >= l.limits.MaxParts {
		return Part{}, ErrPartLimit
	}
	if session.TotalBytes+size > l.limits.MaxTotalBytes {
		return Part{}, ErrTotalBytesExceeded
	}

	part := Part{Number: number, Digest: digest, Size: size}
	session.Parts = append(session.Parts, part)
	sort.Slice(session.Parts, func(i, j int) bool {
		return session.Parts[i].Number < session.Parts[j].Number
	})
	session.TotalBytes += size
	l.sessions[uploadID] = session
	return part, nil
}

func (l *MultipartUploadLedger) Parts(uploadID string) ([]Part, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return nil, ErrSessionNotFound
	}
	return cloneParts(session.Parts), nil
}

func (l *MultipartUploadLedger) TotalBytes(uploadID string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	return session.TotalBytes, nil
}

func (l *MultipartUploadLedger) Complete(uploadID string, now time.Time) (UploadSession, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return UploadSession{}, ErrSessionNotFound
	}
	switch session.State {
	case UploadStateCompleted:
		return UploadSession{}, ErrSessionCompleted
	case UploadStateAborted:
		return UploadSession{}, ErrSessionAborted
	}

	if len(session.Parts) == 0 {
		return UploadSession{}, ErrNoParts
	}
	for index, part := range session.Parts {
		if part.Number != index+1 {
			return UploadSession{}, ErrPartsNotContiguous
		}
	}

	finalIndex := len(session.Parts) - 1
	for index, part := range session.Parts {
		if index != finalIndex && part.Size < l.limits.MinPartSize {
			return UploadSession{}, ErrPartTooSmall
		}
	}

	session.State = UploadStateCompleted
	session.ETag = buildETag(session.Parts)
	session.Parts = cloneParts(session.Parts)
	l.sessions[uploadID] = session
	return cloneSession(session), nil
}

func (l *MultipartUploadLedger) Abort(uploadID string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case UploadStateCompleted:
		return ErrSessionCompleted
	case UploadStateAborted:
		return ErrSessionAborted
	}

	session.State = UploadStateAborted
	l.sessions[uploadID] = session
	return nil
}

func (l *MultipartUploadLedger) Session(uploadID string) (UploadSession, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return UploadSession{}, false
	}
	return cloneSession(session), true
}

func (l *MultipartUploadLedger) ETag(uploadID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[uploadID]
	if !ok {
		return "", ErrSessionNotFound
	}
	if session.State != UploadStateCompleted {
		return "", errSessionNotCompleted
	}
	return session.ETag, nil
}

func (l *MultipartUploadLedger) Reap(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	reaped := 0
	for uploadID, session := range l.sessions {
		if session.State == UploadStateCompleted {
			continue
		}
		if !now.Before(session.ExpiresAt) {
			delete(l.sessions, uploadID)
			reaped++
		}
	}
	return reaped
}

type ledgerSnapshot struct {
	Version  int                      `json:"version"`
	Limits   UploadLimits             `json:"limits"`
	Sessions map[string]UploadSession `json:"sessions"`
}

func (l *MultipartUploadLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	sessions := make(map[string]UploadSession, len(l.sessions))
	for uploadID, session := range l.sessions {
		sessions[uploadID] = cloneSession(session)
	}
	data, err := json.Marshal(ledgerSnapshot{
		Version:  1,
		Limits:   l.limits,
		Sessions: sessions,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *MultipartUploadLedger) Restore(data []byte) error {
	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Sessions == nil {
		return ErrBadSnapshot
	}

	sessions := make(map[string]UploadSession, len(snapshot.Sessions))
	for uploadID, session := range snapshot.Sessions {
		if uploadID == "" || session.UploadID != uploadID || !validSnapshotState(session.State) {
			return ErrBadSnapshot
		}
		if !validSnapshotParts(session) {
			return ErrBadSnapshot
		}
		sessions[uploadID] = cloneSession(session)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.limits = snapshot.Limits
	l.sessions = sessions
	return nil
}

func isBlankObjectKey(objectKey string) bool {
	for _, r := range objectKey {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\v' && r != '\f' {
			return false
		}
	}
	return true
}

func newUploadID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("upload-%d", time.Now().UnixNano()), nil
	}
	return hex.EncodeToString(raw[:]), nil
}

func buildETag(parts []Part) string {
	hash := md5.New()
	for _, part := range parts {
		hash.Write([]byte(part.Digest))
		fmt.Fprintf(hash, "%d:", part.Number)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func cloneParts(parts []Part) []Part {
	if len(parts) == 0 {
		return []Part{}
	}
	cloned := make([]Part, len(parts))
	copy(cloned, parts)
	return cloned
}

func cloneSession(session UploadSession) UploadSession {
	session.Parts = cloneParts(session.Parts)
	return session
}

func validSnapshotState(state string) bool {
	switch state {
	case UploadStateUploading, UploadStateCompleted, UploadStateAborted:
		return true
	default:
		return false
	}
}

func validSnapshotParts(session UploadSession) bool {
	var total int64
	previous := 0
	for _, part := range session.Parts {
		if part.Number < 1 || part.Number <= previous {
			return false
		}
		previous = part.Number
		total += part.Size
	}
	if total != session.TotalBytes {
		return false
	}
	if session.State == UploadStateCompleted && session.ETag == "" {
		return false
	}
	return true
}
