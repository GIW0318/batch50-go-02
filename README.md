新赛季首日，玩家客服队列被打爆：同一场掉线补偿被同一名玩家连提三次，三张工单分别落在不同客服手里；一张已经解决的工单被重复打开后等级没有变化，时限却从零开始重新计时；负责合并的客服还发现，重复单并进主单后，主单的影响玩家数没有增加，被并入的单子却还能继续派单。请在模块 `gsb/batch50-go-game-other-03` 的 `support_ticket_triage.go` 中把 `SupportTicketTriage` 的受理、合并与队列再平衡理顺，包名 `task`，测试经 `gsb/batch50-go-game-other-03` 导入。

关键签名：

```go
NewSupportTicketTriage(cfg TriageConfig) *SupportTicketTriage
Submit(t Ticket) (ID, error)
Merge(primary, duplicate ID) error
Assign(id ID, queue string) error
Escalate(id ID, reason string) error
Resolve(id ID, note string) (Ticket, error)
Reopen(id ID, reason string) error
QueueStats(queue string) Stats
SetSLA(level Level, d time.Duration) error
Lookup(id ID) (Ticket, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. `Submit` 拒绝空白玩家、空白对局、空白类别和空白指纹，统一返回 `ErrInvalidTicket`；被拒请求不占用队列名额，也不生成工单号。
2. 等级由故障类别映射与赛季付费兜底取较高者；未配置的类别按普通级处理，付费玩家的下限由配置给出。
3. 时限从首次受理时刻起算，截止时刻等于受理时刻加该等级时限；`SetSLA` 遇到非正时长返回 `ErrInvalidSLA`，等级越界返回 `ErrInvalidLevel`。
4. 同一玩家同一对局的同一指纹在合并窗口内只保留一张主单，重复提交返回主单号；超出窗口后按新单受理。
5. 队列容量满时新单进入溢出队列并标记为溢出状态；已分派工单不因容量变化被回收，只调整未分派部分。
6. `Assign` 只接受未分派、未合并、未解决的工单；合并单返回 `ErrTicketMerged`，已解决返回 `ErrAlreadyResolved`，队列名为空白返回 `ErrInvalidQueue`。
7. `Merge` 要求两张工单都存在且互不相同，自身合并返回 `ErrSelfMerge`，缺少任一方返回 `ErrTicketNotFound`；重复单状态改为合并并记录主单号。
8. 升级只提高等级并追加该等级的时限，已消耗的时限不清零；到达最高等级再升级返回 `ErrMaxLevel`，原因为空白返回 `ErrInvalidReason`。
9. 解决按工单号幂等，重复解决返回同一张已解决工单，不覆盖首次备注；首次解决时备注为空白返回 `ErrInvalidNote`。
10. 重开只对已解决工单生效，未解决返回 `ErrNotResolved`；重开次数达到上限返回 `ErrReopenLimit`，原因为空白返回 `ErrInvalidReason`。
11. 重复单并入主单时影响玩家数只在主单上累加，解决状态以主单为准，被并入的单子不再单独流转。
12. `QueueStats` 按队列统计总数、未分派、已分派、合并、已解决与溢出数量，未知队列返回零值；`Snapshot` 与 `Restore` 覆盖工单、合并关系、重开次数与各队列计数，损坏载荷返回 `ErrBadSnapshot` 且不破坏现有数据。

硬约束：同一工单的受理、合并、派单、解决与重开共用同一临界区，重复解决与重复重开只能生效一次；队列容量、重开次数、合并窗口与单队列工单数都是硬上限，溢出只进溢出队列，不能挤掉已有工单。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；合并与溢出场景请自行构造核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
