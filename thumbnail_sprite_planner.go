package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidConfig   = errors.New("invalid sprite config")
	ErrInvalidInterval = errors.New("invalid exclusion interval")
	ErrInvalidDuration = errors.New("invalid video duration")
	ErrInvalidKeyframe = errors.New("invalid keyframe")
	ErrKeyframeOrder   = errors.New("keyframe added out of order")
	ErrNoPlan          = errors.New("plan has not been generated")
	ErrPlanCommitted   = errors.New("plan is committed")
	ErrPageOutOfRange  = errors.New("page out of range")
	ErrBadSnapshot     = errors.New("invalid sprite snapshot")
)

// SpriteConfig describes the tile geometry and the two page budgets.
type SpriteConfig struct {
	TileWidth        int
	TileHeight       int
	Columns          int
	MaxTilesPerPage  int
	MaxPixelsPerPage int
	TargetIntervalMs int64
}

// Interval is a span of the source video whose frames must not be sampled.
type Interval struct {
	StartMs int64
	EndMs   int64
}

// Keyframe is one entry of the keyframe index used for backward alignment.
type Keyframe struct {
	AtMs int64
	ID   string
}

// Tile is one thumbnail slot of the sprite sheet.
type Tile struct {
	Page       int
	Index      int
	Row        int
	Col        int
	SampleMs   int64
	KeyframeID string
	OffsetMs   int64
}

// PageGrid is the grid layout of a single sprite page.
type PageGrid struct {
	Page    int
	Columns int
	Rows    int
	Tiles   int
	Pixels  int
}

// BudgetReport summarises the whole plan against the configured budgets.
type BudgetReport struct {
	Tiles      int
	Pixels     int
	Pages      int
	PerPage    []PageGrid
	Downscaled bool
}

// SpritePlan is the generated page order with every tile placed.
type SpritePlan struct {
	DurationMs int64
	Pages      int
	Tiles      []Tile
	Committed  bool
}

// ThumbnailSpritePlanner builds sprite sheet plans for long videos.
type ThumbnailSpritePlanner struct {
	mu        sync.Mutex
	cfg       SpriteConfig
	intervals []Interval
	keyframes []Keyframe
	plan      SpritePlan
	planned   bool
	committed bool
}

func NewThumbnailSpritePlanner(cfg SpriteConfig) (*ThumbnailSpritePlanner, error) {
	return &ThumbnailSpritePlanner{cfg: cfg}, nil
}

func (p *ThumbnailSpritePlanner) AddInterval(startMs, endMs int64) error {
	return errNotImplemented
}

func (p *ThumbnailSpritePlanner) AddKeyframe(atMs int64, id string) error {
	return errNotImplemented
}

func (p *ThumbnailSpritePlanner) Plan(durationMs int64) (SpritePlan, error) {
	return SpritePlan{}, errNotImplemented
}

func (p *ThumbnailSpritePlanner) TileAt(page, index int) (Tile, bool) {
	return Tile{}, false
}

func (p *ThumbnailSpritePlanner) Grid(page int) (PageGrid, error) {
	return PageGrid{}, errNotImplemented
}

func (p *ThumbnailSpritePlanner) PageCount() int {
	return 0
}

func (p *ThumbnailSpritePlanner) Budget() (BudgetReport, error) {
	return BudgetReport{}, errNotImplemented
}

func (p *ThumbnailSpritePlanner) Commit() error {
	return errNotImplemented
}

func (p *ThumbnailSpritePlanner) Committed() bool {
	return false
}

func (p *ThumbnailSpritePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *ThumbnailSpritePlanner) Restore(data []byte) error {
	return errNotImplemented
}
