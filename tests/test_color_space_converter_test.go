package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-render-05"
)

func newConverter() *impl.ColorSpaceConverter {
	return impl.NewColorSpaceConverter(impl.ConverterConfig{
		Transfer:   "srgb",
		GamutFrom:  "srgb",
		GamutTo:    "srgb",
		WhitePoint: "d65",
		CacheLimit: 16,
	})
}

func closeTo(got, want, tol float64) bool {
	return math.Abs(got-want) <= tol
}

func TestSetTransferRejectsUnknown(t *testing.T) {
	c := newConverter()
	if err := c.SetTransfer("rec709"); !errors.Is(err, impl.ErrUnknownTransfer) {
		t.Fatalf("unknown transfer error = %v, want ErrUnknownTransfer", err)
	}
	if got := c.Transfer(); got != "srgb" {
		t.Fatalf("transfer after rejection = %q, want srgb", got)
	}
	if err := c.SetTransfer("linear"); err != nil {
		t.Fatalf("SetTransfer(linear) failed: %v", err)
	}
	if got := c.Transfer(); got != "linear" {
		t.Fatalf("transfer = %q, want linear", got)
	}
}

func TestSetTransferStoresEveryKnownName(t *testing.T) {
	c := newConverter()
	for _, name := range []string{"linear", "srgb", "pq", "hlg"} {
		if err := c.SetTransfer(name); err != nil {
			t.Fatalf("SetTransfer(%q) failed: %v", name, err)
		}
		if got := c.Transfer(); got != name {
			t.Fatalf("transfer = %q, want %q", got, name)
		}
	}
	if err := c.SetTransfer(""); !errors.Is(err, impl.ErrUnknownTransfer) {
		t.Fatalf("empty transfer error = %v, want ErrUnknownTransfer", err)
	}
}

func TestDecodeSRGBMidRangeValue(t *testing.T) {
	c := newConverter()
	linear, err := c.Decode([3]float64{0.5, 0.5, 0.5})
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	for i, value := range linear {
		if !closeTo(value, 0.21404114048223255, 1e-9) {
			t.Fatalf("linear[%d] = %v, want 0.21404114048223255", i, value)
		}
	}
}

func TestSRGBEncodeDecodeRoundTrip(t *testing.T) {
	c := newConverter()
	encoded := [3]float64{0.731, 0.35, 0.62}
	linear, err := c.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if !closeTo(linear[0], 0.49341029565459, 1e-9) {
		t.Fatalf("linear[0] = %v, want 0.49341029565459", linear[0])
	}
	back, err := c.Encode(linear)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	for i, value := range back {
		if !closeTo(value, encoded[i], 1e-9) {
			t.Fatalf("round trip channel %d = %v, want %v", i, value, encoded[i])
		}
	}
}

func TestPQDecodeEncodeRoundTrip(t *testing.T) {
	c := newConverter()
	if err := c.SetTransfer("pq"); err != nil {
		t.Fatalf("SetTransfer(pq) failed: %v", err)
	}
	code := [3]float64{0.5, 0.18, 0.75}
	linear, err := c.Decode(code)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if linear[0] <= 0 || linear[0] >= code[0] {
		t.Fatalf("pq decode of 0.5 = %v, want a smaller positive linear value", linear[0])
	}
	back, err := c.Encode(linear)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	for i, value := range back {
		if !closeTo(value, code[i], 1e-9) {
			t.Fatalf("pq round trip channel %d = %v, want %v", i, value, code[i])
		}
	}
}

func TestHLGDecodeEncodeRoundTrip(t *testing.T) {
	c := newConverter()
	if err := c.SetTransfer("hlg"); err != nil {
		t.Fatalf("SetTransfer(hlg) failed: %v", err)
	}
	code := [3]float64{0.6, 0.2, 0.9}
	linear, err := c.Decode(code)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if linear[0] <= 0 || linear[0] >= 1 {
		t.Fatalf("hlg decode of 0.6 = %v, want a value inside the unit interval", linear[0])
	}
	back, err := c.Encode(linear)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	for i, value := range back {
		if !closeTo(value, code[i], 1e-9) {
			t.Fatalf("hlg round trip channel %d = %v, want %v", i, value, code[i])
		}
	}
}

func TestDecodeRejectsNonFinite(t *testing.T) {
	c := newConverter()
	if _, err := c.Decode([3]float64{math.NaN(), 0, 0}); !errors.Is(err, impl.ErrNonFinite) {
		t.Fatalf("nan decode error = %v, want ErrNonFinite", err)
	}
	if _, err := c.Encode([3]float64{0, math.Inf(1), 0}); !errors.Is(err, impl.ErrNonFinite) {
		t.Fatalf("inf encode error = %v, want ErrNonFinite", err)
	}
	if _, err := c.Decode([3]float64{0.5, 0.5, 0.5}); err != nil {
		t.Fatalf("finite decode rejected: %v", err)
	}
}

func TestSetGamutRejectsUnknown(t *testing.T) {
	c := newConverter()
	if err := c.SetGamut("srgb", "display-p3"); !errors.Is(err, impl.ErrUnknownGamut) {
		t.Fatalf("unknown gamut error = %v, want ErrUnknownGamut", err)
	}
	from, to := c.Gamut()
	if from != "srgb" || to != "srgb" {
		t.Fatalf("gamut after rejection = %q->%q, want srgb->srgb", from, to)
	}
	if err := c.SetGamut("rec2020", "srgb"); err != nil {
		t.Fatalf("SetGamut(rec2020,srgb) failed: %v", err)
	}
	from, to = c.Gamut()
	if from != "rec2020" || to != "srgb" {
		t.Fatalf("gamut = %q->%q, want rec2020->srgb", from, to)
	}
}

func TestConvertAppliesGamutMatrixOnLinearValues(t *testing.T) {
	c := newConverter()
	if err := c.SetTransfer("linear"); err != nil {
		t.Fatalf("SetTransfer(linear) failed: %v", err)
	}
	if err := c.SetGamut("srgb", "rec2020"); err != nil {
		t.Fatalf("SetGamut failed: %v", err)
	}
	red, err := c.Convert([3]float64{1, 0, 0})
	if err != nil {
		t.Fatalf("Convert(red) failed: %v", err)
	}
	wantRed := [3]float64{0.6274, 0.0691, 0.0164}
	for i, value := range red {
		if !closeTo(value, wantRed[i], 1e-6) {
			t.Fatalf("red channel %d = %v, want %v", i, value, wantRed[i])
		}
	}
	green, err := c.Convert([3]float64{0, 1, 0})
	if err != nil {
		t.Fatalf("Convert(green) failed: %v", err)
	}
	wantGreen := [3]float64{0.3293, 0.9195, 0.088}
	for i, value := range green {
		if !closeTo(value, wantGreen[i], 1e-6) {
			t.Fatalf("green channel %d = %v, want %v", i, value, wantGreen[i])
		}
	}
}

func TestConvertIdentityGamutPreservesValue(t *testing.T) {
	c := newConverter()
	in := [3]float64{0.5, 0.25, 0.75}
	out, err := c.Convert(in)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	for i, value := range out {
		if !closeTo(value, in[i], 1e-9) {
			t.Fatalf("identity channel %d = %v, want %v", i, value, in[i])
		}
	}
	extended, err := c.Decode([3]float64{1.5, 1.5, 1.5})
	if err != nil {
		t.Fatalf("extended Decode failed: %v", err)
	}
	if extended[0] <= 1 {
		t.Fatalf("decode of 1.5 = %v, want a value above 1 instead of clipping", extended[0])
	}
}

func TestPremultiplyAndUnpremultiplyRoundTrip(t *testing.T) {
	c := newConverter()
	in := [4]float64{0.8, 0.4, 0.2, 0.5}
	pre := c.Premultiply(in)
	want := [4]float64{0.4, 0.2, 0.1, 0.5}
	for i, value := range pre {
		if !closeTo(value, want[i], 1e-12) {
			t.Fatalf("premultiplied[%d] = %v, want %v", i, value, want[i])
		}
	}
	back := c.Unpremultiply(pre)
	for i, value := range back {
		if !closeTo(value, in[i], 1e-12) {
			t.Fatalf("unpremultiplied[%d] = %v, want %v", i, value, in[i])
		}
	}
}

func TestPremultiplyClampsAlpha(t *testing.T) {
	c := newConverter()
	over := c.Premultiply([4]float64{0.8, 0.4, 0.2, 2})
	wantOver := [4]float64{0.8, 0.4, 0.2, 1}
	for i, value := range over {
		if !closeTo(value, wantOver[i], 1e-12) {
			t.Fatalf("over-range alpha[%d] = %v, want %v", i, value, wantOver[i])
		}
	}
	under := c.Premultiply([4]float64{0.8, 0.4, 0.2, -1})
	wantUnder := [4]float64{0, 0, 0, 0}
	for i, value := range under {
		if !closeTo(value, wantUnder[i], 1e-12) {
			t.Fatalf("negative alpha[%d] = %v, want %v", i, value, wantUnder[i])
		}
	}
}

func TestSetWhitePointValidatesName(t *testing.T) {
	c := newConverter()
	if got := c.WhitePoint(); got != "d65" {
		t.Fatalf("default white point = %q, want d65", got)
	}
	if err := c.SetWhitePoint("d50"); err != nil {
		t.Fatalf("SetWhitePoint(d50) failed: %v", err)
	}
	if got := c.WhitePoint(); got != "d50" {
		t.Fatalf("white point = %q, want d50", got)
	}
	if err := c.SetWhitePoint("e"); !errors.Is(err, impl.ErrUnknownWhitePoint) {
		t.Fatalf("unknown white point error = %v, want ErrUnknownWhitePoint", err)
	}
	if got := c.WhitePoint(); got != "d50" {
		t.Fatalf("white point after rejection = %q, want d50", got)
	}
}

func TestSnapshotRestoreKeepsConfiguration(t *testing.T) {
	c := newConverter()
	if err := c.SetTransfer("pq"); err != nil {
		t.Fatalf("SetTransfer failed: %v", err)
	}
	if err := c.SetGamut("srgb", "rec2020"); err != nil {
		t.Fatalf("SetGamut failed: %v", err)
	}
	if err := c.SetWhitePoint("d50"); err != nil {
		t.Fatalf("SetWhitePoint failed: %v", err)
	}
	before, err := c.Decode([3]float64{0.5, 0.5, 0.5})
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newConverter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Transfer(); got != "pq" {
		t.Fatalf("restored transfer = %q, want pq", got)
	}
	from, to := restored.Gamut()
	if from != "srgb" || to != "rec2020" {
		t.Fatalf("restored gamut = %q->%q, want srgb->rec2020", from, to)
	}
	if got := restored.WhitePoint(); got != "d50" {
		t.Fatalf("restored white point = %q, want d50", got)
	}
	after, err := restored.Decode([3]float64{0.5, 0.5, 0.5})
	if err != nil {
		t.Fatalf("restored Decode failed: %v", err)
	}
	if !closeTo(after[0], before[0], 1e-12) {
		t.Fatalf("restored decode = %v, want %v", after[0], before[0])
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Transfer(); got != "pq" {
		t.Fatalf("transfer after corrupt Restore = %q, want pq", got)
	}
}

func TestConcurrentConvertProducesStableResults(t *testing.T) {
	c := newConverter()
	in := [3]float64{0.5, 0.25, 0.75}
	want, err := c.Convert(in)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	bad := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				got, err := c.Convert(in)
				mu.Lock()
				if err != nil {
					bad++
				} else {
					for ch := 0; ch < 3; ch++ {
						if !closeTo(got[ch], want[ch], 1e-12) {
							bad++
							break
						}
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if bad != 0 {
		t.Fatalf("concurrent Convert diverged %d times", bad)
	}
}
