灰度发布切到第二波时，网关滚动重启暴露了排空逻辑的一堆问题：停机指令发出后仍有新请求被接进实例，进程被强杀时十几个请求没有回执；另一批实例明明已经排空，后台补偿任务却在停机过程中被重新拉起，重启后同一批任务跑了两遍；值班同学反复点停机按钮，阶段截止时间被重置，排空永远等不到头。落点是模块 `gsb/batch50-go-app-server2-05` 的 `graceful_drain_coordinator.go`，类型 `GracefulDrainCoordinator`，包名 `task`，测试经 `gsb/batch50-go-app-server2-05` 导入；要把接受开关、在途登记、分阶段排空与后台任务栅栏收成一个服务端协调器。

关键签名：

```go
NewGracefulDrainCoordinator(cfg DrainConfig) *GracefulDrainCoordinator
Register(requestID string, now time.Time) error
Complete(requestID string, now time.Time) error
BeginDrain(now time.Time) error
Advance(now time.Time) (DrainState, error)
State() DrainState
Phase() string
InFlight() int
Unfinished() []string
StartBackground(taskID string) error
FinishBackground(taskID string) error
PendingBackground() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Register` 对空白请求号返回 `ErrBlankRequest`，重复登记返回 `ErrDuplicateRequest`，在途数达到 `MaxInflight` 返回 `ErrInflightLimit`，被拒绝的请求不得计数。
2. `BeginDrain` 关闭接受开关，之后 `Register` 一律返回 `ErrDraining`，已登记的请求继续计入排空。
3. `BeginDrain` 重复调用必须幂等，开始时刻与两个阶段截止时间都不能被重置。
4. `Complete` 对未知请求返回 `ErrUnknownRequest`；完成后在途数减一，同一请求再次完成仍按未知处理。
5. 宽限期未到时 `Advance` 保持 `draining`，即使已在途请求不多也不得提前进入强制阶段。
6. 宽限期截止且仍有在途请求时转入 `forced`，按登记先后顺序记录未完成清单，清单里的请求号不得重复。
7. 强制期截止后转入 `stopped`，未完成清单保留，供停机后对账。
8. 后台任务单独设栅栏：接受阶段可以启动到 `MaxBackgroundTasks`，排空开始后 `StartBackground` 返回 `ErrBackgroundBlocked`，`FinishBackground` 对未知任务返回 `ErrUnknownTask`，已启动任务与在途请求分开计数。
9. 最后一次登记恰好发生在接受开关关闭的同一时刻时，按已接受请求纳入排空，不能出现已返回成功却不在在途集合里的请求。
10. 强制取消阶段已经完成的请求不重复计入未完成清单，清单只反映真正没有回执的请求。
11. 快照要能重建阶段、在途集合、未完成清单、后台任务与两个截止时刻；恢复时早于当前截止时间的阶段直接跳过而不是重新等待，损坏快照返回 `ErrBadSnapshot` 且不破坏现有状态。

硬约束有三类：一是并发与原子性，`Register`、`Complete`、`BeginDrain`、`Advance` 与快照操作共用同一临界区，登记与排空并发时不能漏记已接受请求，在途计数不能出现负数；二是阶段预算硬顶，宽限期与强制期都由 `DrainConfig` 给定，重复调用停机流程也不能延长或缩短；三是快照恢复，阶段、清单与计数必须整份落盘并原样重建，恢复后不得把已完成请求重新拉回在途集合。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发登记与排空、重复停机、重启恢复请自行构造场景核验，只做本地实现，交付源码与运行结果。
