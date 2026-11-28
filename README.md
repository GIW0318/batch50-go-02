对局内踢人功能上线后，客服收到两类完全相反的工单：一类说投票明明过半却被判失败，另一类说四名玩家投了赞成，系统却按三票分母算成未过半；还有玩家举报，上一局被投出去的目标在冷却期内又被重复发起，投票面板直接卡死。相关实现落在 `gsb/batch50-go-game-dev-05` 的 `vote_kick_arbiter.go`，类型 `VoteKickArbiter`，包名 `task`，测试以同一模块路径导入。

关键签名：

```go
NewVoteKickArbiter(cfg VoteConfig) *VoteKickArbiter
SetNow(now time.Time)
JoinMatch(matchID, playerID string) error
LeaveMatch(matchID, playerID string) error
Online(matchID string) []string
OpenVote(matchID, targetID, initiatorID string, at time.Time) (Vote, error)
Cast(voteID, voterID string, choice Choice) error
Close(voteID string) (Outcome, error)
Cancel(voteID string) error
Status(voteID string) (Vote, error)
Cooldown(matchID, targetID string, at time.Time) (time.Duration, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 对局或玩家标识为空白返回错误；同一玩家重复加入同一对局返回已在局错误，离局玩家再离局返回不在局错误；每对局在线人数受上限约束。
2. OpenVote 要求目标与发起者都在局、二者不同；同一目标处于冷却期返回冷却错误；每对局同时开启的投票数受上限约束，超限返回投票数上限错误。
3. Cast 只接受在局玩家，目标本人不能投票，非法选项返回错误；同一玩家重复投票覆盖旧选择，只保留一票，不重复计数。
4. 被投票目标的队友选择回避或弃权时仍计入有效票数分母，弃权不计入赞成。
5. 赞成票加反对票加弃权票达到法定人数，且赞成票严格多于反对票才通过，平票按不通过；未达法定人数按法定人数不足失败，原因字段用 tie 表示平票、用 quorum 表示法定人数不足。
6. 投票从开启时刻起算超时，超时后关闭一律按不通过处理，即使票数已经过半，原因字段用 timeout。
7. 投票发起者中途离局后投票继续，已投票数保持不变。
8. Cancel 只对开启中的投票生效，取消后状态为已取消，再关闭返回已关闭错误。
9. 冷却期从投票关闭时刻起算，取消的投票不产生冷却；Cooldown 按传入时刻返回剩余时长，已过冷却返回零。
10. Status 返回投票状态、目标、发起者、开启时刻与三类票数，对不存在的投票返回未知错误；Online 按玩家标识升序返回在线成员，未知对局返回空列表。
11. Snapshot 覆盖对局成员、投票、选票、冷却锚点与一致性时钟；Restore 整份替换，损坏数据返回快照错误。

并发与恢复约束：同一投票的并发 Cast 必须串行累加，最终票数与实际选票一一对应，不能出现计数丢失或重复；OpenVote 与 Close 并发时只能有一个终态。快照恢复全成或全不成。每对局在线人数、同时开启投票数、投票总数都有硬顶，超出按错误返回。

验收时在包目录执行 `go test ./...`，现有测试全部通过；不得修改测试、跳过用例或按固定玩家写死结果。并发投票与重启恢复请自行构造场景核验，只做本地实现。
