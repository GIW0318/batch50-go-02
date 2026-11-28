周四凌晨机房搬迁演练，运维把一台承载订单库的虚拟机热迁到新宿主机，预拷贝窗口比计划长了四倍，最后仍被降级成停机拷贝；切换完成后源端虚拟机又跑了一段时间，尾部写入直接丢失。复盘时问题成串：脏页位图每轮都被整张清掉，本轮没来得及拷贝的页在下一轮凭空消失，收敛判断只盯当下剩余页数，每一轮都判定还要再等一轮；同一轮重复上报完成时已拷贝页被重复计数；现场想终止迁移，执行之后还能继续开新一轮。请在模块 `gsb/batch50-go-sys-virt-02` 的 `live_migration_tracker.go` 中完善 `LiveMigrationTracker`，包名 `task`，测试经 `gsb/batch50-go-sys-virt-02` 导入，把按轮推进、收敛裁决与停机切换收成可恢复的一体流程。

关键签名：

```go
NewLiveMigrationTracker(cfg Config) *LiveMigrationTracker
SetMemory(pages int, pageSize int) error
BitmapBytes() int
Dirty(start, count int) error
BeginRound(bandwidth int) (Round, error)
CompleteRound(r Round, copied []int) (Progress, error)
Converged() bool
EstimateDowntime() time.Duration
SwitchOver(at time.Time) error
Abort(reason string) error
State() (State, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `SetMemory` 只允许在空闲阶段调用，页数与页大小必须为正，页数超过 `MaxPages` 返回 `ErrPageLimit`，其余非法几何返回 `ErrBadMemory`；初始化后脏页数为零。
2. `BitmapBytes` 返回按字节对齐后的位图长度，十页必须给出两字节，不能按位四舍五入。
3. `Dirty` 的起始页不得为负、数量必须为正、结束页不得超过内存页数，越界返回 `ErrPageRange`；合法调用只登记页号，不复制也不清零。
4. `BeginRound` 的带宽小于一页返回 `ErrBandwidth`；轮次从 1 开始递增，每轮预算为带宽除以页大小所得的页数，`Round.Dirty` 按页号升序给出当前全部脏页，`Assigned` 取预算与脏页数的较小值；超过 `MaxRounds` 返回 `ErrRoundLimit`。
5. `CompleteRound` 只接受当前轮次，轮次不符返回 `ErrRoundMismatch`；上报了本轮脏页集合之外的页返回 `ErrUnexpectedPage`，且整次上报不生效。
6. 上报中同一页重复出现只计一次；真正拷贝成功的页从位图清除，本轮未被拷贝的页继续留在位图里，下一轮仍参与预拷贝，不能当作已同步。
7. `Progress` 给出本轮次、去重后的拷贝页数、剩余脏页数、总页数与本轮带宽；被拒绝的上报不得改写任何计数。
8. 收敛按估算停机时间判断：以剩余脏页加上下一轮预计新增的脏页换算所需轮次，再乘 `RoundLatency`，不超过 `DowntimeLimit` 即为收敛；没有脏页时停机时间为零且直接收敛。
9. `SwitchOver` 在未收敛时返回 `ErrNotConverged`；收敛后调用把阶段置为已切换并记录切换时刻，此后源端写入一律返回 `ErrSourceSealed`。
10. 重复调用 `SwitchOver` 按幂等返回成功，阶段保持已切换，已记录的切换时刻不得被后来的时刻覆盖。
11. `Abort` 记录原因并把阶段置为已中止，之后 `BeginRound`、`CompleteRound`、`SwitchOver` 一律返回 `ErrAborted`，`State` 要如实给出阶段、页数、脏页数、轮次、收敛标志、停机估算、切换时刻与中止原因。
12. `Snapshot` 覆盖位图、轮次、阶段、带宽与切换时刻；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏当前有效状态。

硬约束：

- 并发与原子性：`Dirty`、`BeginRound`、`CompleteRound`、`SwitchOver` 与 `Abort` 会并发发生，全部串行化；`State`、`Snapshot`、`Converged` 只能看到某一完整轮次的边界，不能读到清了一半的位图。
- 快照与恢复：恢复后轮次继续递增、未拷贝页仍为脏页，迁移可从断点续跑；恢复失败不得留下半个位图。
- 容量上限：内存页数与轮次都是硬顶，超限一律报错，不能靠截断位图或偷偷回绕绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定页号写死结果。并发推进与重启续跑请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-sys-virt-02`，包名 `task`，实现文件 `live_migration_tracker.go`。在包目录执行：

```bash
go test ./...
```
