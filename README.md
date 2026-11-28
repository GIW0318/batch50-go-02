周五下午宿主机内存告警，运维按预案给一批虚拟机胀大气球，结果三台机器先后触发整机回收：气球目标被压到保留量以下，来宾侧只确认了一部分页，宿主机却把未确认的页也算成已回收，接着又按错误的可用量继续压；有一台来宾迟到的确认带着旧代际号回来，计数器直接倒挂。事后核对，同一页被确认两次也算进归还量，连续几轮未确认时目标又被直接清零。请在模块 `gsb/batch50-go-sys-virt-04` 的 `balloon_memory_governor.go` 中完善 `BalloonMemoryGovernor`，包名 `task`，测试经 `gsb/batch50-go-sys-virt-04` 导入，把目标调整、来宾确认与超售保护收成一套能对账的流程。

关键签名：

```go
NewBalloonMemoryGovernor(policy Policy) *BalloonMemoryGovernor
SetNow(now time.Time) error
SetLimit(total, reserved int) error
SetTarget(target int) error
Inflate(pages int) (Ack, error)
Deflate(pages int) (Ack, error)
Ack(gen int, freed int) error
Usage() Usage
Reclaim(need int) (Plan, error)
SetPolicy(p Policy) error
Watchdog(now time.Time) error
History() []Observation
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `SetLimit` 要求总页数为正、保留页数非负且小于总页数，否则返回 `ErrInvalidLimit`；设置成功后目标与可用量都回到总页数，待确认量清零，代际号归零。
2. `SetTarget` 只接受落在保留量与总页数闭区间内的目标，越界返回 `ErrTargetOutOfRange`，被拒绝时既有目标不变。
3. `Inflate` 的页数必须为正，否则返回 `ErrBadPageCount`；目标减去页数低于保留量返回 `ErrReservedFloor`；成功时目标下调、代际号加一、待确认量累加，`Ack` 回报代际号、请求页数、接受页数、目标、可用量与待确认量。
4. `Deflate` 的页数必须为正，目标加上页数超过总页数返回 `ErrTargetOutOfRange`；成功时目标上调并推进代际号，待确认量不变。
5. `Ack` 的代际号必须等于当前代际，否则返回 `ErrStaleGeneration` 且不计入归还；确认页数为负返回 `ErrBadAck`；有效确认按待确认量截断后从待确认量与可用量中扣除，并累加到已回收量。
6. 已经归还过的页再次确认不重复计入归还量，但仍要刷新最后确认时间，不能因此报错或把计数做成负数。
7. `Usage` 报告总量、保留量、目标、可用量、待确认量、已回收量、代际号、连续未确认次数、是否不合作，并按 `Policy.PageSize` 换算字节。
8. `Reclaim` 的请求页数必须为正，否则返回 `ErrInvalidNeed`；可回收量取可用量减保留量，超出部分记入缺口；返回的分批页数合计必须等于实际可回收量，此调用只出计划不落地。
9. 策略开启超售上限时，总量与可用量之比超过 `MaxOversubRatio` 的收缩请求返回 `ErrOversubLimit`，不能继续压气球。
10. `SetPolicy` 校验页大小、超售上限、未确认上限、确认超时与历史条数，非法值返回 `ErrBadPolicy` 且保留原策略。
11. `Watchdog` 在待确认量大于零且距最后确认超过 `AckTimeout` 时累加未确认次数；达到 `MaxUnacked` 时标记来宾不合作并把目标回退到上一次已确认的目标，返回 `ErrGuestUnresponsive`；待确认量清零时重置未确认次数。
12. `History` 按发生顺序保留确认记录，条数上限为 `HistoryLimit`，超出后淘汰最旧；`Snapshot` 覆盖上述全部状态，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：

- 并发与原子性：`Inflate`、`Deflate`、`Ack`、`Watchdog` 与快照会并发发生，全部串行化；代际号推进与待确认量扣减必须在同一临界区完成。
- 快照与恢复：恢复后目标、可用量、待确认量、已回收量、代际与历史都要在，迟到的旧代际确认仍按过期忽略；恢复失败保持原状态。
- 配额上限：总量与保留量是硬边界，确认历史按 `HistoryLimit` 封顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定页数写死结果。并发确认与重启恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-sys-virt-04`，包名 `task`，实现文件 `balloon_memory_governor.go`。在包目录执行：

```bash
go test ./...
```
