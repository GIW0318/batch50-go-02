package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch50-go-data-analysis-05"
)

var allocationBase = time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC)

func newAllocator() *impl.AttributionWindowAllocator {
	return impl.NewAttributionWindowAllocator(impl.Limits{
		MaxTouches:  8,
		MaxChannels: 4,
		MaxLookback: 2 * time.Hour,
	})
}

func defineLinear(t *testing.T, allocator *impl.AttributionWindowAllocator) {
	t.Helper()
	if err := allocator.DefinePolicy("linear", impl.Policy{Model: impl.ModelLinear}); err != nil {
		t.Fatalf("DefinePolicy(linear) failed: %v", err)
	}
}

func TestDefinePolicyRejectsBlankName(t *testing.T) {
	allocator := newAllocator()
	err := allocator.DefinePolicy("   ", impl.Policy{Model: impl.ModelLinear})
	if !errors.Is(err, impl.ErrBlankPolicy) {
		t.Fatalf("blank policy error = %v, want ErrBlankPolicy", err)
	}
}

func TestDefinePolicyRejectsUnknownModel(t *testing.T) {
	allocator := newAllocator()
	err := allocator.DefinePolicy("magic", impl.Policy{Model: "magic"})
	if !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("unknown model error = %v, want ErrInvalidPolicy", err)
	}
}

func TestDefinePolicyRejectsIncompletePositionWeights(t *testing.T) {
	allocator := newAllocator()
	policy := impl.Policy{Model: impl.ModelPositionBased, FirstWeight: 4, LastWeight: 4}
	if err := allocator.DefinePolicy("position", policy); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("incomplete weights error = %v, want ErrInvalidPolicy", err)
	}
}

func TestRecordTouchRejectsBlankChannel(t *testing.T) {
	allocator := newAllocator()
	err := allocator.RecordTouch(impl.Touch{ID: "t1", Channel: "  ", At: allocationBase})
	if !errors.Is(err, impl.ErrBlankChannel) {
		t.Fatalf("blank channel error = %v, want ErrBlankChannel", err)
	}
}

func TestRecordTouchRejectsBlankID(t *testing.T) {
	allocator := newAllocator()
	err := allocator.RecordTouch(impl.Touch{Channel: "ads", At: allocationBase})
	if !errors.Is(err, impl.ErrBlankTouchID) {
		t.Fatalf("blank touch id error = %v, want ErrBlankTouchID", err)
	}
}

func TestRecordTouchEnforcesChannelLimit(t *testing.T) {
	allocator := impl.NewAttributionWindowAllocator(impl.Limits{
		MaxTouches:  8,
		MaxChannels: 1,
		MaxLookback: 2 * time.Hour,
	})
	if err := allocator.RecordTouch(impl.Touch{ID: "t1", Channel: "ads", At: allocationBase}); err != nil {
		t.Fatalf("first touch failed: %v", err)
	}
	err := allocator.RecordTouch(impl.Touch{ID: "t2", Channel: "social", At: allocationBase})
	if !errors.Is(err, impl.ErrChannelLimit) {
		t.Fatalf("second channel error = %v, want ErrChannelLimit", err)
	}
}

func TestRecordTouchEnforcesTouchLimit(t *testing.T) {
	allocator := impl.NewAttributionWindowAllocator(impl.Limits{
		MaxTouches:  1,
		MaxChannels: 4,
		MaxLookback: 2 * time.Hour,
	})
	if err := allocator.RecordTouch(impl.Touch{ID: "t1", Channel: "ads", At: allocationBase}); err != nil {
		t.Fatalf("first touch failed: %v", err)
	}
	err := allocator.RecordTouch(impl.Touch{ID: "t2", Channel: "ads", At: allocationBase})
	if !errors.Is(err, impl.ErrTouchLimit) {
		t.Fatalf("second touch error = %v, want ErrTouchLimit", err)
	}
}

func TestRecordConversionRejectsUnknownPolicy(t *testing.T) {
	allocator := newAllocator()
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "ghost"}
	if _, err := allocator.RecordConversion(conversion); !errors.Is(err, impl.ErrUnknownPolicy) {
		t.Fatalf("unknown policy error = %v, want ErrUnknownPolicy", err)
	}
}

func TestRecordConversionRejectsMissingTouches(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	if _, err := allocator.RecordConversion(conversion); !errors.Is(err, impl.ErrNoTouches) {
		t.Fatalf("missing touches error = %v, want ErrNoTouches", err)
	}
}

func TestRecordConversionSplitsLinearly(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	touches := []impl.Touch{
		{ID: "t1", Channel: "ads", At: allocationBase.Add(-30 * time.Minute)},
		{ID: "t2", Channel: "mail", At: allocationBase.Add(-20 * time.Minute)},
		{ID: "t3", Channel: "social", At: allocationBase.Add(-10 * time.Minute)},
	}
	for _, touch := range touches {
		if err := allocator.RecordTouch(touch); err != nil {
			t.Fatalf("RecordTouch(%s) failed: %v", touch.ID, err)
		}
	}
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	allocation, err := allocator.RecordConversion(conversion)
	if err != nil {
		t.Fatalf("RecordConversion failed: %v", err)
	}
	if allocation.Total != 300 {
		t.Fatalf("total = %v, want 300", allocation.Total)
	}
	want := []impl.Part{
		{Channel: "ads", Amount: 100, Weight: 1},
		{Channel: "mail", Amount: 100, Weight: 1},
		{Channel: "social", Amount: 100, Weight: 1},
	}
	if !reflect.DeepEqual(allocation.Parts, want) {
		t.Fatalf("parts = %+v, want %+v", allocation.Parts, want)
	}
}

func TestRecordConversionIgnoresTouchesOutsideLookback(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	if err := allocator.SetLookback(time.Hour); err != nil {
		t.Fatalf("SetLookback failed: %v", err)
	}
	old := impl.Touch{ID: "t1", Channel: "old", At: allocationBase.Add(-3 * time.Hour)}
	fresh := impl.Touch{ID: "t2", Channel: "new", At: allocationBase.Add(-30 * time.Minute)}
	for _, touch := range []impl.Touch{old, fresh} {
		if err := allocator.RecordTouch(touch); err != nil {
			t.Fatalf("RecordTouch(%s) failed: %v", touch.ID, err)
		}
	}
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	allocation, err := allocator.RecordConversion(conversion)
	if err != nil {
		t.Fatalf("RecordConversion failed: %v", err)
	}
	want := []impl.Part{{Channel: "new", Amount: 300, Weight: 1}}
	if !reflect.DeepEqual(allocation.Parts, want) {
		t.Fatalf("parts = %+v, want %+v", allocation.Parts, want)
	}
}

func TestRecordConversionIsIdempotentByID(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	for _, touch := range []impl.Touch{
		{ID: "t1", Channel: "ads", At: allocationBase.Add(-30 * time.Minute)},
		{ID: "t2", Channel: "mail", At: allocationBase.Add(-10 * time.Minute)},
	} {
		if err := allocator.RecordTouch(touch); err != nil {
			t.Fatalf("RecordTouch(%s) failed: %v", touch.ID, err)
		}
	}
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	first, err := allocator.RecordConversion(conversion)
	if err != nil {
		t.Fatalf("first RecordConversion failed: %v", err)
	}
	second, err := allocator.RecordConversion(conversion)
	if err != nil {
		t.Fatalf("second RecordConversion failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second allocation = %+v, want %+v", second, first)
	}
	amount, err := allocator.Window("ads", allocationBase.Add(-24*time.Hour), allocationBase.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Window failed: %v", err)
	}
	if amount != 150 {
		t.Fatalf("window after duplicate submit = %v, want 150", amount)
	}
}

func TestVoidReversesWindowAndRejectsSecondVoid(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	for _, touch := range []impl.Touch{
		{ID: "t1", Channel: "ads", At: allocationBase.Add(-30 * time.Minute)},
		{ID: "t2", Channel: "mail", At: allocationBase.Add(-10 * time.Minute)},
	} {
		if err := allocator.RecordTouch(touch); err != nil {
			t.Fatalf("RecordTouch(%s) failed: %v", touch.ID, err)
		}
	}
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	if _, err := allocator.RecordConversion(conversion); err != nil {
		t.Fatalf("RecordConversion failed: %v", err)
	}
	amount, err := allocator.Window("ads", allocationBase.Add(-24*time.Hour), allocationBase.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Window failed: %v", err)
	}
	if amount != 150 {
		t.Fatalf("window before void = %v, want 150", amount)
	}
	if err := allocator.Void("c1", "duplicate order"); err != nil {
		t.Fatalf("Void failed: %v", err)
	}
	amount, err = allocator.Window("ads", allocationBase.Add(-24*time.Hour), allocationBase.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Window after void failed: %v", err)
	}
	if amount != 0 {
		t.Fatalf("window after void = %v, want 0", amount)
	}
	if err := allocator.Void("c1", "duplicate order"); !errors.Is(err, impl.ErrAlreadyVoided) {
		t.Fatalf("second void error = %v, want ErrAlreadyVoided", err)
	}
}

func TestSetLookbackRejectsInvalidDuration(t *testing.T) {
	allocator := newAllocator()
	if err := allocator.SetLookback(0); !errors.Is(err, impl.ErrInvalidLookback) {
		t.Fatalf("zero lookback error = %v, want ErrInvalidLookback", err)
	}
	if err := allocator.SetLookback(3 * time.Hour); !errors.Is(err, impl.ErrInvalidLookback) {
		t.Fatalf("overlong lookback error = %v, want ErrInvalidLookback", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	allocator := newAllocator()
	defineLinear(t, allocator)
	touch := impl.Touch{ID: "t1", Channel: "ads", At: allocationBase.Add(-30 * time.Minute)}
	if err := allocator.RecordTouch(touch); err != nil {
		t.Fatalf("RecordTouch failed: %v", err)
	}
	conversion := impl.Conversion{ID: "c1", Amount: 300, At: allocationBase, Policy: "linear"}
	if _, err := allocator.RecordConversion(conversion); err != nil {
		t.Fatalf("RecordConversion failed: %v", err)
	}
	data, err := allocator.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAllocator()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	allocation, err := restored.Allocate("c1")
	if err != nil {
		t.Fatalf("Allocate after restore failed: %v", err)
	}
	if allocation.Total != 300 || len(allocation.Parts) != 1 || allocation.Parts[0].Channel != "ads" {
		t.Fatalf("restored allocation = %+v, want 300 on ads", allocation)
	}
	amount, err := restored.Window("ads", allocationBase.Add(-24*time.Hour), allocationBase.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Window after restore failed: %v", err)
	}
	if amount != 300 {
		t.Fatalf("restored window = %v, want 300", amount)
	}
}
