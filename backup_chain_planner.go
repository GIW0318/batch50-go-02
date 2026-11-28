package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

const (
	BackupFull        = "full"
	BackupIncremental = "incremental"
)

var (
	ErrBackupIDRequired   = errors.New("backup id is required")
	ErrBackupNotFound     = errors.New("backup not found")
	ErrInvalidKind        = errors.New("invalid backup kind")
	ErrParentRequired     = errors.New("incremental backup requires a parent")
	ErrParentNotCompleted = errors.New("parent backup is not completed")
	ErrChainDepthLimit    = errors.New("chain depth limit reached")
	ErrChainLengthLimit   = errors.New("chain backup limit reached")
	ErrTotalBytesLimit    = errors.New("total retained bytes limit reached")
	ErrUnrecoverable      = errors.New("backup chain is unrecoverable")
	ErrHasDependents      = errors.New("backup has dependents")
	ErrStalePlan          = errors.New("deletion plan is stale")
	ErrBadSnapshot        = errors.New("invalid planner snapshot")
)

// PlannerConfig carries retention and capacity limits.
type PlannerConfig struct {
	Retention          time.Duration
	MaxChainDepth      int
	MaxBackupsPerChain int
	MaxTotalBytes      int64
}

// Backup is one full or incremental backup in a chain.
type Backup struct {
	ID        string
	Kind      string
	CreatedAt time.Time
}

// BackupStatus is the visible projection of one backup.
type BackupStatus struct {
	ID            string
	Kind          string
	Completed     bool
	Unrecoverable bool
	Depth         int
	ChainLength   int
	SizeBytes     int64
}

// DeletionPlan is a retention decision frozen at one generation.
type DeletionPlan struct {
	Generation uint64
	Deletable  []string
	Kept       []string
}

// BackupChainPlanner tracks backup parent links, retention plans and
// recoverable restore chains.
type BackupChainPlanner struct {
	cfg PlannerConfig
	mu  sync.Mutex
}

func NewBackupChainPlanner(cfg PlannerConfig) *BackupChainPlanner {
	return &BackupChainPlanner{cfg: cfg}
}

func (p *BackupChainPlanner) Register(b Backup) (string, error) {
	return "", errNotImplemented
}

func (p *BackupChainPlanner) LinkParent(backupID, parentID string) error {
	return errNotImplemented
}

func (p *BackupChainPlanner) Complete(backupID string, sizeBytes int64) error {
	return errNotImplemented
}

func (p *BackupChainPlanner) PlanRetention(now time.Time) (DeletionPlan, error) {
	return DeletionPlan{}, errNotImplemented
}

func (p *BackupChainPlanner) ApplyPlan(plan DeletionPlan) (int, error) {
	return 0, errNotImplemented
}

func (p *BackupChainPlanner) Delete(backupID string) (int, error) {
	return 0, errNotImplemented
}

func (p *BackupChainPlanner) RecoverableChain(restorePointID string) ([]string, error) {
	return nil, errNotImplemented
}

func (p *BackupChainPlanner) Status(backupID string) (BackupStatus, error) {
	return BackupStatus{}, errNotImplemented
}

func (p *BackupChainPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *BackupChainPlanner) Restore(data []byte) error {
	return errNotImplemented
}
