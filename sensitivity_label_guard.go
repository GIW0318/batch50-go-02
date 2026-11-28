package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	LevelPublic       = "public"
	LevelInternal     = "internal"
	LevelConfidential = "confidential"
	LevelRestricted   = "restricted"
)

const (
	CategoryGeneral    = "general"
	CategoryPII        = "pii"
	CategoryFinancial  = "financial"
	CategoryHealth     = "health"
	CategoryCredential = "credential"
)

const (
	TransformCopy = "copy"
	TransformMask = "mask"
	TransformHash = "hash"
)

var (
	ErrBlankAsset         = errors.New("asset id is required")
	ErrBlankField         = errors.New("field name is required")
	ErrUnknownLevel       = errors.New("unknown sensitivity level")
	ErrUnknownCategory    = errors.New("unknown sensitivity category")
	ErrDuplicateField     = errors.New("field appears twice in one batch")
	ErrBatchLimit         = errors.New("batch field limit reached")
	ErrFieldLimit         = errors.New("field label limit reached")
	ErrLabelNotFound      = errors.New("sensitivity label not found")
	ErrUnknownTransform   = errors.New("unknown transform")
	ErrAggregateTooSmall  = errors.New("aggregate group below threshold")
	ErrIdentifyingColumn  = errors.New("aggregate output keeps an identifying column")
	ErrTicketRequired     = errors.New("approval ticket is required")
	ErrTicketUsed         = errors.New("approval ticket already used")
	ErrTicketStale        = errors.New("approval ticket bound to an older label version")
	ErrDowngradeDenied    = errors.New("downgrade target is not lower than current level")
	ErrUnknownDestination = errors.New("destination is not registered")
	ErrDestinationLevel   = errors.New("destination max level is lower than field level")
	ErrBadSnapshot        = errors.New("invalid label snapshot")
)

// LabelLimits bounds one guard instance. All caps are hard limits.
type LabelLimits struct {
	MaxBatchFields    int
	MaxFieldsPerAsset int
	MinAggregateGroup int
}

// FieldLabel is the sensitivity label attached to one field of an asset.
type FieldLabel struct {
	AssetID    string   `json:"asset_id"`
	Field      string   `json:"field"`
	Level      string   `json:"level"`
	Categories []string `json:"categories"`
	Version    int64    `json:"version"`
}

// FieldAssign is one element of a batch label request.
type FieldAssign struct {
	Field      string   `json:"field"`
	Level      string   `json:"level"`
	Categories []string `json:"categories"`
}

// Transform describes what happens to a field between two tables.
type Transform struct {
	Kind    string   `json:"kind"`
	Removed []string `json:"removed"`
}

// AggregateSpec describes one aggregate output to be labelled.
type AggregateSpec struct {
	AssetID    string   `json:"asset_id"`
	GroupCount int      `json:"group_count"`
	GroupKeys  []string `json:"group_keys"`
	Measures   []string `json:"measures"`
	UniqueKeys []string `json:"unique_keys"`
}

// ExportRecord is the audit trail of one export decision.
type ExportRecord struct {
	AssetID     string   `json:"asset_id"`
	Destination string   `json:"destination"`
	Fields      []string `json:"fields"`
	MaxLevel    string   `json:"max_level"`
	Allowed     bool     `json:"allowed"`
}

// LabelStats is a monotonic counter block for one guard instance.
type LabelStats struct {
	Assets     int
	Fields     int
	Exports    int
	Denied     int
	Downgrades int
}

type downgradeTicket struct {
	AssetID string
	Field   string
	Target  string
	Version int64
}

// SensitivityLabelGuard keeps the label lattice, tickets and export policy.
type SensitivityLabelGuard struct {
	mu           sync.Mutex
	limits       LabelLimits
	labels       map[string]map[string]FieldLabel
	versions     map[string]int64
	destinations map[string]string
	tickets      map[string]downgradeTicket
	applied      map[string]string
	stats        LabelStats
}

func NewSensitivityLabelGuard(limits LabelLimits) *SensitivityLabelGuard {
	return &SensitivityLabelGuard{
		limits:       limits,
		labels:       make(map[string]map[string]FieldLabel),
		versions:     make(map[string]int64),
		destinations: make(map[string]string),
		tickets:      make(map[string]downgradeTicket),
		applied:      make(map[string]string),
	}
}

func (g *SensitivityLabelGuard) LabelField(assetID, field, level string, categories []string) error {
	return errNotImplemented
}

func (g *SensitivityLabelGuard) BatchLabel(assetID string, assigns []FieldAssign) (int, error) {
	return 0, errNotImplemented
}

func (g *SensitivityLabelGuard) Label(assetID, field string) (FieldLabel, bool) {
	return FieldLabel{}, false
}

func (g *SensitivityLabelGuard) FieldLabels(assetID string) []FieldLabel {
	return nil
}

func (g *SensitivityLabelGuard) Version(assetID string) int64 {
	return 0
}

func (g *SensitivityLabelGuard) Join(a, b FieldLabel) (FieldLabel, error) {
	return FieldLabel{}, errNotImplemented
}

func (g *SensitivityLabelGuard) Propagate(base FieldLabel, t Transform) (FieldLabel, error) {
	return FieldLabel{}, errNotImplemented
}

func (g *SensitivityLabelGuard) Aggregate(spec AggregateSpec) (FieldLabel, error) {
	return FieldLabel{}, errNotImplemented
}

func (g *SensitivityLabelGuard) RequestDowngrade(assetID, field, target, ticket string) error {
	return errNotImplemented
}

func (g *SensitivityLabelGuard) ApplyDowngrade(assetID, field, ticket string) error {
	return errNotImplemented
}

func (g *SensitivityLabelGuard) SetDestinationMax(destination, level string) error {
	return errNotImplemented
}

func (g *SensitivityLabelGuard) Export(assetID, destination string, fields []string) (ExportRecord, error) {
	return ExportRecord{}, errNotImplemented
}

func (g *SensitivityLabelGuard) Stats() LabelStats {
	return LabelStats{}
}

func (g *SensitivityLabelGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (g *SensitivityLabelGuard) Restore(data []byte) error {
	return errNotImplemented
}
