package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-app-server2-02"
)

var uploadNow = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

func uploadLimits() impl.UploadLimits {
	return impl.UploadLimits{
		MinPartSize:   5,
		MaxParts:      4,
		MaxTotalBytes: 100,
		SessionTTL:    30 * time.Minute,
	}
}

func newUpload(t *testing.T, limits impl.UploadLimits, objectKey string) (*impl.MultipartUploadLedger, impl.UploadSession) {
	t.Helper()
	ledger := impl.NewMultipartUploadLedger(limits)
	session, err := ledger.Create(objectKey, uploadNow)
	if err != nil {
		t.Fatalf("Create(%q) failed: %v", objectKey, err)
	}
	return ledger, session
}

func TestCreateRejectsBlankObjectKey(t *testing.T) {
	ledger := impl.NewMultipartUploadLedger(uploadLimits())

	for _, key := range []string{"", "   ", "\t"} {
		if _, err := ledger.Create(key, uploadNow); !errors.Is(err, impl.ErrBlankObjectKey) {
			t.Fatalf("Create(%q) error = %v, want ErrBlankObjectKey", key, err)
		}
	}
}

func TestCreateBuildsUploadingSession(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if session.UploadID == "" {
		t.Fatal("Create returned an empty upload id")
	}
	if session.ObjectKey != "video/raw.mp4" {
		t.Fatalf("object key = %q, want video/raw.mp4", session.ObjectKey)
	}
	if session.State != impl.UploadStateUploading {
		t.Fatalf("state = %q, want %q", session.State, impl.UploadStateUploading)
	}
	if !session.CreatedAt.Equal(uploadNow) {
		t.Fatalf("created at = %v, want %v", session.CreatedAt, uploadNow)
	}
	if !session.ExpiresAt.Equal(uploadNow.Add(30 * time.Minute)) {
		t.Fatalf("expires at = %v, want %v", session.ExpiresAt, uploadNow.Add(30*time.Minute))
	}
	if session.TotalBytes != 0 || len(session.Parts) != 0 {
		t.Fatalf("new session has parts: total=%d parts=%v", session.TotalBytes, session.Parts)
	}
	stored, ok := ledger.Session(session.UploadID)
	if !ok {
		t.Fatalf("Session(%q) not found after Create", session.UploadID)
	}
	if stored.ObjectKey != session.ObjectKey || stored.State != impl.UploadStateUploading {
		t.Fatalf("stored session = %+v, want the created session", stored)
	}
}

func TestPutPartRejectsInvalidNumberAndUnknownSession(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	for _, number := range []int{0, -1} {
		if _, err := ledger.PutPart(session.UploadID, number, "digest-1", 5, uploadNow); !errors.Is(err, impl.ErrInvalidPartNumber) {
			t.Fatalf("PutPart number %d error = %v, want ErrInvalidPartNumber", number, err)
		}
	}
	if _, err := ledger.PutPart("missing-upload", 1, "digest-1", 5, uploadNow); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("PutPart on unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestPutPartListsPartsInNumberOrder(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 2, "digest-2", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 2 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 3, "digest-3", 7, uploadNow); err != nil {
		t.Fatalf("PutPart 3 failed: %v", err)
	}
	parts, err := ledger.Parts(session.UploadID)
	if err != nil {
		t.Fatalf("Parts failed: %v", err)
	}
	if len(parts) != 3 {
		t.Fatalf("Parts length = %d, want 3", len(parts))
	}
	for i, want := range []int{1, 2, 3} {
		if parts[i].Number != want {
			t.Fatalf("parts[%d].Number = %d, want %d", i, parts[i].Number, want)
		}
	}
	if parts[0].Digest != "digest-1" || parts[2].Digest != "digest-3" {
		t.Fatalf("part digests not preserved: %+v", parts)
	}
	total, err := ledger.TotalBytes(session.UploadID)
	if err != nil {
		t.Fatalf("TotalBytes failed: %v", err)
	}
	if total != 17 {
		t.Fatalf("TotalBytes = %d, want 17", total)
	}
}

func TestPutPartRejectsDigestConflict(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-a", 5, uploadNow); err != nil {
		t.Fatalf("first PutPart failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 1, "digest-b", 7, uploadNow); !errors.Is(err, impl.ErrDigestConflict) {
		t.Fatalf("conflicting PutPart error = %v, want ErrDigestConflict", err)
	}
	parts, err := ledger.Parts(session.UploadID)
	if err != nil {
		t.Fatalf("Parts failed: %v", err)
	}
	if len(parts) != 1 || parts[0].Digest != "digest-a" || parts[0].Size != 5 {
		t.Fatalf("parts after conflict = %+v, want original digest-a size 5", parts)
	}
	total, err := ledger.TotalBytes(session.UploadID)
	if err != nil {
		t.Fatalf("TotalBytes failed: %v", err)
	}
	if total != 5 {
		t.Fatalf("TotalBytes after conflict = %d, want 5", total)
	}
}

func TestPutPartEnforcesPartCountLimit(t *testing.T) {
	limits := uploadLimits()
	limits.MaxParts = 4
	limits.MaxTotalBytes = 1000
	ledger, session := newUpload(t, limits, "video/raw.mp4")

	for number := 1; number <= 4; number++ {
		if _, err := ledger.PutPart(session.UploadID, number, fmt.Sprintf("digest-%d", number), 5, uploadNow); err != nil {
			t.Fatalf("PutPart %d failed: %v", number, err)
		}
	}
	if _, err := ledger.PutPart(session.UploadID, 5, "digest-5", 5, uploadNow); !errors.Is(err, impl.ErrPartLimit) {
		t.Fatalf("fifth part error = %v, want ErrPartLimit", err)
	}
	parts, err := ledger.Parts(session.UploadID)
	if err != nil {
		t.Fatalf("Parts failed: %v", err)
	}
	if len(parts) != 4 {
		t.Fatalf("Parts length after rejected part = %d, want 4", len(parts))
	}
}

func TestPutPartEnforcesTotalBytesLimit(t *testing.T) {
	limits := uploadLimits()
	limits.MaxParts = 10
	limits.MaxTotalBytes = 100
	ledger, session := newUpload(t, limits, "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 60, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 2, "digest-2", 60, uploadNow); !errors.Is(err, impl.ErrTotalBytesExceeded) {
		t.Fatalf("over-size PutPart error = %v, want ErrTotalBytesExceeded", err)
	}
	total, err := ledger.TotalBytes(session.UploadID)
	if err != nil {
		t.Fatalf("TotalBytes failed: %v", err)
	}
	if total != 60 {
		t.Fatalf("TotalBytes after rejected part = %d, want 60", total)
	}
	parts, err := ledger.Parts(session.UploadID)
	if err != nil {
		t.Fatalf("Parts failed: %v", err)
	}
	if len(parts) != 1 {
		t.Fatalf("Parts length after rejected part = %d, want 1", len(parts))
	}
}

func TestCompleteRejectsMissingSegment(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 3, "digest-3", 7, uploadNow); err != nil {
		t.Fatalf("PutPart 3 failed: %v", err)
	}
	if _, err := ledger.Complete(session.UploadID, uploadNow.Add(time.Minute)); !errors.Is(err, impl.ErrPartsNotContiguous) {
		t.Fatalf("Complete with gap error = %v, want ErrPartsNotContiguous", err)
	}
	stored, ok := ledger.Session(session.UploadID)
	if !ok || stored.State != impl.UploadStateUploading {
		t.Fatalf("session after failed Complete = %+v ok=%v, want uploading", stored, ok)
	}
}

func TestCompleteRejectsSmallNonFinalPart(t *testing.T) {
	limits := uploadLimits()
	limits.MinPartSize = 5
	ledger, session := newUpload(t, limits, "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 3, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 2, "digest-2", 7, uploadNow); err != nil {
		t.Fatalf("PutPart 2 failed: %v", err)
	}
	if _, err := ledger.Complete(session.UploadID, uploadNow.Add(time.Minute)); !errors.Is(err, impl.ErrPartTooSmall) {
		t.Fatalf("Complete with small first part error = %v, want ErrPartTooSmall", err)
	}
}

func TestCompleteSealsManifest(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	for _, item := range []struct {
		number int
		size   int64
	}{{1, 5}, {2, 5}, {3, 7}} {
		if _, err := ledger.PutPart(session.UploadID, item.number, fmt.Sprintf("digest-%d", item.number), item.size, uploadNow); err != nil {
			t.Fatalf("PutPart %d failed: %v", item.number, err)
		}
	}
	completed, err := ledger.Complete(session.UploadID, uploadNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if completed.State != impl.UploadStateCompleted {
		t.Fatalf("state = %q, want %q", completed.State, impl.UploadStateCompleted)
	}
	if completed.ETag == "" {
		t.Fatal("completed session has an empty etag")
	}
	if completed.TotalBytes != 17 || len(completed.Parts) != 3 {
		t.Fatalf("completed manifest = total %d parts %d, want 17 and 3", completed.TotalBytes, len(completed.Parts))
	}
	etag, err := ledger.ETag(session.UploadID)
	if err != nil {
		t.Fatalf("ETag failed: %v", err)
	}
	if etag != completed.ETag {
		t.Fatalf("ETag = %q, want %q", etag, completed.ETag)
	}
	if _, err := ledger.Complete(session.UploadID, uploadNow.Add(2*time.Minute)); !errors.Is(err, impl.ErrSessionCompleted) {
		t.Fatalf("second Complete error = %v, want ErrSessionCompleted", err)
	}
}

func TestAbortBlocksLaterParts(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if err := ledger.Abort(session.UploadID, uploadNow.Add(time.Second)); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	stored, ok := ledger.Session(session.UploadID)
	if !ok || stored.State != impl.UploadStateAborted {
		t.Fatalf("session after Abort = %+v ok=%v, want aborted", stored, ok)
	}
	if _, err := ledger.PutPart(session.UploadID, 2, "digest-2", 5, uploadNow); !errors.Is(err, impl.ErrSessionAborted) {
		t.Fatalf("PutPart after Abort error = %v, want ErrSessionAborted", err)
	}
	if _, err := ledger.Complete(session.UploadID, uploadNow); !errors.Is(err, impl.ErrSessionAborted) {
		t.Fatalf("Complete after Abort error = %v, want ErrSessionAborted", err)
	}
	if err := ledger.Abort(session.UploadID, uploadNow); !errors.Is(err, impl.ErrSessionAborted) {
		t.Fatalf("second Abort error = %v, want ErrSessionAborted", err)
	}
}

func TestReapDropsExpiredSession(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if got := ledger.Reap(uploadNow.Add(31 * time.Minute)); got != 1 {
		t.Fatalf("Reap result = %d, want 1", got)
	}
	if _, ok := ledger.Session(session.UploadID); ok {
		t.Fatal("expired session is still readable")
	}
	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 5, uploadNow); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("PutPart after Reap error = %v, want ErrSessionNotFound", err)
	}
}

func TestConcurrentPutPartsAllRegistered(t *testing.T) {
	limits := uploadLimits()
	limits.MaxParts = 16
	limits.MaxTotalBytes = 1000
	ledger, session := newUpload(t, limits, "video/raw.mp4")

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			number := idx + 1
			_, errs[idx] = ledger.PutPart(session.UploadID, number, fmt.Sprintf("digest-%d", number), 5, uploadNow)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d PutPart failed: %v", i, err)
		}
	}
	parts, err := ledger.Parts(session.UploadID)
	if err != nil {
		t.Fatalf("Parts failed: %v", err)
	}
	if len(parts) != workers {
		t.Fatalf("Parts length = %d, want %d", len(parts), workers)
	}
	for i, part := range parts {
		if part.Number != i+1 {
			t.Fatalf("parts[%d].Number = %d, want %d", i, part.Number, i+1)
		}
	}
	total, err := ledger.TotalBytes(session.UploadID)
	if err != nil {
		t.Fatalf("TotalBytes failed: %v", err)
	}
	if total != int64(workers*5) {
		t.Fatalf("TotalBytes = %d, want %d", total, workers*5)
	}
}

func TestSnapshotRestoreKeepsSealedManifest(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if _, err := ledger.PutPart(session.UploadID, 1, "digest-1", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 1 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 2, "digest-2", 5, uploadNow); err != nil {
		t.Fatalf("PutPart 2 failed: %v", err)
	}
	if _, err := ledger.PutPart(session.UploadID, 3, "digest-3", 7, uploadNow); err != nil {
		t.Fatalf("PutPart 3 failed: %v", err)
	}
	completed, err := ledger.Complete(session.UploadID, uploadNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	snapshot, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := impl.NewMultipartUploadLedger(uploadLimits())
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.Session(session.UploadID)
	if !ok || stored.State != impl.UploadStateCompleted {
		t.Fatalf("restored session = %+v ok=%v, want completed", stored, ok)
	}
	if stored.ETag != completed.ETag || stored.TotalBytes != 17 {
		t.Fatalf("restored manifest = etag %q total %d, want %q and 17", stored.ETag, stored.TotalBytes, completed.ETag)
	}
	etag, err := restored.ETag(session.UploadID)
	if err != nil {
		t.Fatalf("ETag after Restore failed: %v", err)
	}
	if etag != completed.ETag {
		t.Fatalf("restored ETag = %q, want %q", etag, completed.ETag)
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	ledger, session := newUpload(t, uploadLimits(), "video/raw.mp4")

	if err := ledger.Restore([]byte("{not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("broken snapshot error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := ledger.Session(session.UploadID); !ok {
		t.Fatal("failed Restore wiped the existing session")
	}
}
