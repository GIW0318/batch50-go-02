package task

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-app-server-02"
)

func mustAddOffer(t *testing.T, a *impl.ContentNegotiationArbiter, o impl.Offer) {
	t.Helper()
	if err := a.AddOffer(o); err != nil {
		t.Fatalf("AddOffer(%q): %v", o.ID, err)
	}
}

func TestAddOfferRejectsBlankIdentity(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8})
	if err := a.AddOffer(impl.Offer{ID: "  ", MediaType: "text/html"}); !errors.Is(err, impl.ErrBlankOffer) {
		t.Fatalf("blank id error = %v, want ErrBlankOffer", err)
	}
	if err := a.AddOffer(impl.Offer{ID: "html"}); !errors.Is(err, impl.ErrBlankOffer) {
		t.Fatalf("blank media type error = %v, want ErrBlankOffer", err)
	}
}

func TestAddOfferRejectsDuplicate(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8})
	mustAddOffer(t, a, impl.Offer{ID: "html", MediaType: "text/html", Language: "en", Charset: "utf-8"})
	err := a.AddOffer(impl.Offer{ID: "html", MediaType: "application/xhtml+xml", Language: "en", Charset: "utf-8"})
	if !errors.Is(err, impl.ErrOfferExists) {
		t.Fatalf("duplicate offer error = %v, want ErrOfferExists", err)
	}
	got, ok := a.Offer("html")
	if !ok || got.MediaType != "text/html" {
		t.Fatalf("duplicate add overwrote offer: %+v ok=%v", got, ok)
	}
	if _, ok := a.Offer("missing"); ok {
		t.Fatal("unknown offer id reported as registered")
	}
}

func TestAddOfferRejectsInvalidQuality(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8})
	if err := a.AddOffer(impl.Offer{ID: "neg", MediaType: "text/plain", Quality: -0.5}); !errors.Is(err, impl.ErrInvalidQuality) {
		t.Fatalf("negative quality error = %v, want ErrInvalidQuality", err)
	}
	if err := a.AddOffer(impl.Offer{ID: "big", MediaType: "text/plain", Quality: 1.5}); !errors.Is(err, impl.ErrInvalidQuality) {
		t.Fatalf("oversized quality error = %v, want ErrInvalidQuality", err)
	}
}

func TestAddOfferEnforcesOfferLimit(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 2})
	mustAddOffer(t, a, impl.Offer{ID: "one", MediaType: "text/plain", Language: "en", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "two", MediaType: "text/html", Language: "en", Charset: "utf-8"})
	err := a.AddOffer(impl.Offer{ID: "three", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	if !errors.Is(err, impl.ErrOfferLimit) {
		t.Fatalf("third offer error = %v, want ErrOfferLimit", err)
	}
	if _, ok := a.Offer("three"); ok {
		t.Fatal("rejected offer was registered anyway")
	}
	if len(a.Offers()) != 2 {
		t.Fatalf("offer count = %d, want 2", len(a.Offers()))
	}
}

func TestNegotiatePicksHighestQuality(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "xml", MediaType: "application/xml", Language: "en", Charset: "utf-8"})
	choice, err := a.Negotiate(impl.Headers{Accept: "application/json;q=0.4, application/xml;q=0.9"})
	if err != nil {
		t.Fatalf("Negotiate: %v", err)
	}
	if choice.ID != "xml" || choice.MediaType != "application/xml" {
		t.Fatalf("choice = %+v, want the application/xml offer", choice)
	}
	if math.Abs(choice.Quality-0.9) > 1e-9 {
		t.Fatalf("choice quality = %v, want 0.9", choice.Quality)
	}
}

func TestNegotiatePrefersSpecificWildcard(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "html", MediaType: "text/html", Language: "en", Charset: "utf-8"})
	choice, err := a.Negotiate(impl.Headers{Accept: "text/*;q=0.8, */*;q=0.8, text/html;q=0.8"})
	if err != nil {
		t.Fatalf("Negotiate: %v", err)
	}
	if choice.ID != "html" {
		t.Fatalf("choice = %+v, want text/html to win on specificity", choice)
	}
	if choice.Specificity < 2 {
		t.Fatalf("specificity = %d, want exact media range to score at least 2", choice.Specificity)
	}
}

func TestNegotiateMatchesLanguage(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "zh", MediaType: "text/html", Language: "zh-CN", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "en", MediaType: "text/html", Language: "en", Charset: "utf-8"})
	chosen, err := a.Negotiate(impl.Headers{
		Accept:         "text/html",
		AcceptLanguage: "en;q=0.9, zh-CN;q=0.4",
	})
	if err != nil {
		t.Fatalf("Negotiate english: %v", err)
	}
	if chosen.ID != "en" || chosen.Language != "en" {
		t.Fatalf("english choice = %+v, want the en offer", chosen)
	}
	chosen, err = a.Negotiate(impl.Headers{
		Accept:         "text/html",
		AcceptLanguage: "zh-CN;q=0.9, en;q=0.4",
	})
	if err != nil {
		t.Fatalf("Negotiate chinese: %v", err)
	}
	if chosen.ID != "zh" || chosen.Language != "zh-CN" {
		t.Fatalf("chinese choice = %+v, want the zh-CN offer", chosen)
	}
}

func TestNegotiateRejectsExplicitZeroCharset(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "utf8", MediaType: "text/plain", Language: "en", Charset: "utf-8"})
	_, err := a.Negotiate(impl.Headers{
		Accept:         "text/plain",
		AcceptLanguage: "en",
		AcceptCharset:  "utf-8;q=0",
	})
	if !errors.Is(err, impl.ErrNotAcceptable) {
		t.Fatalf("explicit zero charset = %v, want ErrNotAcceptable", err)
	}
}

func TestStrictNoMatchReturnsNotAcceptable(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	_, err := a.Negotiate(impl.Headers{Accept: "image/png"})
	if !errors.Is(err, impl.ErrNotAcceptable) {
		t.Fatalf("strict mismatch = %v, want ErrNotAcceptable", err)
	}
	if a.Stats().Rejections != 1 {
		t.Fatalf("rejections = %d, want 1", a.Stats().Rejections)
	}
}

func TestLenientNoMatchFallsBackDegraded(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: false, DefaultID: "json"})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	choice, err := a.Negotiate(impl.Headers{Accept: "image/png"})
	if err != nil {
		t.Fatalf("lenient negotiation returned %v, want fallback", err)
	}
	if choice.ID != "json" || !choice.Degraded {
		t.Fatalf("fallback choice = %+v, want json marked degraded", choice)
	}
}

func TestAcceptableReportsPerOffer(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	if !a.Acceptable(impl.Headers{Accept: "application/json"}, "json") {
		t.Fatal("application/json should be acceptable for the json offer")
	}
	if a.Acceptable(impl.Headers{Accept: "image/png"}, "json") {
		t.Fatal("image/png must not be acceptable for the json offer")
	}
	if a.Acceptable(impl.Headers{Accept: "*/*"}, "absent") {
		t.Fatal("an unregistered offer id must never be acceptable")
	}
}

func TestSetDefaultRejectsUnknownOffer(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	if err := a.SetDefault("absent"); !errors.Is(err, impl.ErrDefaultUnknown) {
		t.Fatalf("unknown default error = %v, want ErrDefaultUnknown", err)
	}
	if err := a.SetDefault("json"); err != nil {
		t.Fatalf("SetDefault(json): %v", err)
	}
	if err := a.SetStrict(false); err != nil {
		t.Fatalf("SetStrict(false): %v", err)
	}
}

func TestExplainReturnsRankedOffers(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "xml", MediaType: "application/xml", Language: "en", Charset: "utf-8"})
	ranks := a.Explain(impl.Headers{Accept: "application/json;q=0.5, application/xml;q=0.9"})
	if len(ranks) != 2 {
		t.Fatalf("rank count = %d, want 2", len(ranks))
	}
	if ranks[0].ID != "xml" || math.Abs(ranks[0].Quality-0.9) > 1e-9 {
		t.Fatalf("first rank = %+v, want xml at 0.9", ranks[0])
	}
	if ranks[1].ID != "json" || math.Abs(ranks[1].Quality-0.5) > 1e-9 {
		t.Fatalf("second rank = %+v, want json at 0.5", ranks[1])
	}
	if ranks[0].Quality < ranks[1].Quality {
		t.Fatalf("ranks are not descending: %+v", ranks)
	}
}

func TestSnapshotRestoreReplacesArbiter(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8, Strict: true, DefaultID: "json"})
	mustAddOffer(t, a, impl.Offer{ID: "json", MediaType: "application/json", Language: "en", Charset: "utf-8"})
	mustAddOffer(t, a, impl.Offer{ID: "xml", MediaType: "application/xml", Language: "en", Charset: "utf-8"})
	if err := a.SetStrict(false); err != nil {
		t.Fatalf("SetStrict(false): %v", err)
	}
	blob, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 8})
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, ok := restored.Offer("xml"); !ok {
		t.Fatal("restored arbiter lost the xml offer")
	}
	choice, err := restored.Negotiate(impl.Headers{Accept: "image/png"})
	if err != nil {
		t.Fatalf("restored lenient negotiation: %v", err)
	}
	if choice.ID != "json" || !choice.Degraded {
		t.Fatalf("restored fallback = %+v, want degraded json", choice)
	}
	if err := restored.Restore([]byte("not json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Offer("json"); !ok {
		t.Fatal("failed restore discarded the live offer table")
	}
}

func TestConcurrentAddAndNegotiateIsConsistent(t *testing.T) {
	a := impl.NewContentNegotiationArbiter(impl.ArbiterConfig{MaxOffers: 16, Strict: false, DefaultID: "base"})
	mustAddOffer(t, a, impl.Offer{ID: "base", MediaType: "text/plain", Language: "en", Charset: "utf-8"})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			offer := impl.Offer{
				ID:        fmt.Sprintf("offer-%d", i),
				MediaType: "text/plain",
				Language:  "en",
				Charset:   "utf-8",
			}
			if err := a.AddOffer(offer); err != nil {
				errs <- fmt.Errorf("AddOffer(%s): %w", offer.ID, err)
			}
		}(i)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			choice, err := a.Negotiate(impl.Headers{Accept: "text/plain"})
			if err != nil {
				errs <- fmt.Errorf("Negotiate: %w", err)
				return
			}
			if choice.ID == "" {
				errs <- errors.New("Negotiate returned an empty choice")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent operation failed: %v", err)
	}
	if got := len(a.Offers()); got != 5 {
		t.Fatalf("offer count = %d, want 5", got)
	}
}
