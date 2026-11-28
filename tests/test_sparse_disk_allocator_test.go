package task

import (
	"errors"
	"testing"

	impl "gsb/batch50-go-sys-virt2-01"
)

func diskFixture(t *testing.T) *impl.SparseDiskAllocator {
	t.Helper()
	d := impl.NewSparseDiskAllocator(impl.DiskConfig{ClusterSize: impl.ClusterSize, MaxClusters: 8})
	if err := d.Create(32768); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return d
}

func writeString(t *testing.T, d *impl.SparseDiskAllocator, off int64, s string) {
	t.Helper()
	if err := d.Write(off, []byte(s)); err != nil {
		t.Fatalf("Write(%d, %q): %v", off, s, err)
	}
}

func readExact(t *testing.T, d *impl.SparseDiskAllocator, off int64, n int) []byte {
	t.Helper()
	buf, err := d.Read(off, n)
	if err != nil {
		t.Fatalf("Read(%d, %d): %v", off, n, err)
	}
	if len(buf) != n {
		t.Fatalf("Read(%d, %d) returned %d bytes, want %d", off, n, len(buf), n)
	}
	return buf
}

func TestCreateLeavesCapacityEmpty(t *testing.T) {
	d := impl.NewSparseDiskAllocator(impl.DiskConfig{ClusterSize: impl.ClusterSize, MaxClusters: 3})
	if err := d.Create(16384); err != nil {
		t.Fatalf("Create: %v", err)
	}
	used, limit := d.Capacity()
	if used != 0 || limit != 3 {
		t.Fatalf("capacity = (%d, %d), want (0, 3)", used, limit)
	}
}

func TestWriteAllocatesOneCluster(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "hello")
	if used, _ := d.Capacity(); used != 1 {
		t.Fatalf("used clusters = %d, want 1", used)
	}
	if rc := d.RefCount(0); rc != 1 {
		t.Fatalf("refcount of cluster 0 = %d, want 1", rc)
	}
}

func TestWriteThenReadRoundTrip(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 4096, "payload")
	got := readExact(t, d, 4096, 7)
	if string(got) != "payload" {
		t.Fatalf("read = %q, want %q", string(got), "payload")
	}
}

func TestReadHoleReturnsZeros(t *testing.T) {
	d := diskFixture(t)
	got := readExact(t, d, 8192, 8)
	for i, b := range got {
		if b != 0 {
			t.Fatalf("hole byte %d = %d, want 0", i, b)
		}
	}
}

func TestWriteOutOfRangeRejected(t *testing.T) {
	d := diskFixture(t)
	err := d.Write(32766, []byte("abcd"))
	if !errors.Is(err, impl.ErrOutOfRange) {
		t.Fatalf("write past device: got %v, want ErrOutOfRange", err)
	}
	if used, _ := d.Capacity(); used != 0 {
		t.Fatalf("used clusters after rejected write = %d, want 0", used)
	}
}

func TestWriteBeyondClusterLimitRejected(t *testing.T) {
	d := impl.NewSparseDiskAllocator(impl.DiskConfig{ClusterSize: impl.ClusterSize, MaxClusters: 1})
	if err := d.Create(32768); err != nil {
		t.Fatalf("Create: %v", err)
	}
	writeString(t, d, 0, "aaaa")
	err := d.Write(4096, []byte("bbbb"))
	if !errors.Is(err, impl.ErrClusterLimit) {
		t.Fatalf("second cluster: got %v, want ErrClusterLimit", err)
	}
	if used, _ := d.Capacity(); used != 1 {
		t.Fatalf("used clusters = %d, want 1", used)
	}
	if got := readExact(t, d, 0, 4); string(got) != "aaaa" {
		t.Fatalf("cluster 0 changed after rejected write: %q", string(got))
	}
}

func TestWriteAcrossClustersReadsBack(t *testing.T) {
	d := diskFixture(t)
	data := make([]byte, 5000)
	for i := range data {
		data[i] = byte('a' + i%26)
	}
	if err := d.Write(0, data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if used, _ := d.Capacity(); used != 2 {
		t.Fatalf("used clusters = %d, want 2", used)
	}
	got := readExact(t, d, 0, len(data))
	for i := range data {
		if got[i] != data[i] {
			t.Fatalf("byte %d = %d, want %d", i, got[i], data[i])
		}
	}
}

func TestSnapshotAndDropTrackRefCount(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "seed")
	if err := d.Snapshot("s1"); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if rc := d.RefCount(0); rc != 2 {
		t.Fatalf("refcount after snapshot = %d, want 2", rc)
	}
	if err := d.DropSnapshot("s1"); err != nil {
		t.Fatalf("DropSnapshot: %v", err)
	}
	if rc := d.RefCount(0); rc != 1 {
		t.Fatalf("refcount after drop = %d, want 1", rc)
	}
	if used, _ := d.Capacity(); used != 1 {
		t.Fatalf("used clusters = %d, want 1", used)
	}
}

func TestSnapshotIsolatesOverwrittenData(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "AAAA")
	if err := d.Snapshot("base"); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	writeString(t, d, 0, "BBBB")
	if got := readExact(t, d, 0, 4); string(got) != "BBBB" {
		t.Fatalf("live read = %q, want %q", string(got), "BBBB")
	}
	if err := d.Restore("base"); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := readExact(t, d, 0, 4); string(got) != "AAAA" {
		t.Fatalf("read after restore = %q, want %q", string(got), "AAAA")
	}
}

func TestRestoreUnknownSnapshotRejected(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "keep")
	err := d.Restore("missing")
	if !errors.Is(err, impl.ErrUnknownSnapshot) {
		t.Fatalf("restore missing: got %v, want ErrUnknownSnapshot", err)
	}
	if got := readExact(t, d, 0, 4); string(got) != "keep" {
		t.Fatalf("data changed by failed restore: %q", string(got))
	}
}

func TestDropSnapshotTwiceRejected(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "x")
	if err := d.Snapshot("s1"); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := d.DropSnapshot("s1"); err != nil {
		t.Fatalf("first drop: %v", err)
	}
	if err := d.DropSnapshot("s1"); !errors.Is(err, impl.ErrUnknownSnapshot) {
		t.Fatalf("second drop: got %v, want ErrUnknownSnapshot", err)
	}
}

func TestTrimReleasesWholeRange(t *testing.T) {
	d := diskFixture(t)
	data := make([]byte, 8192)
	if err := d.Write(0, data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if used, _ := d.Capacity(); used != 2 {
		t.Fatalf("used clusters = %d, want 2", used)
	}
	freed, err := d.Trim(0, 8192)
	if err != nil {
		t.Fatalf("Trim: %v", err)
	}
	if freed != 2 {
		t.Fatalf("Trim freed %d clusters, want 2", freed)
	}
	if used, _ := d.Capacity(); used != 0 {
		t.Fatalf("used clusters after trim = %d, want 0", used)
	}
}

func TestTrimKeepsPartialRange(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "left")
	writeString(t, d, 4096, "right")
	freed, err := d.Trim(0, 4096)
	if err != nil {
		t.Fatalf("Trim: %v", err)
	}
	if freed != 1 {
		t.Fatalf("Trim freed %d clusters, want 1", freed)
	}
	if used, _ := d.Capacity(); used != 1 {
		t.Fatalf("used clusters = %d, want 1", used)
	}
	if got := readExact(t, d, 4096, 5); string(got) != "right" {
		t.Fatalf("surviving cluster = %q, want %q", string(got), "right")
	}
}

func TestSnapshotNamesSorted(t *testing.T) {
	d := diskFixture(t)
	writeString(t, d, 0, "z")
	if err := d.Snapshot("zeta"); err != nil {
		t.Fatalf("Snapshot zeta: %v", err)
	}
	if err := d.Snapshot("alpha"); err != nil {
		t.Fatalf("Snapshot alpha: %v", err)
	}
	names := d.SnapshotNames()
	if len(names) != 2 || names[0] != "alpha" || names[1] != "zeta" {
		t.Fatalf("SnapshotNames = %v, want [alpha zeta]", names)
	}
}

func TestUsedBytesFollowsAllocation(t *testing.T) {
	d := diskFixture(t)
	if got := d.UsedBytes(); got != 0 {
		t.Fatalf("initial UsedBytes = %d, want 0", got)
	}
	writeString(t, d, 0, "0123456789")
	if got := d.UsedBytes(); got != 4096 {
		t.Fatalf("UsedBytes after one cluster = %d, want 4096", got)
	}
	writeString(t, d, 4096, "0123456789")
	if got := d.UsedBytes(); got != 8192 {
		t.Fatalf("UsedBytes after two clusters = %d, want 8192", got)
	}
	if _, err := d.Trim(0, 8192); err != nil {
		t.Fatalf("Trim: %v", err)
	}
	if got := d.UsedBytes(); got != 0 {
		t.Fatalf("UsedBytes after trim = %d, want 0", got)
	}
}
