package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrClusterLimit reports that the cluster budget is exhausted.
	ErrClusterLimit = errors.New("cluster limit exceeded")
	// ErrOutOfRange reports a range outside the logical device.
	ErrOutOfRange = errors.New("range out of device")
	// ErrUnknownSnapshot reports a snapshot name that is not present.
	ErrUnknownSnapshot = errors.New("unknown snapshot")
	// ErrNotCreated reports use of the device before Create.
	ErrNotCreated = errors.New("device not created")
)

// ClusterSize is the default allocation unit in bytes.
const ClusterSize = 4096

// DiskConfig carries the geometry supplied by the caller.
type DiskConfig struct {
	ClusterSize int
	MaxClusters int
}

// SparseDiskAllocator manages cluster allocation and snapshot references.
type SparseDiskAllocator struct {
	cfg DiskConfig
}

// NewSparseDiskAllocator builds an allocator from cfg.
func NewSparseDiskAllocator(cfg DiskConfig) *SparseDiskAllocator {
	return &SparseDiskAllocator{cfg: cfg}
}

// Create registers a logical device of sizeBytes.
func (d *SparseDiskAllocator) Create(sizeBytes int64) error { return errNotImplemented }

// Write stores data at offset, allocating or copying clusters as needed.
func (d *SparseDiskAllocator) Write(offset int64, data []byte) error { return errNotImplemented }

// Read returns length bytes starting at offset.
func (d *SparseDiskAllocator) Read(offset int64, length int) ([]byte, error) {
	return nil, errNotImplemented
}

// Snapshot pins the current cluster map under name.
func (d *SparseDiskAllocator) Snapshot(name string) error { return errNotImplemented }

// DropSnapshot releases the references held by name.
func (d *SparseDiskAllocator) DropSnapshot(name string) error { return errNotImplemented }

// Restore rewinds the data view to snapshot name.
func (d *SparseDiskAllocator) Restore(name string) error { return errNotImplemented }

// RefCount returns the reference count of cluster.
func (d *SparseDiskAllocator) RefCount(cluster int) int { return 0 }

// Capacity returns allocated clusters and the configured limit.
func (d *SparseDiskAllocator) Capacity() (int, int) { return 0, 0 }

// Trim releases clusters inside the range and returns the released count.
func (d *SparseDiskAllocator) Trim(offset, length int64) (int, error) { return 0, errNotImplemented }

// SnapshotNames lists snapshots in ascending name order.
func (d *SparseDiskAllocator) SnapshotNames() []string { return nil }

// UsedBytes reports the bytes held by active clusters.
func (d *SparseDiskAllocator) UsedBytes() int64 { return 0 }
