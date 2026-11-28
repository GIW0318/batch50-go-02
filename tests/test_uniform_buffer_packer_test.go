package task

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch50-go-game-render-02"
)

func newPacker() *impl.UniformBufferPacker {
	return impl.NewUniformBufferPacker(impl.PackerConfig{MaxSize: 1024, Stage: "vertex", Group: 0})
}

func readF64(t *testing.T, data []byte, offset int) float64 {
	t.Helper()
	if offset+8 > len(data) {
		t.Fatalf("read float64 at %d beyond payload length %d", offset, len(data))
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(data[offset : offset+8]))
}

func readU32(t *testing.T, data []byte, offset int) uint32 {
	t.Helper()
	if offset+4 > len(data) {
		t.Fatalf("read uint32 at %d beyond payload length %d", offset, len(data))
	}
	return binary.LittleEndian.Uint32(data[offset : offset+4])
}

func TestDeclareRejectsBlankNameAndUnknownType(t *testing.T) {
	p := newPacker()
	if err := p.Declare("  ", "float", 1); !errors.Is(err, impl.ErrBlankMemberName) {
		t.Fatalf("blank name error = %v, want ErrBlankMemberName", err)
	}
	if err := p.Declare("gain", "double", 1); !errors.Is(err, impl.ErrUnknownType) {
		t.Fatalf("unknown type error = %v, want ErrUnknownType", err)
	}
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("valid Declare failed: %v", err)
	}
	if got := len(p.Members()); got != 1 {
		t.Fatalf("member count = %d, want 1", got)
	}
}

func TestDeclareRejectsBadCountAndDuplicate(t *testing.T) {
	p := newPacker()
	if err := p.Declare("weights", "float", 0); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("zero count error = %v, want ErrInvalidCount", err)
	}
	if err := p.Declare("weights", "float", 65); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("oversize count error = %v, want ErrInvalidCount", err)
	}
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("valid Declare failed: %v", err)
	}
	if err := p.Declare("gain", "float", 1); !errors.Is(err, impl.ErrDuplicateMember) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateMember", err)
	}
	if err := p.Declare("gain", "vec4", 1); !errors.Is(err, impl.ErrStageConflict) {
		t.Fatalf("reshaped duplicate error = %v, want ErrStageConflict", err)
	}
	if got := p.Size(); got != 16 {
		t.Fatalf("size after rejected declarations = %d, want 16", got)
	}
}

func TestSetStageValidatesStageNames(t *testing.T) {
	p := newPacker()
	if p.Stage() != "vertex" {
		t.Fatalf("initial stage = %q, want vertex", p.Stage())
	}
	if err := p.SetStage(""); !errors.Is(err, impl.ErrInvalidStage) {
		t.Fatalf("empty stage error = %v, want ErrInvalidStage", err)
	}
	if err := p.SetStage("pixel"); !errors.Is(err, impl.ErrInvalidStage) {
		t.Fatalf("unknown stage error = %v, want ErrInvalidStage", err)
	}
	if err := p.SetStage("fragment"); err != nil {
		t.Fatalf("SetStage(fragment) failed: %v", err)
	}
	if p.Stage() != "fragment" {
		t.Fatalf("stage after switch = %q, want fragment", p.Stage())
	}
	if err := p.SetStage("vertex"); err != nil {
		t.Fatalf("SetStage(vertex) failed: %v", err)
	}
}

func TestOffsetsFollowStd140Alignment(t *testing.T) {
	p := newPacker()
	if err := p.Declare("opacity", "float", 1); err != nil {
		t.Fatalf("Declare(opacity) failed: %v", err)
	}
	if err := p.Declare("tint", "vec4", 1); err != nil {
		t.Fatalf("Declare(tint) failed: %v", err)
	}
	if err := p.Declare("uv", "vec2", 1); err != nil {
		t.Fatalf("Declare(uv) failed: %v", err)
	}
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("Declare(gain) failed: %v", err)
	}
	if err := p.Declare("mvp", "mat4", 1); err != nil {
		t.Fatalf("Declare(mvp) failed: %v", err)
	}
	want := map[string]int{"opacity": 0, "tint": 16, "uv": 32, "gain": 40, "mvp": 48}
	for name, offset := range want {
		got, err := p.OffsetOf(name)
		if err != nil {
			t.Fatalf("OffsetOf(%q) failed: %v", name, err)
		}
		if got != offset {
			t.Fatalf("OffsetOf(%q) = %d, want %d", name, got, offset)
		}
	}
	if got := p.Size(); got != 112 {
		t.Fatalf("layout size = %d, want 112", got)
	}
}

func TestOffsetOfUnknownMember(t *testing.T) {
	p := newPacker()
	if _, err := p.OffsetOf("ghost"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("unknown offset error = %v, want ErrUnknownMember", err)
	}
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("Declare failed: %v", err)
	}
	got, err := p.OffsetOf("gain")
	if err != nil {
		t.Fatalf("OffsetOf(gain) failed: %v", err)
	}
	if got != 0 {
		t.Fatalf("OffsetOf(gain) = %d, want 0", got)
	}
	if _, err := p.OffsetOf("GAIN"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("case sensitive offset error = %v, want ErrUnknownMember", err)
	}
}

func TestSizeRoundsUpToSixteen(t *testing.T) {
	p := newPacker()
	if got := p.Size(); got != 0 {
		t.Fatalf("empty size = %d, want 0", got)
	}
	if err := p.Declare("a", "float", 1); err != nil {
		t.Fatalf("Declare(a) failed: %v", err)
	}
	if err := p.Declare("b", "float", 1); err != nil {
		t.Fatalf("Declare(b) failed: %v", err)
	}
	if got := p.Size(); got != 16 {
		t.Fatalf("two float size = %d, want 16", got)
	}
	if err := p.Declare("c", "vec4", 1); err != nil {
		t.Fatalf("Declare(c) failed: %v", err)
	}
	if got := p.Size(); got != 32 {
		t.Fatalf("float pair plus vec4 size = %d, want 32", got)
	}
}

func TestPackEncodesScalarsLittleEndian(t *testing.T) {
	p := newPacker()
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("Declare(gain) failed: %v", err)
	}
	if err := p.Declare("mode", "int", 1); err != nil {
		t.Fatalf("Declare(mode) failed: %v", err)
	}
	if err := p.Declare("uv", "vec2", 1); err != nil {
		t.Fatalf("Declare(uv) failed: %v", err)
	}
	data, err := p.Pack(map[string]any{
		"gain": 1.5,
		"mode": 7,
		"uv":   [2]float64{0.25, 0.75},
	})
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}
	if len(data) != 16 {
		t.Fatalf("payload length = %d, want 16", len(data))
	}
	if got := readF64(t, data, 0); got != 1.5 {
		t.Fatalf("gain bytes = %v, want 1.5", got)
	}
	if got := readU32(t, data, 4); got != 7 {
		t.Fatalf("mode bytes = %d, want 7", got)
	}
	if got := readF64(t, data, 8); got != 0.25 {
		t.Fatalf("uv.x bytes = %v, want 0.25", got)
	}
	if got := readF64(t, data, 12); got != 0.75 {
		t.Fatalf("uv.y bytes = %v, want 0.75", got)
	}
}

func TestPackEncodesVec4AndMat4(t *testing.T) {
	p := newPacker()
	if err := p.Declare("color", "vec4", 1); err != nil {
		t.Fatalf("Declare(color) failed: %v", err)
	}
	if err := p.Declare("mvp", "mat4", 1); err != nil {
		t.Fatalf("Declare(mvp) failed: %v", err)
	}
	matrix := [16]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	data, err := p.Pack(map[string]any{
		"color": [4]float64{1, 0, 0, 1},
		"mvp":   matrix,
	})
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}
	if len(data) != 80 {
		t.Fatalf("payload length = %d, want 80", len(data))
	}
	if got := readF64(t, data, 0); got != 1 {
		t.Fatalf("color.r bytes = %v, want 1", got)
	}
	if got := readF64(t, data, 4); got != 0 {
		t.Fatalf("color.g bytes = %v, want 0", got)
	}
	if got := readF64(t, data, 16); got != 1 {
		t.Fatalf("mvp[0] bytes = %v, want 1", got)
	}
	if got := readF64(t, data, 76); got != 16 {
		t.Fatalf("mvp[15] bytes = %v, want 16", got)
	}
}

func TestPackRejectsTypeMismatchAndUnknownName(t *testing.T) {
	p := newPacker()
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("Declare failed: %v", err)
	}
	if _, err := p.Pack(map[string]any{"gain": "loud"}); !errors.Is(err, impl.ErrTypeMismatch) {
		t.Fatalf("string value error = %v, want ErrTypeMismatch", err)
	}
	if _, err := p.Pack(map[string]any{"gain": [3]float64{1, 2, 3}}); !errors.Is(err, impl.ErrTypeMismatch) {
		t.Fatalf("vec3 value error = %v, want ErrTypeMismatch", err)
	}
	if _, err := p.Pack(map[string]any{"gain": 1.0, "ghost": 2.0}); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("unknown value error = %v, want ErrUnknownMember", err)
	}
}

func TestPackEncodesFloatArray(t *testing.T) {
	p := newPacker()
	if err := p.Declare("weights", "float", 4); err != nil {
		t.Fatalf("Declare(weights) failed: %v", err)
	}
	data, err := p.Pack(map[string]any{"weights": []float64{0.5, 0.25, 0.125, 0.0625}})
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}
	if len(data) != 16 {
		t.Fatalf("payload length = %d, want 16", len(data))
	}
	want := []float64{0.5, 0.25, 0.125, 0.0625}
	for i, value := range want {
		if got := readF64(t, data, i*4); got != value {
			t.Fatalf("weights[%d] = %v, want %v", i, got, value)
		}
	}
	if _, err := p.Pack(map[string]any{"weights": []float64{1, 2}}); !errors.Is(err, impl.ErrTypeMismatch) {
		t.Fatalf("short array error = %v, want ErrTypeMismatch", err)
	}
}

func TestMaxSizeRejectsOversizedLayout(t *testing.T) {
	p := impl.NewUniformBufferPacker(impl.PackerConfig{MaxSize: 32, Stage: "vertex"})
	if err := p.Declare("first", "vec4", 1); err != nil {
		t.Fatalf("Declare(first) failed: %v", err)
	}
	if err := p.Declare("second", "vec4", 1); err != nil {
		t.Fatalf("Declare(second) failed: %v", err)
	}
	if err := p.Declare("third", "vec4", 1); !errors.Is(err, impl.ErrBufferFull) {
		t.Fatalf("oversized declare error = %v, want ErrBufferFull", err)
	}
	if got := p.Size(); got != 32 {
		t.Fatalf("size after rejection = %d, want 32", got)
	}
	if _, err := p.OffsetOf("third"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("rejected member offset error = %v, want ErrUnknownMember", err)
	}
}

func TestDeclareRejectsShapeConflictAcrossStages(t *testing.T) {
	p := impl.NewUniformBufferPacker(impl.PackerConfig{MaxSize: 256, Stage: "vertex"})
	if err := p.Declare("tint", "float", 1); err != nil {
		t.Fatalf("Declare in vertex failed: %v", err)
	}
	if err := p.SetStage("fragment"); err != nil {
		t.Fatalf("SetStage(fragment) failed: %v", err)
	}
	if err := p.Declare("tint", "vec4", 1); !errors.Is(err, impl.ErrStageConflict) {
		t.Fatalf("fragment reshape error = %v, want ErrStageConflict", err)
	}
	if err := p.Declare("tint", "float", 1); err != nil {
		t.Fatalf("shared declaration across stages failed: %v", err)
	}
	if got := p.Size(); got != 16 {
		t.Fatalf("size after shared declaration = %d, want 16", got)
	}
}

func TestBindGroupAndReset(t *testing.T) {
	p := newPacker()
	if err := p.BindGroup(-1); !errors.Is(err, impl.ErrInvalidGroup) {
		t.Fatalf("negative group error = %v, want ErrInvalidGroup", err)
	}
	if err := p.BindGroup(3); err != nil {
		t.Fatalf("BindGroup(3) failed: %v", err)
	}
	if got := p.Group(); got != 3 {
		t.Fatalf("group = %d, want 3", got)
	}
	if err := p.Declare("gain", "float", 1); err != nil {
		t.Fatalf("Declare failed: %v", err)
	}
	if err := p.SetStage("fragment"); err != nil {
		t.Fatalf("SetStage failed: %v", err)
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if got := p.Size(); got != 0 {
		t.Fatalf("size after reset = %d, want 0", got)
	}
	if got := p.Group(); got != 0 {
		t.Fatalf("group after reset = %d, want 0", got)
	}
	if got := p.Stage(); got != "vertex" {
		t.Fatalf("stage after reset = %q, want vertex", got)
	}
	if _, err := p.OffsetOf("gain"); !errors.Is(err, impl.ErrUnknownMember) {
		t.Fatalf("member survived reset: err = %v", err)
	}
}

func TestSnapshotRestoreKeepsDeclarations(t *testing.T) {
	p := newPacker()
	if err := p.Declare("opacity", "float", 1); err != nil {
		t.Fatalf("Declare(opacity) failed: %v", err)
	}
	if err := p.Declare("tint", "vec4", 1); err != nil {
		t.Fatalf("Declare(tint) failed: %v", err)
	}
	if err := p.BindGroup(2); err != nil {
		t.Fatalf("BindGroup failed: %v", err)
	}
	if err := p.SetStage("fragment"); err != nil {
		t.Fatalf("SetStage failed: %v", err)
	}
	want, err := p.Pack(map[string]any{"opacity": 0.5, "tint": [4]float64{1, 0, 0, 1}})
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newPacker()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Size(); got != 32 {
		t.Fatalf("restored size = %d, want 32", got)
	}
	offset, err := restored.OffsetOf("tint")
	if err != nil {
		t.Fatalf("restored OffsetOf failed: %v", err)
	}
	if offset != 16 {
		t.Fatalf("restored tint offset = %d, want 16", offset)
	}
	if got := restored.Group(); got != 2 {
		t.Fatalf("restored group = %d, want 2", got)
	}
	if got := restored.Stage(); got != "fragment" {
		t.Fatalf("restored stage = %q, want fragment", got)
	}
	got, err := restored.Pack(map[string]any{"opacity": 0.5, "tint": [4]float64{1, 0, 0, 1}})
	if err != nil {
		t.Fatalf("restored Pack failed: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored Pack = %v, want %v", got, want)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Size(); got != 32 {
		t.Fatalf("size after corrupt Restore = %d, want 32", got)
	}
}

func TestConcurrentPackProducesStableBytes(t *testing.T) {
	p := newPacker()
	if err := p.Declare("opacity", "float", 1); err != nil {
		t.Fatalf("Declare(opacity) failed: %v", err)
	}
	if err := p.Declare("tint", "vec4", 1); err != nil {
		t.Fatalf("Declare(tint) failed: %v", err)
	}
	if err := p.Declare("scale", "float", 1); err != nil {
		t.Fatalf("Declare(scale) failed: %v", err)
	}
	values := func() map[string]any {
		return map[string]any{"opacity": 0.5, "tint": [4]float64{0.1, 0.2, 0.3, 1}, "scale": 2.0}
	}
	want, err := p.Pack(values())
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}
	if len(want) != 48 {
		t.Fatalf("payload length = %d, want 48", len(want))
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	diffs := 0
	errs := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				got, err := p.Pack(values())
				mu.Lock()
				if err != nil {
					errs++
				} else if !bytes.Equal(got, want) {
					diffs++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if errs != 0 {
		t.Fatalf("concurrent Pack errors = %d", errs)
	}
	if diffs != 0 {
		t.Fatalf("concurrent Pack byte diffs = %d", diffs)
	}
}
