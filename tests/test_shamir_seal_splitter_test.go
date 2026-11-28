package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other-04"
)

func newSealSplitter() *impl.ShamirSealSplitter {
	return impl.NewShamirSealSplitter(impl.SplitterConfig{
		MaxShares:      6,
		MaxThreshold:   4,
		MaxSecretBytes: 64,
	})
}

func TestSplitRejectsInvalidThresholdAndTotal(t *testing.T) {
	s := newSealSplitter()
	secret := []byte("recover-me")

	if _, err := s.Split(secret, 1, 3); !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("threshold 1 error = %v, want ErrInvalidThreshold", err)
	}
	if _, err := s.Split(secret, 5, 6); !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("threshold above max error = %v, want ErrInvalidThreshold", err)
	}
	if _, err := s.Split(secret, 4, 3); !errors.Is(err, impl.ErrInvalidTotal) {
		t.Fatalf("total below threshold error = %v, want ErrInvalidTotal", err)
	}
	if _, err := s.Split(secret, 3, 7); !errors.Is(err, impl.ErrShareLimit) {
		t.Fatalf("total above share limit error = %v, want ErrShareLimit", err)
	}
}

func TestSplitRejectsEmptyOrOversizeSecret(t *testing.T) {
	s := newSealSplitter()

	if _, err := s.Split(nil, 3, 5); !errors.Is(err, impl.ErrEmptySecret) {
		t.Fatalf("nil secret error = %v, want ErrEmptySecret", err)
	}
	if _, err := s.Split([]byte{}, 3, 5); !errors.Is(err, impl.ErrEmptySecret) {
		t.Fatalf("empty secret error = %v, want ErrEmptySecret", err)
	}
	if _, err := s.Split(make([]byte, 65), 3, 5); !errors.Is(err, impl.ErrSecretTooLarge) {
		t.Fatalf("oversize secret error = %v, want ErrSecretTooLarge", err)
	}
}

func TestSplitReturnsSharesWithMetadata(t *testing.T) {
	s := newSealSplitter()

	shares, err := s.Split([]byte("abc"), 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if len(shares) != 5 {
		t.Fatalf("share count = %d, want 5", len(shares))
	}
	for i, share := range shares {
		if share.Index != i+1 {
			t.Fatalf("share %d index = %d, want %d", i, share.Index, i+1)
		}
		if share.Threshold != 3 || share.Total != 5 {
			t.Fatalf("share %d metadata threshold=%d total=%d, want 3/5", i, share.Threshold, share.Total)
		}
		if share.Generation == "" {
			t.Fatalf("share %d has an empty generation", i)
		}
		if len(share.Payload) == 0 {
			t.Fatalf("share %d has an empty payload", i)
		}
	}
}

func TestSplitEnforcesShareLimitAndDistinctPayloads(t *testing.T) {
	s := newSealSplitter()
	secret := []byte("distinct-payloads")

	shares, err := s.Split(secret, 3, 6)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if len(shares) != 6 {
		t.Fatalf("share count = %d, want 6", len(shares))
	}
	seen := make(map[string]struct{}, len(shares))
	for _, share := range shares {
		if string(share.Payload) == string(secret) {
			t.Fatal("share payload equals the plaintext secret")
		}
		key := string(share.Payload)
		if _, ok := seen[key]; ok {
			t.Fatalf("duplicate share payload for index %d", share.Index)
		}
		seen[key] = struct{}{}
	}
}

func TestVerifyShareAcceptsIntactAndDetectsTamper(t *testing.T) {
	s := newSealSplitter()
	shares, err := s.Split([]byte("verify-me"), 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if err := s.VerifyShare(shares[0]); err != nil {
		t.Fatalf("VerifyShare intact failed: %v", err)
	}

	tampered := shares[0]
	tampered.Payload = append([]byte(nil), shares[0].Payload...)
	tampered.Payload[0] ^= 0xff
	if err := s.VerifyShare(tampered); !errors.Is(err, impl.ErrShareTampered) {
		t.Fatalf("tampered share error = %v, want ErrShareTampered", err)
	}
}

func TestCombineRejectsInsufficientShares(t *testing.T) {
	s := newSealSplitter()
	shares, err := s.Split([]byte("insufficient"), 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	if _, err := s.Combine(shares[:2]); !errors.Is(err, impl.ErrInsufficientShares) {
		t.Fatalf("two shares error = %v, want ErrInsufficientShares", err)
	}
}

func TestCombineRejectsInvalidShareIndex(t *testing.T) {
	s := newSealSplitter()
	shares, err := s.Split([]byte("bad-index"), 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	zero := append([]impl.Share(nil), shares[:3]...)
	zero[0].Index = 0
	if _, err := s.Combine(zero); !errors.Is(err, impl.ErrInvalidShareIndex) {
		t.Fatalf("index zero error = %v, want ErrInvalidShareIndex", err)
	}
	high := append([]impl.Share(nil), shares[:3]...)
	high[2].Index = 6
	if _, err := s.Combine(high); !errors.Is(err, impl.ErrInvalidShareIndex) {
		t.Fatalf("index above total error = %v, want ErrInvalidShareIndex", err)
	}
}

func TestCombineReconstructsSecretFromAnySubset(t *testing.T) {
	s := newSealSplitter()
	secret := []byte("threshold-subset")
	shares, err := s.Split(secret, 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	for _, subset := range [][]impl.Share{shares[0:3], shares[1:4], shares[2:5]} {
		out, err := s.Combine(subset)
		if err != nil {
			t.Fatalf("Combine subset failed: %v", err)
		}
		if string(out) != string(secret) {
			t.Fatalf("recovered secret = %q, want %q", string(out), string(secret))
		}
	}
}

func TestCombineIsOrderIndependent(t *testing.T) {
	s := newSealSplitter()
	secret := []byte("order-free")
	shares, err := s.Split(secret, 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	reversed := []impl.Share{shares[2], shares[1], shares[0]}
	out, err := s.Combine(reversed)
	if err != nil {
		t.Fatalf("Combine reversed failed: %v", err)
	}
	if string(out) != string(secret) {
		t.Fatalf("recovered secret = %q, want %q", string(out), string(secret))
	}
}

func TestSetThresholdRejectsOutOfRangeAndLockedAfterSplit(t *testing.T) {
	s := newSealSplitter()

	if err := s.SetThreshold(1); !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("threshold 1 error = %v, want ErrInvalidThreshold", err)
	}
	if err := s.SetThreshold(5); !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("threshold above max error = %v, want ErrInvalidThreshold", err)
	}
	if err := s.SetThreshold(3); err != nil {
		t.Fatalf("SetThreshold(3) failed: %v", err)
	}
	if _, err := s.Split([]byte("locked"), 3, 5); err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if err := s.SetThreshold(4); !errors.Is(err, impl.ErrThresholdLocked) {
		t.Fatalf("threshold change after split error = %v, want ErrThresholdLocked", err)
	}
}

func TestRotateInvalidatesPreviousShares(t *testing.T) {
	s := newSealSplitter()
	oldShares, err := s.Split([]byte("first-secret"), 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	newShares, err := s.Rotate([]byte("second-secret"))
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}
	if len(newShares) != len(oldShares) {
		t.Fatalf("rotated share count = %d, want %d", len(newShares), len(oldShares))
	}
	if newShares[0].Generation == oldShares[0].Generation {
		t.Fatalf("rotated generation = %q, want a new generation", newShares[0].Generation)
	}
	if _, err := s.Combine(oldShares[:3]); !errors.Is(err, impl.ErrShareMismatch) {
		t.Fatalf("old shares error = %v, want ErrShareMismatch", err)
	}
	out, err := s.Combine(newShares[:3])
	if err != nil {
		t.Fatalf("new shares combine failed: %v", err)
	}
	if string(out) != "second-secret" {
		t.Fatalf("rotated secret = %q, want second-secret", string(out))
	}
	if got := s.Stats().Rotations; got != 1 {
		t.Fatalf("rotation count = %d, want 1", got)
	}
}

func TestSealAndUnsealRoundTrip(t *testing.T) {
	s := newSealSplitter()
	if err := s.SetThreshold(3); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}
	secret := []byte("vault-key")
	env, err := s.Seal("env-1", secret)
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	if env.ID != "env-1" || env.Threshold != 3 || env.Opened {
		t.Fatalf("envelope = %+v, want unopened env-1 with threshold 3", env)
	}
	shares, err := s.Split(secret, 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	out, err := s.Unseal(env, shares[:3])
	if err != nil {
		t.Fatalf("Unseal failed: %v", err)
	}
	if string(out) != string(secret) {
		t.Fatalf("unsealed secret = %q, want %q", string(out), string(secret))
	}
	if got := s.Stats().Unsealed; got != 1 {
		t.Fatalf("unsealed count = %d, want 1", got)
	}
}

func TestUnsealRejectsUnknownEnvelopeAndInsufficientShares(t *testing.T) {
	s := newSealSplitter()
	if err := s.SetThreshold(3); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}
	secret := []byte("unseal-guard")
	env, err := s.Seal("env-1", secret)
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	shares, err := s.Split(secret, 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}

	if _, err := s.Unseal(impl.Envelope{ID: "missing"}, shares[:3]); !errors.Is(err, impl.ErrEnvelopeNotFound) {
		t.Fatalf("unknown envelope error = %v, want ErrEnvelopeNotFound", err)
	}
	if _, err := s.Unseal(env, shares[:2]); !errors.Is(err, impl.ErrInsufficientShares) {
		t.Fatalf("insufficient shares error = %v, want ErrInsufficientShares", err)
	}
}

func TestConcurrentSealIsExclusivePerID(t *testing.T) {
	s := newSealSplitter()
	if err := s.SetThreshold(3); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, existed, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Seal("env-race", []byte("race-secret"))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrEnvelopeExists):
				existed++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if ok != 1 || existed != workers-1 || other != 0 {
		t.Fatalf("seal results ok=%d existed=%d other=%d, want 1/%d/0", ok, existed, other, workers-1)
	}
}

func TestSnapshotRestoreKeepsMetadataWithoutPlaintext(t *testing.T) {
	s := newSealSplitter()
	if err := s.SetThreshold(3); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}
	plaintext := []byte("top-secret-value")
	if _, err := s.Seal("env-1", plaintext); err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	shares, err := s.Split(plaintext, 3, 5)
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if _, err := s.Combine(shares[:3]); err != nil {
		t.Fatalf("Combine failed: %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	if strings.Contains(string(data), string(plaintext)) {
		t.Fatalf("snapshot contains the plaintext secret")
	}
	restored := newSealSplitter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Stats().Sealed; got != 1 {
		t.Fatalf("restored sealed count = %d, want 1", got)
	}

	if err := restored.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Stats().Sealed; got != 1 {
		t.Fatalf("corrupt restore changed sealed count to %d, want 1", got)
	}
}
