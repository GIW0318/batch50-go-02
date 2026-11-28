package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-render-03"
)

func newLayout(format string, w, h, depth int) *impl.BlockTextureLayout {
	return impl.NewBlockTextureLayout(impl.LayoutConfig{
		Format: format,
		Width:  w,
		Height: h,
		Depth:  depth,
		Budget: 1 << 30,
	})
}

func mustLayout(t *testing.T, format string, w, h, depth int) *impl.BlockTextureLayout {
	t.Helper()
	layout := newLayout(format, w, h, depth)
	if err := layout.Validate(); err != nil {
		t.Fatalf("Validate after construction failed: %v", err)
	}
	return layout
}

func TestSetFormatRejectsUnknown(t *testing.T) {
	layout := newLayout("bc1", 64, 64, 1)
	if err := layout.SetFormat("bc9"); !errors.Is(err, impl.ErrUnknownFormat) {
		t.Fatalf("unknown format error = %v, want ErrUnknownFormat", err)
	}
	if got := layout.Format(); got != "" {
		t.Fatalf("format after rejection = %q, want empty", got)
	}
	if err := layout.SetFormat("bc1"); err != nil {
		t.Fatalf("SetFormat(bc1) failed: %v", err)
	}
	if got := layout.Format(); got != "bc1" {
		t.Fatalf("format = %q, want bc1", got)
	}
}

func TestSetFormatKnownFormatsAndInfo(t *testing.T) {
	cases := []struct {
		name  string
		bytes int
	}{
		{"bc1", 8},
		{"bc3", 16},
		{"bc7", 16},
	}
	for _, tc := range cases {
		layout := newLayout("", 64, 64, 1)
		if err := layout.SetFormat(tc.name); err != nil {
			t.Fatalf("SetFormat(%q) failed: %v", tc.name, err)
		}
		info, err := layout.FormatInfo()
		if err != nil {
			t.Fatalf("FormatInfo(%q) failed: %v", tc.name, err)
		}
		if info.Name != tc.name || info.BytesPerBlock != tc.bytes {
			t.Fatalf("FormatInfo(%q) = %+v, want %d bytes per block", tc.name, info, tc.bytes)
		}
		if info.BlockWidth != 4 || info.BlockHeight != 4 {
			t.Fatalf("FormatInfo(%q) block = %dx%d, want 4x4", tc.name, info.BlockWidth, info.BlockHeight)
		}
	}
}

func TestSetDimensionsRejectsNonPositive(t *testing.T) {
	layout := newLayout("bc1", 64, 64, 1)
	if err := layout.SetDimensions(0, 16, 1); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("zero width error = %v, want ErrInvalidDimensions", err)
	}
	if err := layout.SetDimensions(16, 0, 1); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("zero height error = %v, want ErrInvalidDimensions", err)
	}
	if err := layout.SetDimensions(16, 16, 0); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("zero depth error = %v, want ErrInvalidDimensions", err)
	}
	if err := layout.SetDimensions(-4, 16, 1); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("negative width error = %v, want ErrInvalidDimensions", err)
	}
}

func TestSetDimensionsRejectsOversize(t *testing.T) {
	layout := newLayout("bc1", 64, 64, 1)
	if err := layout.SetDimensions(20000, 64, 1); !errors.Is(err, impl.ErrDimensionsTooLarge) {
		t.Fatalf("oversize width error = %v, want ErrDimensionsTooLarge", err)
	}
	if err := layout.SetDimensions(64, 20000, 1); !errors.Is(err, impl.ErrDimensionsTooLarge) {
		t.Fatalf("oversize height error = %v, want ErrDimensionsTooLarge", err)
	}
	if err := layout.SetDimensions(16384, 16384, 1); err != nil {
		t.Fatalf("cap-sized dimensions rejected: %v", err)
	}
}

func TestMipCountPowerOfTwoChain(t *testing.T) {
	layout := mustLayout(t, "bc1", 64, 64, 1)
	if got := layout.MipCount(); got != 7 {
		t.Fatalf("64x64 mip count = %d, want 7", got)
	}
	if err := layout.SetDimensions(32, 16, 1); err != nil {
		t.Fatalf("SetDimensions(32,16) failed: %v", err)
	}
	if got := layout.MipCount(); got != 6 {
		t.Fatalf("32x16 mip count = %d, want 6", got)
	}
}

func TestSetMaxMipsCapsChain(t *testing.T) {
	layout := mustLayout(t, "bc1", 64, 64, 1)
	if err := layout.SetMaxMips(0); !errors.Is(err, impl.ErrInvalidMaxMips) {
		t.Fatalf("zero mip limit error = %v, want ErrInvalidMaxMips", err)
	}
	if err := layout.SetMaxMips(-2); !errors.Is(err, impl.ErrInvalidMaxMips) {
		t.Fatalf("negative mip limit error = %v, want ErrInvalidMaxMips", err)
	}
	if err := layout.SetMaxMips(3); err != nil {
		t.Fatalf("SetMaxMips(3) failed: %v", err)
	}
	if got := layout.MipCount(); got != 3 {
		t.Fatalf("capped mip count = %d, want 3", got)
	}
	if err := layout.SetMaxMips(10); err != nil {
		t.Fatalf("SetMaxMips(10) failed: %v", err)
	}
	if got := layout.MipCount(); got != 7 {
		t.Fatalf("mip count above natural chain = %d, want 7", got)
	}
}

func TestLayerCountAndSubresourceRange(t *testing.T) {
	layout := mustLayout(t, "bc1", 16, 16, 3)
	if got := layout.LayerCount(); got != 3 {
		t.Fatalf("layer count = %d, want 3", got)
	}
	if got := layout.MipCount(); got != 5 {
		t.Fatalf("16x16 mip count = %d, want 5", got)
	}
	if _, err := layout.Subresource(0, 2); err != nil {
		t.Fatalf("valid subresource failed: %v", err)
	}
	if _, err := layout.Subresource(0, 3); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("layer out of range error = %v, want ErrSubresourceRange", err)
	}
	if _, err := layout.Subresource(-1, 0); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("negative mip error = %v, want ErrSubresourceRange", err)
	}
	if _, err := layout.Subresource(5, 0); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("mip out of range error = %v, want ErrSubresourceRange", err)
	}
}

func TestRowPitchAlignedTo256(t *testing.T) {
	layout := mustLayout(t, "bc1", 64, 64, 1)
	pitch, err := layout.RowPitch(0)
	if err != nil {
		t.Fatalf("RowPitch(0) failed: %v", err)
	}
	if pitch != 256 {
		t.Fatalf("64x64 bc1 row pitch = %d, want 256", pitch)
	}

	wide := mustLayout(t, "bc1", 256, 64, 1)
	widePitch, err := wide.RowPitch(0)
	if err != nil {
		t.Fatalf("wide RowPitch failed: %v", err)
	}
	if widePitch != 512 {
		t.Fatalf("256x64 bc1 row pitch = %d, want 512", widePitch)
	}
	if widePitch%256 != 0 {
		t.Fatalf("row pitch %d is not a multiple of 256", widePitch)
	}
	if _, err := layout.RowPitch(7); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("mip out of range row pitch error = %v, want ErrSubresourceRange", err)
	}
}

func TestSubresourceBlockGeometry(t *testing.T) {
	layout := mustLayout(t, "bc1", 8, 8, 1)
	sub, err := layout.Subresource(0, 0)
	if err != nil {
		t.Fatalf("Subresource failed: %v", err)
	}
	if sub.BlocksX != 2 || sub.BlocksY != 2 {
		t.Fatalf("block grid = %dx%d, want 2x2", sub.BlocksX, sub.BlocksY)
	}
	if sub.RowPitch != 256 {
		t.Fatalf("row pitch = %d, want 256", sub.RowPitch)
	}
	if sub.SlicePitch != 512 {
		t.Fatalf("slice pitch = %d, want 512", sub.SlicePitch)
	}
	if sub.Bytes < int64(sub.SlicePitch) {
		t.Fatalf("subresource bytes = %d, want at least one slice of %d", sub.Bytes, sub.SlicePitch)
	}
	if sub.Width != 8 || sub.Height != 8 {
		t.Fatalf("subresource extent = %dx%d, want 8x8", sub.Width, sub.Height)
	}
}

func TestOffsetsProgressAcrossMips(t *testing.T) {
	layout := mustLayout(t, "bc1", 64, 64, 1)
	first, err := layout.Offset(0, 0)
	if err != nil {
		t.Fatalf("Offset(0,0) failed: %v", err)
	}
	if first != 0 {
		t.Fatalf("base offset = %d, want 0", first)
	}
	sub0, err := layout.Subresource(0, 0)
	if err != nil {
		t.Fatalf("Subresource(0,0) failed: %v", err)
	}
	second, err := layout.Offset(1, 0)
	if err != nil {
		t.Fatalf("Offset(1,0) failed: %v", err)
	}
	if second < int64(sub0.RowPitch*sub0.BlocksY) {
		t.Fatalf("mip 1 offset = %d, want at least one mip 0 slice %d", second, sub0.RowPitch*sub0.BlocksY)
	}
	third, err := layout.Offset(2, 0)
	if err != nil {
		t.Fatalf("Offset(2,0) failed: %v", err)
	}
	if third <= second {
		t.Fatalf("mip 2 offset = %d, want greater than mip 1 offset %d", third, second)
	}
	sub1, err := layout.Subresource(1, 0)
	if err != nil {
		t.Fatalf("Subresource(1,0) failed: %v", err)
	}
	if sub1.Offset != second {
		t.Fatalf("subresource offset = %d, want %d", sub1.Offset, second)
	}
}

func TestTotalSizeGrowsWithDimensions(t *testing.T) {
	small := mustLayout(t, "bc1", 16, 16, 1)
	large := mustLayout(t, "bc1", 64, 64, 1)
	smallTotal, err := small.TotalSize()
	if err != nil {
		t.Fatalf("small TotalSize failed: %v", err)
	}
	largeTotal, err := large.TotalSize()
	if err != nil {
		t.Fatalf("large TotalSize failed: %v", err)
	}
	if smallTotal <= 0 {
		t.Fatalf("small total = %d, want positive", smallTotal)
	}
	if largeTotal <= smallTotal {
		t.Fatalf("large total = %d, want greater than small total %d", largeTotal, smallTotal)
	}
}

func TestValidateRequiresConfiguration(t *testing.T) {
	layout := impl.NewBlockTextureLayout(impl.LayoutConfig{Budget: 1 << 20})
	if err := layout.Validate(); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("empty layout error = %v, want ErrNotConfigured", err)
	}
	if err := layout.SetFormat("bc1"); err != nil {
		t.Fatalf("SetFormat failed: %v", err)
	}
	if err := layout.Validate(); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("format-only layout error = %v, want ErrNotConfigured", err)
	}
	if err := layout.SetDimensions(32, 32, 1); err != nil {
		t.Fatalf("SetDimensions failed: %v", err)
	}
	if err := layout.Validate(); err != nil {
		t.Fatalf("configured layout rejected: %v", err)
	}
}

func TestSetBudgetAndOverBudget(t *testing.T) {
	layout := mustLayout(t, "bc1", 32, 32, 1)
	if err := layout.SetBudget(0); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("zero budget error = %v, want ErrInvalidBudget", err)
	}
	if err := layout.SetBudget(-8); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("negative budget error = %v, want ErrInvalidBudget", err)
	}
	if err := layout.SetBudget(1024); err != nil {
		t.Fatalf("SetBudget(1024) failed: %v", err)
	}
	if err := layout.SetDimensions(256, 256, 1); err != nil {
		t.Fatalf("SetDimensions(256,256) failed: %v", err)
	}
	if err := layout.Validate(); !errors.Is(err, impl.ErrOverBudget) {
		t.Fatalf("over budget error = %v, want ErrOverBudget", err)
	}
	if err := layout.SetBudget(1 << 26); err != nil {
		t.Fatalf("raising budget failed: %v", err)
	}
	if err := layout.Validate(); err != nil {
		t.Fatalf("layout rejected after budget raise: %v", err)
	}
}

func TestSnapshotRestoreKeepsLayout(t *testing.T) {
	layout := mustLayout(t, "bc3", 64, 64, 2)
	if err := layout.SetMaxMips(3); err != nil {
		t.Fatalf("SetMaxMips failed: %v", err)
	}
	if err := layout.SetBudget(1 << 22); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}
	wantPitch, err := layout.RowPitch(0)
	if err != nil {
		t.Fatalf("RowPitch failed: %v", err)
	}
	wantOffset, err := layout.Offset(1, 1)
	if err != nil {
		t.Fatalf("Offset failed: %v", err)
	}
	wantTotal, err := layout.TotalSize()
	if err != nil {
		t.Fatalf("TotalSize failed: %v", err)
	}
	data, err := layout.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewBlockTextureLayout(impl.LayoutConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Format(); got != "bc3" {
		t.Fatalf("restored format = %q, want bc3", got)
	}
	if got := restored.MipCount(); got != 3 {
		t.Fatalf("restored mip count = %d, want 3", got)
	}
	if got := restored.LayerCount(); got != 2 {
		t.Fatalf("restored layer count = %d, want 2", got)
	}
	gotPitch, err := restored.RowPitch(0)
	if err != nil {
		t.Fatalf("restored RowPitch failed: %v", err)
	}
	if gotPitch != wantPitch {
		t.Fatalf("restored pitch = %d, want %d", gotPitch, wantPitch)
	}
	gotOffset, err := restored.Offset(1, 1)
	if err != nil {
		t.Fatalf("restored Offset failed: %v", err)
	}
	if gotOffset != wantOffset {
		t.Fatalf("restored offset = %d, want %d", gotOffset, wantOffset)
	}
	gotTotal, err := restored.TotalSize()
	if err != nil {
		t.Fatalf("restored TotalSize failed: %v", err)
	}
	if gotTotal != wantTotal {
		t.Fatalf("restored total = %d, want %d", gotTotal, wantTotal)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Format(); got != "bc3" {
		t.Fatalf("format after corrupt Restore = %q, want bc3", got)
	}
}

func TestConcurrentLayoutReadsStable(t *testing.T) {
	layout := mustLayout(t, "bc1", 64, 64, 1)
	wantTotal, err := layout.TotalSize()
	if err != nil {
		t.Fatalf("TotalSize failed: %v", err)
	}
	wantOffset, err := layout.Offset(2, 0)
	if err != nil {
		t.Fatalf("Offset failed: %v", err)
	}
	wantPitch, err := layout.RowPitch(1)
	if err != nil {
		t.Fatalf("RowPitch failed: %v", err)
	}
	wantSub, err := layout.Subresource(1, 0)
	if err != nil {
		t.Fatalf("Subresource failed: %v", err)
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
				total, err := layout.TotalSize()
				offset, offsetErr := layout.Offset(2, 0)
				pitch, pitchErr := layout.RowPitch(1)
				sub, subErr := layout.Subresource(1, 0)
				mu.Lock()
				if err != nil || offsetErr != nil || pitchErr != nil || subErr != nil {
					bad++
				} else if total != wantTotal || offset != wantOffset || pitch != wantPitch || sub != wantSub {
					bad++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if bad != 0 {
		t.Fatalf("concurrent layout reads diverged %d times", bad)
	}
}
