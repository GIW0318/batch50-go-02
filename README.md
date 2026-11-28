周末排位赛出现一波暂停相关申诉：同一方在载入界面连点两次暂停，裁判端出现两个待确认票据；对方还没确认时申请方掉线，暂停次数却被扣掉；暂停结束后的恢复倒计时里，另一方能再次提交申请，导致逻辑帧反复冻结。请在模块 `gsb/batch50-go-game-dev2-05` 的 `match_pause_arbiter.go` 中完善 `MatchPauseArbiter`（包名 `task`），把暂停申请、对方确认、恢复倒计时与预算收回一套可复现的仲裁逻辑。

关键签名：

```go
NewMatchPauseArbiter(cfg PauseConfig) *MatchPauseArbiter
SetNow(now time.Time)
Open(match string, teams []string) error
Finish(match string) error
Request(match, team string, now time.Time) (Ticket, error)
Confirm(match, ticket string) error
Reject(match, ticket string, reason string) error
Resume(match string, now time.Time) error
Budget(match, team string) BudgetState
Pending(match string) []Ticket
State(match string) PauseState
Abandon(match, team string) error
Submit(match, team string, in Input) error
Inputs(match string) []Input
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 对局标识空白返回 `ErrInvalidMatch`；队伍少于两支、存在空白或重名返回 `ErrInvalidTeam`；重复开局的同一对局返回 `ErrMatchExists`。
2. 开局后状态为进行中；非本局队伍或空白队伍申请暂停返回 `ErrInvalidTeam`；未知对局返回 `ErrMatchNotFound`。
3. 只有进行中才能申请；申请生成带标识、队伍、申请时刻与超时时刻的票据，待确认票据有上限，超限返回 `ErrPendingLimit`。
4. 每方暂停次数与总时长预算独立计算；次数用尽返回 `ErrNoPausesLeft`，剩余预算不足一次完整暂停返回 `ErrBudgetExhausted`，失败申请不生成票据。
5. 对方确认后进入暂停：逻辑帧冻结、扣除一次暂停与一次暂停时长、记录暂停到期时刻；票据已超时返回 `ErrTicketExpired`，且不扣次数与预算。
6. 驳回必须带理由，理由空白返回 `ErrInvalidReason`；驳回只清票据，不扣次数与预算；票据不存在返回 `ErrTicketNotFound`。
7. 同一方在同一毫秒提交两次申请时只保留一个票据，另一个按重复拒绝。
8. 恢复必须等到暂停到期，提前恢复返回 `ErrPauseActive`；到期后第一次恢复进入倒计时，倒计时内再次恢复返回 `ErrCountdownActive`，倒计时结束后恢复才回到进行中。
9. 暂停期间到达的输入按恢复后的逻辑帧重排，不因冻结丢失；恢复倒计时结束前任何申请或提交都要被拒绝。
10. 对方确认前申请方掉线时票据作废且不扣暂停次数；掉线方可凭新的申请重新排队。
11. 快照覆盖对局、票据、暂停与恢复时刻、次数与预算、已接收输入；恢复整份替换，损坏快照返回 `ErrBadSnapshot` 且当前状态不变。

并发与原子约束：同一对局的申请、确认、驳回与恢复必须串行化，次数与预算检查同状态变更在一个临界区完成；快照恢复全成或全不成。容量约束覆盖每方暂停次数、总时长预算与待确认票据数，不能靠重复申请绕过。

验收时在包目录执行 `go test ./...`，现有用例应全部通过；不得修改用例、跳过或按固定输入写死结果。并发、超时与恢复场景请自行构造核验，只做本地实现。
