周五凌晨，堡垒机上线端口敲门后，运维反馈三类怪事：某台跳板在第一步就重复敲门，进度没有从头重来，反而跳到了下一层；一张已经过期的一次性票据，在窗口结束后被报成“已使用”，值班同学白排了半小时；还有源地址被锁定后失败次数仍在上涨，解锁后立刻又触发了锁定。请在模块 `gsb/batch50-go-safety-net-05` 的 `knock_sequence_verifier.go` 中完善 `KnockSequenceVerifier`（包名 `task`，测试经 `gsb/batch50-go-safety-net-05` 导入实现），把敲门序列、源地址锁定、一次性放行票据与源表回收收进同一份可恢复台账。

关键签名：

```go
NewKnockSequenceVerifier(cfg VerifierConfig) *KnockSequenceVerifier
RegisterPolicy(name string, ports []int, window time.Duration) error
Knock(source string, port int, at time.Time) (Progress, error)
Status(source string) (Progress, error)
IssueTicket(source string) (string, error)
ConsumeTicket(source, ticket string) error
Lock(source string) error
Sweep(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 策略名为空白返回 `ErrBlankPolicy`，端口列表为空返回 `ErrEmptySequence`；端口必须是 1 到 65535 的整数且同一策略内不得重复，否则返回 `ErrInvalidPort` 或 `ErrDuplicatePort`；端口数超过 `MaxPolicyPorts` 返回 `ErrPolicyPortsExceeded`。
2. 策略名重复返回 `ErrDuplicatePolicy`；两个策略的首个端口不得相同，冲突返回 `ErrFirstPortConflict`；登记时给出的窗口小于等于零时按 `DefaultWindow` 兜底。
3. 新源第一次敲门必须命中某个策略的首端口，未命中返回 `ErrNoPolicyMatch`；命中后源与策略绑定，`Progress` 给出策略名与已完成步数。
4. 已绑定源的下一次敲门必须是序列中的下一个端口，否则返回 `ErrOutOfOrder`，只累计忽略次数与失败次数，不推进步数；失败次数达到 `MaxFailures` 后该源进入锁定。
5. 每一步敲门必须在上一跳之后的窗口内到达，超时返回 `ErrWindowExpired` 且不推进；序列全部走完后 `Progress` 的 `Completed` 为 true。
6. 序列首端口被重复敲门时，进度重置回第一步，而不是继续推进到下一层。
7. 同源连续失败达到 `MaxFailures` 后自动锁定，锁定期间即使敲对端口也返回 `ErrSourceLocked` 且不推进；`Lock` 可手工锁定，未知源返回 `ErrSourceNotFound`。
8. 锁定期间失败计数冻结，到期解锁后从零重新计数，不沿用锁定前的累计值。
9. `IssueTicket` 只对已完成序列签发非空票据，未完成返回 `ErrIncompleteSequence`；票据与源地址绑定，消费时必须来自同一源，否则返回 `ErrTicketMismatch`。
10. 票据过期与已使用必须返回不同错误：过期返回 `ErrTicketExpired`，已使用返回 `ErrTicketUsed`，窗口结束后不得把已使用误报成过期；消费成功后该源回到未完成状态，需要重新敲门。
11. `Sweep` 回收超过 `IdleRetention` 没有活动的源与过期票据并返回回收源数；源表达到 `MaxSources` 时新源返回 `ErrSourceLimit`，回收后可以重新接纳。
12. 同一源的并发敲门必须串行判定，同一层只能放行一次，不能出现两人同时推进；`Snapshot` 覆盖策略、每源进度、票据、锁定状态与配置，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不破坏现有状态。

并发与容量约束：同一源的敲门、失败计数与锁定判定在一个临界区完成，序列步数不能跳格；策略端口数、源表容量与空闲保留时长都是硬上限，任何被拒请求都不得改动进度、票据或锁定状态。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果，并发与重启恢复请自行构造场景核验，只做本地实现。
