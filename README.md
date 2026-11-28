晚高峰，订单服务的一次下单请求牵出六层调用：上游已经超时返回，下游仍在重试；每跳都从父节点复制剩余时间却没扣掉预留，末跳拿到负预算后立刻失败；客户端取消只终止了当前跳，兄弟调用和后代任务继续跑；服务重启后，未完成的跨度被当成还活着，监控里出现跑不完的请求。请在模块 `gsb/batch50-go-app-server-05` 的 `deadline_budget_relay.go` 中完善 `DeadlineBudgetRelay`，包名 `task`，把截止时间传播、每跳预留与取消级联收成一套可恢复的规则。

关键签名：

```go
NewDeadlineBudgetRelay(cfg RelayConfig) *DeadlineBudgetRelay
Start(parent Context, budget time.Duration) (Span, error)
Child(parent Span, reserve time.Duration) (Span, error)
Remaining(s Span, at time.Time) (time.Duration, error)
Reserve(s Span, d time.Duration) error
Cancel(s Span, reason string) error
Finish(s Span, outcome string) error
Expired(s Span, at time.Time) bool
Span(id string) (Span, bool)
Children(s Span) []Span
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Start` 的请求标识为空白返回 `ErrBadContext`；预算为零、为负或超过配置上限返回 `ErrBadBudget`，失败不得留下任何跨度。
2. 根跨度截止时间取注入时钟加预算，父上下文自带截止时间时取两者较早者；跨度要带标识、深度、active 状态、预算与预留额度，标识在整棵树内唯一。
3. `Child` 的截止时间取父剩余减去预留；预留非正返回 `ErrBadDuration`，超过父剩余返回 `ErrReserveExceeds`，失败不留下子节点。
4. 预留额度只在派生时扣减一次，子跨度自身再派生时以它的截止时间为基准，不重复扣除父跨度已经让出的预留。
5. `Remaining` 返回截止时间减当前时刻，最低截断为零；以注入时钟的单调读数为准，墙钟回拨不得延长剩余时间，后续正常推进仍按原截止时间收缩。
6. `Expired` 从到期时刻起为真，取消状态不改变按截止时间计算的结论；到期后剩余额度为零。
7. `Reserve` 在跨度上累计已预留额度，累计值超过剩余返回 `ErrReserveExceeds` 且不落账，重复预留按累计值判断。
8. `Cancel` 级联到全部后代并统一记录原因；同一跨度重复取消同一原因按幂等返回，取消计数不重复累加。
9. `Finish` 记录成功或失败结论；已完成的跨度再次完成返回 `ErrSpanFinished`；已完成的跨度收到取消只记录原因，不改变其成功或失败结论。
10. 每棵树的跨度总数、单跨度子数与取消原因长度都是硬顶，超限分别返回 `ErrLimitExceeded` 与 `ErrReasonTooLong`；原因超长的取消请求整条拒绝而不是截断保存，并发派生不得超卖名额。
11. `Snapshot` 覆盖跨度、预留与统计，`Restore` 整份替换；恢复后未完成的跨度按过期处理，但不向调用方补发取消通知。

并发与容量约束：派生、预留、取消与完成必须在同一临界区内判定状态和容量，跨度总数与单跨度子数都是硬顶；快照恢复必须全成或全不成，损坏快照返回 `ErrBadSnapshot` 且不破坏现有树。

验收口径：在包目录执行 `go test ./...`，15 条测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发派生、时钟回拨与重启恢复请自行构造场景核验，只做本地实现。