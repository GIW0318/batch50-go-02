赛季首周的对局结算被玩家集中投诉：一支平均分明显更高的队伍赢下比赛，队长加了三十多分，两名队员却只加了三分；同一场对局因为网关重试被提交两次，另一名玩家的分数被扣了两遍；客服尝试回滚时，后面已经结算的几场分数也被一起改掉。相关实现落在 `gsb/batch50-go-game-dev-04` 的 `rating_update_ledger.go`，类型 `RatingUpdateLedger`，包名 `task`，测试以同一模块路径导入。

关键签名：

```go
NewRatingUpdateLedger(cfg RatingConfig) *RatingUpdateLedger
Register(playerID string, rating float64) error
Preview(matchID string, teams [][]string, winner int) ([]Delta, error)
Submit(matchID string, teams [][]string, winner int) ([]Delta, error)
Rating(playerID string) float64
Provisional(playerID string) bool
SetKFactor(stage string, k float64) error
Rollback(matchID string) error
Matches(playerID string) int
History(matchID string) ([]Delta, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. Register 拒绝空白玩家标识、超出配置上下限的分数与重复注册；玩家总数受配置上限约束，超限返回上限错误，失败注册不得占据名额。
2. Preview 与 Submit 都要求对局标识非空、队伍数在 2 到上限之间、每队人数在 1 到上限之间，且所有玩家都已注册，否则返回对应错误。
3. winner 传 -1 表示平局，其他负值或超出队伍下标返回获胜方错误；平局双方按半分期望结算，增量绝对值相等、符号相反。
4. 队伍按平均分计算期望胜率，个人增量在队内按与队伍平均分的偏差分配；返回的增量列表按队伍顺序、队内玩家顺序排列；Preview 只计算不落库，不改变分数、定级场次与对局记录。
5. Submit 应用增量并记录该场，重复提交同一对局按幂等返回首次结果，不能二次加减分；同一对局并发提交也只能生效一次。
6. 新玩家处于定级期，Provisional 返回 true 并使用较大的定级 K；定级场次打满后的第一场使用过渡 K，不直接切到正式 K。
7. SetKFactor 只接受定级、过渡、正式三个阶段，未知阶段返回错误，K 值非正返回错误。
8. 结算后的分数必须落在配置上下限内，越界按边界截断，Delta 的 After 与 Change 按截断后的实际结果给出。
9. Rollback 只撤销该场增量，不重算后续已结算场次的分数；对局不存在返回未知错误，已回滚的对局再次回滚返回已回滚错误。
10. Matches 返回玩家已结算场次，History 返回该场增量与是否存在；Rating 对未注册玩家返回零。
11. Snapshot 覆盖玩家分数、定级场次、已结算对局、回滚标记与阶段 K 值；Restore 整份替换，损坏数据返回快照错误。

并发与恢复约束：同一对局的并发提交必须串行判定，只允许一个调用真正应用增量，其余拿到首次结果；分数读写不能看到半场结算。快照恢复全成或全不成。玩家数、队伍数、每队人数、K 值与分数上下限都有硬顶，超出按错误返回而不是静默截断。

验收时在包目录执行 `go test ./...`，现有测试全部通过；不得修改测试、跳过用例或按固定分数写死结果。并发提交与重启恢复请自行构造场景核验，只做本地实现。
