package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankShard          = errors.New("shard id is required")
	ErrShardExists         = errors.New("shard already registered")
	ErrShardLimit          = errors.New("shard limit reached")
	ErrUnknownShard        = errors.New("shard not registered")
	ErrWatermarkRegression = errors.New("watermark moved backwards")
	ErrWindowLimit         = errors.New("open window limit reached")
	ErrWindowNotFound      = errors.New("window not found")
	ErrWindowCommitted     = errors.New("window already committed")
	ErrLateLimit           = errors.New("late buffer limit reached")
	ErrInvalidLateness     = errors.New("lateness must not be negative")
	ErrBadCheckpoint       = errors.New("invalid shard checkpoint")
	ErrBadSnapshot         = errors.New("invalid ledger snapshot")
)

// Config 是分片与窗口的静态配置。
type Config struct {
	MaxShards  int
	MaxWindows int
	MaxLate    int
	Lateness   int64
	WindowSize int64
}

// Event 是一条带事件时间的采集记录。
type Event struct {
	Shard   string
	Seq     uint64
	Time    int64
	Payload string
}

// Verdict 是一条事件的接收结论。
type Verdict struct {
	Accepted  bool
	Late      bool
	Duplicate bool
	Watermark int64
}

// Window 是一个已结算的滚动窗口。
type Window struct {
	ID        string
	Shard     string
	Start     int64
	End       int64
	Count     int
	Committed bool
}

// Stats 是账本的计数快照。
type Stats struct {
	Shards    int
	Events    int
	Late      int
	Windows   int
	Committed int
	Watermark int64
}

type WatermarkShardLedger struct {
	mu  sync.Mutex
	cfg Config
}

func NewWatermarkShardLedger(cfg Config) *WatermarkShardLedger {
	return &WatermarkShardLedger{cfg: cfg}
}

func (l *WatermarkShardLedger) RegisterShard(id string) error {
	return errNotImplemented
}

func (l *WatermarkShardLedger) Advance(shard string, watermark int64) error {
	return errNotImplemented
}

func (l *WatermarkShardLedger) Watermark() int64 {
	return 0
}

func (l *WatermarkShardLedger) Add(shard string, ev Event) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

func (l *WatermarkShardLedger) Close(now int64) []Window {
	return nil
}

func (l *WatermarkShardLedger) Late(shard string) []Event {
	return nil
}

func (l *WatermarkShardLedger) Commit(windowID string) error {
	return errNotImplemented
}

func (l *WatermarkShardLedger) SetLateness(d int64) error {
	return errNotImplemented
}

func (l *WatermarkShardLedger) RestoreShard(id string, checkpoint []byte) error {
	return errNotImplemented
}

func (l *WatermarkShardLedger) Stats() Stats {
	return Stats{}
}

func (l *WatermarkShardLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *WatermarkShardLedger) Restore(data []byte) error {
	return errNotImplemented
}
