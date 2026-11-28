批处理集群升级后，一个分成八个索引的离线作业在控制台上一直是运行中：三个索引的容器各自成功了两次，作业却还差一个索引才收尾；另外两个索引的失败次数一直往上加，退避时间每次都是同一个值，重试风暴把整个队列拖慢；值班同学手动终止作业之后，晚到的完成事件又把作业结果改回了成功，告警里只有一行笼统的作业未完成，谁也说不清到底卡在哪个索引上。请在模块 `gsb/batch50-go-infra-cloud2-03` 的 `indexed_job_completion.go` 中完善 `IndexedJobCompletion`（包名 `task`，测试经 `gsb/batch50-go-infra-cloud2-03` 导入），把索引计数、逐索引退避与作业终态收成一套可核对的实现。

关键签名：

```go
NewIndexedJobCompletion(limits JobLimits) *IndexedJobCompletion
Start(index int) error
Complete(index int) error
Fail(index int, reason string) error
Status(index int) (IndexState, error)
JobStatus() JobState
Retry(index int) (int, error)
Backoff(index int) (int, error)
SetPolicy(policy FailPolicy) error
Terminate() error
Active() []int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 索引范围是 `[0, Indices-1]`，越界调用 `Start`、`Complete`、`Fail`、`Status` 一律返回 `ErrInvalidIndex`，不得为越界索引建账。
2. `Start` 记录该索引的一次启动，重复启动只累加启动次数；`Status` 返回启动、成功、失败、重试、退避与终态。
3. 单个索引的 `Succeeded` 达到 `SuccessThreshold` 才进入完成终态；未达阈值前 `Terminal` 为假，`JobStatus` 的完成数不得提前加一。
4. `Fail` 累加该索引的失败次数并记录原因，原因为空白返回 `ErrBlankReason` 且不计数。
5. 某索引成功之后又收到失败事件时，以首次成功为准，失败只作为噪声记录，不把该索引拖回未完成。
6. `Retry` 为该索引消耗一次重试额度并返回剩余额度，额度耗尽或索引已进入终态返回 `ErrNotRetryable`；退避按 `BackoffBase` 逐次倍增，未重试时退避等于 `BackoffBase`，`Backoff` 只读取当前值。
7. 退避与重试计数按索引各自独立，一个索引把额度用光不影响其它索引的重试空间。
8. `SetPolicy` 只接受 `PolicyRetry`、`PolicyIgnore`、`PolicyFailJob`，其余取值返回 `ErrInvalidPolicy`；策略为忽略时失败不终结作业，作业仍要等所有索引进入终态。
9. `Active` 按编号升序返回尚未进入终态的索引；全部索引进入终态后 `JobStatus().Finished` 为真，`Active` 为空。
10. `Terminate` 提前把作业置为已终止并落定结果，之后到达的完成或失败事件只把 `Late` 计数加一，不改变完成数与失败数。
11. `Snapshot` 覆盖每个索引的计数、退避、原因与作业汇总；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且保持当前状态。

顺序与容量约束：同一索引的完成、失败与重试要按到达顺序串行判定，不能让两个成功事件各算一次阈值；索引总数、成功阈值与重试额度都是硬边界，重试额度用尽后不得再放大退避。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定索引写死结果。并发完成与重启恢复请自行构造场景核验，只做本地实现。
