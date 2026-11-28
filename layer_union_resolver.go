package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	KindFile = "file"
	KindDir  = "dir"
)

var (
	ErrBlankLayer    = errors.New("layer id is required")
	ErrInvalidPath   = errors.New("invalid path")
	ErrPathTooDeep   = errors.New("path exceeds max depth")
	ErrInvalidKind   = errors.New("invalid entry kind")
	ErrLayerExists   = errors.New("layer already exists")
	ErrLayerNotFound = errors.New("layer not found")
	ErrLayerLimit    = errors.New("layer limit reached")
	ErrEntryLimit    = errors.New("layer entry limit reached")
	ErrTypeConflict  = errors.New("path kind conflicts with existing entry")
	ErrNoUpper       = errors.New("no writable upper layer")
	ErrNotVisible    = errors.New("path is not visible in merged view")
	ErrBadSnapshot   = errors.New("invalid union snapshot")
)

type Limits struct {
	MaxLayers          int `json:"max_layers"`
	MaxEntriesPerLayer int `json:"max_entries_per_layer"`
	MaxPathDepth       int `json:"max_path_depth"`
}

type Entry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	Mode uint32 `json:"mode"`
}

type Trace struct {
	Path     string   `json:"path"`
	Visible  bool     `json:"visible"`
	Winner   string   `json:"winner"`
	Kind     string   `json:"kind"`
	Shadowed []string `json:"shadowed"`
	Opaque   bool     `json:"opaque"`
	Whiteout bool     `json:"whiteout"`
}

type LayerInfo struct {
	ID      string `json:"id"`
	Upper   bool   `json:"upper"`
	Entries int    `json:"entries"`
}

type LayerUnionResolver struct {
	mu        sync.Mutex
	limits    Limits
	layers    map[string][]Entry
	order     []string
	upper     string
	whiteouts map[string]bool
	opaques   map[string]bool
}

func NewLayerUnionResolver(limits Limits) *LayerUnionResolver {
	return &LayerUnionResolver{
		limits:    limits,
		layers:    map[string][]Entry{},
		whiteouts: map[string]bool{},
		opaques:   map[string]bool{},
	}
}

func (r *LayerUnionResolver) AddLayer(id string, entries []Entry) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) SetUpper(id string) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) Lookup(path string) (Entry, bool, error) {
	return Entry{}, false, errNotImplemented
}

func (r *LayerUnionResolver) List(dir string) ([]Entry, error) {
	return nil, errNotImplemented
}

func (r *LayerUnionResolver) Whiteout(path string) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) SetOpaque(dir string) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) Create(path string, e Entry) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) Rename(oldPath, newPath string) error {
	return errNotImplemented
}

func (r *LayerUnionResolver) Explain(path string) (Trace, error) {
	return Trace{}, errNotImplemented
}

func (r *LayerUnionResolver) Layers() []LayerInfo {
	return nil
}

func (r *LayerUnionResolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *LayerUnionResolver) Restore(data []byte) error {
	return errNotImplemented
}
