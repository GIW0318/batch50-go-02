月底结算高峰，一台数据库主机的卷开始出现间歇性超时。存储侧明明只有一条链路抖动，主机上的多路径软件却把整组路径标成故障，写入全部压到备用组；链路恢复后没有回切，新 IO 一直在跨组绕行，时延翻倍。更糟的是抖动期间旧组路径上的完成消息迟到，已经被切走的 IO 又被改了一次状态，重投次数也失去上限，同一笔 IO 在两台阵列上各写了一遍。请在模块 `gsb/batch50-go-sys-virt-05` 的 `multipath_failover_arbiter.go` 中完善 `MultipathFailoverArbiter`，包名 `task`，测试经 `gsb/batch50-go-sys-virt-05` 导入，把路径选路、在途重投与回切延迟收成一套可核对的流程。

关键签名：

```go
NewMultipathFailoverArbiter(policy Policy) *MultipathFailoverArbiter
SetNow(now time.Time) error
AddPath(id, group string, priority int) error
Submit(ioID string, lba, length int64) (Path, error)
Complete(ioID string, ok bool) error
Fail(path string, reason string) error
Reinstate(path string) error
Probe(path string, at time.Time) error
Failover(now time.Time) (Path, error)
InFlight() []IO
SetPolicy(p Policy) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddPath` 要求路径标识与组名非空、优先级非负，重复标识返回 `ErrPathExists`，路径总数超过 `MaxPaths` 返回 `ErrPathLimit`，被拒绝的路径不得占用名额。
2. 组的优先级取组内最高路径优先级，同优先级按组名升序；组内按优先级从高到低、同优先级按路径标识升序选路，其余路径保持待用状态。
3. `Submit` 要求标识非空、起始扇区非负、长度为正，否则返回 `ErrBadIO`；同一标识仍在途时重复提交返回 `ErrDuplicateIO`，在途数达到 `MaxInFlight` 返回 `ErrInFlightLimit`。
4. 没有健康路径时 `Submit` 返回 `ErrNoPath`；普通 IO 只在当前组内按优先级选路，已故障与仅用于探测的路径都不参与普通 IO 选路。
5. `Complete` 对未知标识返回 `ErrUnknownIO`，对已完成的标识返回 `ErrIOCompleted`；成功完成从在途表移除并计入完成数。
6. 失败完成要重投到同组另一条健康路径并累加重投次数与尝试次数；尝试次数超过 `MaxRetries` 时返回 `ErrRetryExhausted` 并把该 IO 记为失败，不再触发新的组切换。
7. `Fail` 把路径置为故障，重复标记按幂等成功；组内路径全部故障时按组优先级切到备用组并累计切换次数；未知路径返回 `ErrUnknownPath`。切换后原组路径上迟到的完成按失效忽略，不改变 IO 状态。
8. `Reinstate` 只接受已故障路径，健康路径返回 `ErrPathHealthy`，未知路径返回 `ErrUnknownPath`；恢复中的路径处于探测态，回切延迟内只接收探测 IO，不接收普通 IO。
9. `Probe` 只对探测态路径成功，其余状态返回 `ErrNotProbing`；探测成功的路径在 `Failover` 时刻参与回切评估。
10. `Failover` 按当前健康路径重新选出最优路径，已过 `FailbackDelay` 的探测路径可回归；没有任何健康路径返回 `ErrNoPath`，选路结果与 `Stats` 的活动组、活动路径一致。
11. `InFlight` 按 IO 标识升序返回在途与待重投项；`Stats` 报告路径数、在途数、完成数、失败数、重投数、切换数与活动组路径；`SetPolicy` 校验在途上限、重投上限、回切延迟与路径上限，非法返回 `ErrBadPolicy`；`Snapshot` 覆盖路径、在途表与计数，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：

- 并发与原子性：`Submit`、`Complete`、`Fail`、`Reinstate`、`Failover` 会并发发生，全部串行化；在途数校验与写入在同一临界区，选路结果不得出现同一 IO 被两条路径同时持有。
- 快照与恢复：恢复后路径状态、活动组、在途表与计数都要在，重启后迟到完成仍按失效处理；恢复失败保持原状态。
- 上限：路径数、在途数与重投次数都是硬顶，超限与耗尽一律返回确定错误码，不能无限重试或覆盖未完成项。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定路径标识写死结果。并发重投与重启恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-sys-virt-05`，包名 `task`，实现文件 `multipath_failover_arbiter.go`。在包目录执行：

```bash
go test ./...
```
