# batch50-go-data-crawl-04

实时采集链路切到多分片以后，报表组连续两天拿到偏小的汇总：某个分片的位点被上游回拨，窗口提前结算，晚到的记录直接消失；另外几个任务是同一个窗口被重复提交，下游对账翻倍；运维重启一台采集机后，已提交的窗口又被重新算了一遍。问题集中在事件时间水位与分片窗口账本这一层，落点是 `gsb/batch50-go-data-crawl-04` 的 `watermark_shard_ledger.go`，类型名 `WatermarkShardLedger`，包名 `task`，只允许使用标准库。

需要用到的接口：

```go
NewWatermarkShardLedger(cfg Config) *WatermarkShardLedger
RegisterShard(id string) error
Advance(shard string, watermark int64) error
Watermark() int64
Add(shard string, ev Event) (Verdict, error)
Close(now int64) []Window
Late(shard string) []Event
Commit(windowID string) error
SetLateness(d int64) error
RestoreShard(id string, checkpoint []byte) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 分片标识空白返回 `ErrBlankShard`，重复注册返回 `ErrShardExists`，超过 `MaxShards` 返回 `ErrShardLimit`，被拒的调用不得留下分片或改动计数。
2. `Advance` 对未注册分片返回 `ErrUnknownShard`；位点只能前进，回拨返回 `ErrWatermarkRegression`，且分片位点与全局水位都保持原值。
3. 全局水位取各分片位点的最小值，只允许单调前进；单个分片大幅前进不能推动全局水位，也不能让别的分片已开窗口提前结算。
4. `Add` 对未注册分片返回 `ErrUnknownShard`；同一分片内重复序号按幂等忽略，返回重复标记且不增加窗口计数。
5. 事件按 `WindowSize` 归入左闭右开的窗口；当全局水位严格越过窗口结束时间加允许迟到时，该窗口可被 `Close` 结算，结算前的事件仍计入原窗口。
6. 事件到达时若所属窗口已经越过截止时间，则进入迟到旁路：`Verdict` 标记为迟到，`Late` 按分片返回原始顺序，迟到事件不改变已关闭窗口的结果，也不回退水位。
7. `Commit` 只能成功一次，重复提交返回 `ErrWindowCommitted`，未知窗口返回 `ErrWindowNotFound`；已提交窗口不会被后续 `Close` 再次返回。
8. 每个分片的迟到缓冲区受 `MaxLate` 硬顶约束，写满后返回 `ErrLateLimit`，已缓冲的事件保持原样；开窗数量超过 `MaxWindows` 时返回 `ErrWindowLimit`。
9. `SetLateness` 拒绝负值并返回 `ErrInvalidLateness`；`Close` 只结算截止时间已过且水位已越过的窗口，`now` 晚于截止时间才允许结算。
10. `RestoreShard` 对未知分片返回 `ErrUnknownShard`，检查点损坏返回 `ErrBadCheckpoint`；恢复后该分片的位点、迟到旁路归属与已提交状态保持不变。
11. `Watermark`、`Close`、`Commit` 与 `Add` 共用同一把锁，容量检查与写入处于同一临界区；`Stats` 的分片数、事件数、迟到数、窗口数与已提交数必须与账本一致。
12. `Snapshot` 与 `Restore` 整份保存与整份替换，损坏快照返回 `ErrBadSnapshot` 且不破坏当前账本；恢复后已提交窗口按幂等跳过，不得重新结算。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定分片名写死结果；水位回拨、迟到旁路与恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-crawl-04`，包名 `task`，实现文件 `watermark_shard_ledger.go`，测试文件位于 `tests/test_watermark_shard_ledger_test.go`。
