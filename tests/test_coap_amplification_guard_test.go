package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-netfix-02"
)

var coapNow = time.Unix(1700000000, 0).UTC()

const coapAddr = "192.0.2.10:5683"

func coapConfig() impl.Config {
	return impl.Config{
		Secret:               "coap-test-secret",
		TokenTTLSeconds:      3600,
		MaxAmplification:     8,
		MaxResponseBytes:     512,
		MinResponseBytes:     16,
		BlockBudgetBytes:     4096,
		MaxRequestsPerWindow: 16,
		WindowSeconds:        60,
		MaxSources:           4,
		MaxObservesPerSource: 2,
		MaxQuotas:            2,
	}
}

func coapWindowIndex(at time.Time, ttl int64) int64 {
	return at.Unix() / ttl
}

func coapToken(secret, addr string, window int64) string {
	sum := sha256.Sum256([]byte(secret + ":" + addr + ":" + strconv.FormatInt(window, 10)))
	return hex.EncodeToString(sum[:])[:16]
}

func coapSourceToken(addr string) string {
	cfg := coapConfig()
	return coapToken(cfg.Secret, addr, coapWindowIndex(coapNow, cfg.TokenTTLSeconds))
}

func coapGuard(t *testing.T) (*impl.CoapAmplificationGuard, string) {
	t.Helper()
	g := impl.NewCoapAmplificationGuard(coapConfig())
	g.SetNow(coapNow)
	if err := g.VerifySource(coapAddr, coapSourceToken(coapAddr)); err != nil {
		t.Fatalf("VerifySource failed: %v", err)
	}
	return g, coapAddr
}

func coapRequest(id, addr string, requestBytes, responseBytes int) impl.Request {
	return impl.Request{
		ID:            id,
		Addr:          addr,
		Resource:      "/sensors/temp",
		RequestBytes:  requestBytes,
		ResponseBytes: responseBytes,
		Blocks:        1,
	}
}

func coapHasReason(reasons []impl.Reason, code string) bool {
	for _, r := range reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

func TestConfigValidateRejectsBadLimits(t *testing.T) {
	if err := (impl.Config{}).Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty config error = %v, want ErrInvalidConfig", err)
	}
	noSecret := coapConfig()
	noSecret.Secret = "   "
	if err := noSecret.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("blank secret error = %v, want ErrInvalidConfig", err)
	}
	zeroTTL := coapConfig()
	zeroTTL.TokenTTLSeconds = 0
	if err := zeroTTL.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero token ttl error = %v, want ErrInvalidConfig", err)
	}
	zeroRatio := coapConfig()
	zeroRatio.MaxAmplification = 0
	if err := zeroRatio.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero amplification error = %v, want ErrInvalidConfig", err)
	}
	zeroBudget := coapConfig()
	zeroBudget.BlockBudgetBytes = 0
	if err := zeroBudget.Validate(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero block budget error = %v, want ErrInvalidConfig", err)
	}
	if err := coapConfig().Validate(); err != nil {
		t.Fatalf("valid config error = %v, want nil", err)
	}
}

func TestVerifySourceRejectsBadToken(t *testing.T) {
	g := impl.NewCoapAmplificationGuard(coapConfig())
	g.SetNow(coapNow)

	if err := g.VerifySource("   ", coapSourceToken(coapAddr)); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("blank address error = %v, want ErrBadRequest", err)
	}
	if err := g.VerifySource(coapAddr, "   "); !errors.Is(err, impl.ErrBadToken) {
		t.Fatalf("blank token error = %v, want ErrBadToken", err)
	}
	if err := g.VerifySource(coapAddr, "0123456789abcdef"); !errors.Is(err, impl.ErrBadToken) {
		t.Fatalf("wrong token error = %v, want ErrBadToken", err)
	}
	if stats := g.Stats(); stats.Verified != 0 {
		t.Fatalf("verified count after rejects = %d, want 0", stats.Verified)
	}
	if err := g.VerifySource(coapAddr, coapSourceToken(coapAddr)); err != nil {
		t.Fatalf("valid token error = %v, want nil", err)
	}
}

func TestVerifySourceTokenExpires(t *testing.T) {
	g, addr := coapGuard(t)

	later := coapNow.Add(3601 * time.Second)
	g.SetNow(later)
	if _, err := g.Handle(coapRequest("r-old", addr, 20, 40)); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("stale token error = %v, want ErrTokenExpired", err)
	}

	cfg := coapConfig()
	fresh := coapToken(cfg.Secret, addr, coapWindowIndex(later, cfg.TokenTTLSeconds))
	if err := g.VerifySource(addr, fresh); err != nil {
		t.Fatalf("re-verify failed: %v", err)
	}
	response, err := g.Handle(coapRequest("r-new", addr, 20, 40))
	if err != nil {
		t.Fatalf("Handle after re-verify error = %v, want nil", err)
	}
	if response.Suppressed {
		t.Fatalf("response after re-verify = %+v, want accepted", response)
	}
}

func TestHandleRejectsBadRequest(t *testing.T) {
	g, addr := coapGuard(t)

	blankID := coapRequest("  ", addr, 20, 40)
	if _, err := g.Handle(blankID); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("blank request id error = %v, want ErrBadRequest", err)
	}
	zeroRequest := coapRequest("r-1", addr, 0, 40)
	if _, err := g.Handle(zeroRequest); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("zero request bytes error = %v, want ErrBadRequest", err)
	}
	negativeResponse := coapRequest("r-2", addr, 20, -1)
	if _, err := g.Handle(negativeResponse); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("negative response bytes error = %v, want ErrBadRequest", err)
	}
	noBlocks := coapRequest("r-3", addr, 20, 40)
	noBlocks.Blocks = 0
	if _, err := g.Handle(noBlocks); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("zero blocks error = %v, want ErrBadRequest", err)
	}
	blankResource := coapRequest("r-4", addr, 20, 40)
	blankResource.Resource = "   "
	if _, err := g.Handle(blankResource); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("blank resource error = %v, want ErrBadRequest", err)
	}
}

func TestHandleRequiresVerifiedSource(t *testing.T) {
	g := impl.NewCoapAmplificationGuard(coapConfig())
	g.SetNow(coapNow)

	response, err := g.Handle(coapRequest("r-1", "198.51.100.7:5683", 20, 40))
	if !errors.Is(err, impl.ErrSourceUnverified) {
		t.Fatalf("unverified source error = %v, want ErrSourceUnverified", err)
	}
	if response.Suppressed || response.PayloadBytes != 0 {
		t.Fatalf("response for unverified source = %+v, want empty", response)
	}
}

func TestHandleRejectsAmplification(t *testing.T) {
	g, addr := coapGuard(t)

	response, err := g.Handle(coapRequest("r-amp", addr, 20, 400))
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if !response.Suppressed || response.Code != impl.CodeMinimal {
		t.Fatalf("response = %+v, want suppressed minimal response", response)
	}
	if response.PayloadBytes != coapConfig().MinResponseBytes {
		t.Fatalf("payload = %d, want minimal %d", response.PayloadBytes, coapConfig().MinResponseBytes)
	}
	if !coapHasReason(response.Reasons, impl.ReasonAmplification) {
		t.Fatalf("reasons = %+v, want amplification ratio", response.Reasons)
	}
	if stats := g.Stats(); stats.Suppressed != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one suppressed request", stats)
	}
}

func TestHandleAcceptsWithinRatio(t *testing.T) {
	g, addr := coapGuard(t)

	response, err := g.Handle(coapRequest("r-ok", addr, 20, 80))
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if response.Suppressed || response.Code != impl.CodeContent {
		t.Fatalf("response = %+v, want content response", response)
	}
	if response.PayloadBytes != 80 {
		t.Fatalf("payload = %d, want 80", response.PayloadBytes)
	}
	if response.RequestID != "r-ok" {
		t.Fatalf("request id = %q, want r-ok", response.RequestID)
	}
	if stats := g.Stats(); stats.Accepted != 1 || stats.Requests != 1 {
		t.Fatalf("stats = %+v, want one accepted request", stats)
	}
}

func TestHandleSuppressesOversizeResponse(t *testing.T) {
	g, addr := coapGuard(t)

	response, err := g.Handle(coapRequest("r-big", addr, 1000, 2000))
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if !response.Suppressed || response.Code != impl.CodeMinimal {
		t.Fatalf("response = %+v, want suppressed minimal response", response)
	}
	if !coapHasReason(response.Reasons, impl.ReasonResponseTooLarge) {
		t.Fatalf("reasons = %+v, want response too large", response.Reasons)
	}
	if response.PayloadBytes != coapConfig().MinResponseBytes {
		t.Fatalf("payload = %d, want minimal", response.PayloadBytes)
	}
}

func TestHandleEnforcesQuota(t *testing.T) {
	g, addr := coapGuard(t)
	if err := g.SetQuota(addr, impl.Quota{RequestsPerWindow: 2, BytesPerWindow: 1000}); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}

	if _, err := g.Handle(coapRequest("r-1", addr, 20, 80)); err != nil {
		t.Fatalf("first request error = %v, want nil", err)
	}
	if _, err := g.Handle(coapRequest("r-2", addr, 20, 80)); err != nil {
		t.Fatalf("second request error = %v, want nil", err)
	}
	if _, err := g.Handle(coapRequest("r-3", addr, 20, 80)); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("third request error = %v, want ErrQuotaExceeded", err)
	}
	stats := g.Stats()
	if stats.QuotaRejections != 1 || stats.Accepted != 2 {
		t.Fatalf("stats = %+v, want 2 accepted and 1 quota rejection", stats)
	}
}

func TestSetQuotaValidatesInput(t *testing.T) {
	g, addr := coapGuard(t)

	if err := g.SetQuota("   ", impl.Quota{RequestsPerWindow: 2, BytesPerWindow: 500}); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("blank quota address error = %v, want ErrBadRequest", err)
	}
	if err := g.SetQuota(addr, impl.Quota{}); !errors.Is(err, impl.ErrBadQuota) {
		t.Fatalf("empty quota error = %v, want ErrBadQuota", err)
	}
	if err := g.SetQuota(addr, impl.Quota{RequestsPerWindow: 2, BytesPerWindow: 500}); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}
	quota, ok := g.Quota(addr)
	if !ok || quota.RequestsPerWindow != 2 || quota.BytesPerWindow != 500 {
		t.Fatalf("stored quota = %+v ok=%v, want 2/500", quota, ok)
	}
	if err := g.SetQuota("192.0.2.11:5683", impl.Quota{RequestsPerWindow: 3, BytesPerWindow: 600}); err != nil {
		t.Fatalf("second SetQuota failed: %v", err)
	}
	if err := g.SetQuota("192.0.2.12:5683", impl.Quota{RequestsPerWindow: 3, BytesPerWindow: 600}); !errors.Is(err, impl.ErrQuotaLimit) {
		t.Fatalf("third SetQuota error = %v, want ErrQuotaLimit", err)
	}
	if _, ok := g.Quota("192.0.2.12:5683"); ok {
		t.Fatal("rejected quota was stored")
	}
}

func TestObserveLimits(t *testing.T) {
	g, addr := coapGuard(t)

	if err := g.Observe("   ", addr); !errors.Is(err, impl.ErrBadRequest) {
		t.Fatalf("blank resource error = %v, want ErrBadRequest", err)
	}
	if err := g.Observe("/sensors/temp", addr); err != nil {
		t.Fatalf("first observe failed: %v", err)
	}
	if err := g.Observe("/sensors/hum", addr); err != nil {
		t.Fatalf("second observe failed: %v", err)
	}
	if err := g.Observe("/sensors/press", addr); !errors.Is(err, impl.ErrObserveLimit) {
		t.Fatalf("third observe error = %v, want ErrObserveLimit", err)
	}
	if stats := g.Stats(); stats.Observes != 2 {
		t.Fatalf("observes = %d, want 2", stats.Observes)
	}
}

func TestSnapshotRestoreContinuesState(t *testing.T) {
	g, addr := coapGuard(t)
	if err := g.SetQuota(addr, impl.Quota{RequestsPerWindow: 4, BytesPerWindow: 400}); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}
	if err := g.Observe("/sensors/temp", addr); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if _, err := g.Handle(coapRequest("r-ok", addr, 20, 80)); err != nil {
		t.Fatalf("accepted request error = %v, want nil", err)
	}
	if _, err := g.Handle(coapRequest("r-amp", addr, 20, 400)); err != nil {
		t.Fatalf("suppressed request error = %v, want nil", err)
	}
	before := g.Stats()

	data, err := g.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot = %d bytes err=%v, want payload", len(data), err)
	}

	restored := impl.NewCoapAmplificationGuard(coapConfig())
	restored.SetNow(coapNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after restore = %+v, want %+v", after, before)
	}
	quota, ok := restored.Quota(addr)
	if !ok || quota.RequestsPerWindow != 4 || quota.BytesPerWindow != 400 {
		t.Fatalf("restored quota = %+v ok=%v, want 4/400", quota, ok)
	}
	response, err := restored.Handle(coapRequest("r-after", addr, 20, 80))
	if err != nil {
		t.Fatalf("Handle after restore error = %v, want verified source to persist", err)
	}
	if response.Suppressed {
		t.Fatalf("response after restore = %+v, want accepted", response)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Quota(addr); !ok {
		t.Fatal("corrupt Restore dropped the stored quota")
	}
}

func TestConcurrentHandleKeepsCounters(t *testing.T) {
	g, addr := coapGuard(t)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted, rejected := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := g.Handle(coapRequest(fmt.Sprintf("r-%02d", i), addr, 20, 80))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				rejected++
				return
			}
			accepted++
		}(i)
	}
	wg.Wait()

	if accepted != workers || rejected != 0 {
		t.Fatalf("accepted=%d rejected=%d, want %d/0", accepted, rejected, workers)
	}
	stats := g.Stats()
	if stats.Requests != workers || stats.Accepted != workers || stats.Suppressed != 0 {
		t.Fatalf("stats = %+v, want %d accepted requests", stats, workers)
	}
}

func TestWindowAdvanceResetsQuota(t *testing.T) {
	g, addr := coapGuard(t)
	if err := g.SetQuota(addr, impl.Quota{RequestsPerWindow: 2, BytesPerWindow: 500}); err != nil {
		t.Fatalf("SetQuota failed: %v", err)
	}

	if _, err := g.Handle(coapRequest("r-1", addr, 20, 80)); err != nil {
		t.Fatalf("first request error = %v, want nil", err)
	}
	if _, err := g.Handle(coapRequest("r-2", addr, 20, 80)); err != nil {
		t.Fatalf("second request error = %v, want nil", err)
	}
	if _, err := g.Handle(coapRequest("r-3", addr, 20, 80)); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("third request error = %v, want ErrQuotaExceeded", err)
	}

	g.SetNow(coapNow.Add(61 * time.Second))
	if _, err := g.Handle(coapRequest("r-4", addr, 20, 80)); err != nil {
		t.Fatalf("request in new window error = %v, want nil", err)
	}
}

func TestVerifySourceIsIdempotentAndCountsOnce(t *testing.T) {
	g := impl.NewCoapAmplificationGuard(coapConfig())
	g.SetNow(coapNow)

	if err := g.VerifySource(coapAddr, coapSourceToken(coapAddr)); err != nil {
		t.Fatalf("first VerifySource failed: %v", err)
	}
	if err := g.VerifySource(coapAddr, coapSourceToken(coapAddr)); err != nil {
		t.Fatalf("repeated VerifySource error = %v, want nil", err)
	}
	if stats := g.Stats(); stats.Verified != 1 {
		t.Fatalf("verified count = %d, want 1", stats.Verified)
	}

	other := "192.0.2.20:5683"
	if err := g.VerifySource(other, coapSourceToken(other)); err != nil {
		t.Fatalf("second source VerifySource failed: %v", err)
	}
	if stats := g.Stats(); stats.Verified != 2 {
		t.Fatalf("verified count = %d, want 2", stats.Verified)
	}
}
