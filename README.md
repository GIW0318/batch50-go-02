点击流漏斗报表这周连续对不上：同一批埋点晚到之后，昨天的会话数从八万掉到六万，隔天又自己涨回来；运营侧有人重复上报同一个事件，报表把一次访问算成两次；负责切分的服务还因为活跃用户表只增不减，跑两天就被内存告警拖垮。落点在模块 `gsb/batch50-go-data-analysis2-03` 的 `clickstream_sessionizer.go`，类型名为 `ClickstreamSessionizer`，测试包名为 `task`，测试经 `gsb/batch50-go-data-analysis2-03` 导入实现，需要把按事件时间切会话、空闲封口与迟到事件合并这条链路补齐。

关键签名：

```go
NewClickstreamSessionizer(limits SessionLimits) *ClickstreamSessionizer
Ingest(ev Event) (Session, error)
IngestBatch(events []Event) (int, error)
SessionFor(userID string, at int64) (Session, bool)
Active(userID string) (Session, bool)
Closed(userID string) []Session
Sessions(userID string) []Session
Flush(userID string) (Session, error)
SetNow(now int64)
SweepIdle() int
Evictions() int
Duplicate() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 四项限额必须为正，否则报 `ErrInvalidLimits`；空事件编号报 `ErrEmptyEvent`，空用户报 `ErrEmptyUser`，事件时间为负报 `ErrInvalidTimestamp`。
2. 事件标识全局去重：重复到达报 `ErrDuplicateEvent` 并计入 `Duplicate`，不得改变会话计数；重复事件即使载荷不同也保留首次到达的载荷，不触发会话重算。
3. 会话标识由用户与起始时间拼成 `用户@起始毫秒`，同一会话内继续扩展时标识不得变化。
4. 事件时间与当前会话末端的间隔小于等于 `IdleGapMs` 时并入，`End` 取该会话内最大事件时间，`Count` 累加。
5. 间隔大于 `IdleGapMs` 时封口并开新会话；会话达到 `MaxDurationMs` 后即使空闲间隔未到也要强制封口。
6. 迟到事件按事件时间重新归位；落在两个已封会话之间且能接上空闲间隔时合并成一个会话，标识取较早起点，`Count` 求和。
7. 迟到事件正好落在两个已封会话空闲间隔中点时，按事件时间归属，不看到达顺序与写入先后。
8. `Sessions` 按起点升序给出全部会话，`Active` 只给最后一个未封口会话，`Closed` 给出其余会话。
9. `Flush` 关闭当前活跃会话并返回，没有活跃会话报 `ErrNoActiveSession`；封口后新事件必须开新会话，不能接回已封口的那一段。
10. 活跃会话所属用户数超过 `MaxActiveUsers` 时，淘汰末次事件最早的用户并计入 `Evictions`；`SetNow` 配合 `SweepIdle` 把空闲超过间隔的活跃会话封口，返回封口数量。
11. 每用户已封口会话数受 `MaxClosedPerUser` 限制，超出只保留起点最近的若干条。
12. `Snapshot` 覆盖事件、已封会话、去重集合与计数，`Restore` 整份替换；损坏快照报 `ErrBadSnapshot`，恢复后已封会话不得重复输出，重复事件仍按重复拒绝。

硬约束：归并与封口只看事件时间，同一批事件无论到达顺序如何，最终会话划分与输出顺序必须一致；去重集合与各项计数要么一起更新，要么一起保持不动；活跃用户数与已封会话数是硬顶，不能靠追加再清理绕过。快照恢复后去重集合与封口状态必须完整，不能把已封会话再吐一遍。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。乱序到达与重启恢复请自行构造场景核验，只做本地实现。
