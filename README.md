上个月机房网络抖动过两次，每次大约四十分钟，恢复后对账任务一口气补跑了三百多次，下游账单表被重复写入，财务同事只好手工回滚。同一周还出现过两个实例同时跑同一份对账，以及一次本该在凌晨三点启动的任务拖到早上七点还在等：调度器按发现时刻重新计算启动截止，晚发现反而给了更宽的时间。另有一处对不上，cron 表达式里同时限定了日和星期，运维理解成两个条件都要满足，实际业务要求任一条满足即触发，导致部分周末任务整月没跑。相关裁决要落在 `gsb/batch50-go-infra-cloud-05` 的 `cron_schedule_arbiter.go`，类型 `CronScheduleArbiter`，包名 `task`。

入口如下，签名与包内一致：

```go
NewCronScheduleArbiter(limits Limits) *CronScheduleArbiter
SetClock(now time.Time)
SetSchedule(expr string) error
Next(after time.Time) (time.Time, error)
Due(now time.Time) ([]time.Time, error)
Missed(from, to time.Time, max int) []time.Time
Concurrency(policy string) error
Start(jobID string, at time.Time) error
Finish(jobID string, at time.Time) error
SetDeadline(d time.Duration) error
State() (State, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 调度表达式固定五段，依次是分、时、日、月、星期，每段只接受通配、区间、列表与步长写法；段数不对、取值越界或步长为零报 `ErrInvalidExpression`，畸形表达式不得留下半份解析结果。
2. 未设置表达式时 `Next` 与 `Due` 都报 `ErrScheduleNotSet`，不能按通配处理；重复设置表达式以最后一次为准，并重置已推进的到期基线。
3. `Next` 返回严格晚于给定时刻的下一个触发点，按分钟粒度计算，跨小时、跨月都要进位正确，不能返回等于入参的时刻。
4. `Due` 返回自上次推进基线之后到给定时刻为止的触发点，按时间升序排列；返回后基线推进到该时刻，同一时刻重复调用不会重复给出已经交出的触发点。
5. 日字段与星期字段同时受限时取并集，任一条满足即触发，不得按交集处理把两端都卡死。
6. `Missed` 在给定闭区间内按表达式枚举遗漏的触发点，条数受入参上限约束；错过条数超过补齐上限时只记录一次跳过，不把剩余条数逐条标记，避免把一次抖动放大成几百条补跑。
7. 并发策略只接受 `allow`、`forbid`、`replace`，其他取值包括空串报 `ErrInvalidPolicy`；`forbid` 时已有任务在跑则新触发直接跳过并报 `ErrTriggerSkipped`，`replace` 时先终止在跑的任务再启动新的，`allow` 时允许并存。
8. 同一任务标识在运行期间不得重复启动，重复启动报 `ErrJobRunning`；任务标识为空白时启动与结束都报 `ErrBlankJob`。
9. `Finish` 只能结束正在运行的任务，未知或已结束的任务报 `ErrJobUnknown`；结束要同步减少运行数并累加完成数，供 `State` 查询。
10. 启动截止只接受非负且不超过配置上限的时长，越界报 `ErrInvalidDeadline`；截止从计划触发时刻起算，调度器晚发现不延长截止，超时触发按跳过处理。
11. `State` 要给出当前表达式、并发策略、运行数、跳过数、被替换数、完成数、上次推进基线与截止时长，读取时不得看到写了一半的计数。
12. 任务启动、结束与状态查询并发时必须原子可见；`Snapshot` 覆盖表达式、策略、运行任务与各类计数，`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：运行数、跳过数与完成数的增减必须在同一临界区完成，并发启动不得出现同一任务两个实例；补齐条数、截止时长与区间跨度都是硬边界，超线即拒绝而不是截断；快照恢复后运行任务与推进基线要继续有效，不能把所有任务当成未启动。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定表达式写死结果。并发启动与恢复请自行构造场景核验，只做本地实现。
