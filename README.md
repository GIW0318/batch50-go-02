占点模式新赛季开局就出了事故：两支队伍同时踩上同一个控制点，计分板给两边都加了分，争夺结束后又被补发了一大截；另一处据点被同一队连续上报两次归属，连胜系数被清零，结算回放和线上分数完全对不上。相关实现落在 `gsb/batch50-go-game-dev-02` 的 `control_point_scorer.go`，类型 `ControlPointScorer`，包名 `task`，测试以同一模块路径导入。

关键签名：

```go
NewControlPointScorer(cfg ScoreConfig) *ControlPointScorer
AddPoint(id string, pos Vec2, radius float64) error
SetOwner(pointID, team string) error
Contest(pointID string, teams []string) error
Tick(dt float64) (ScoreDelta, error)
Score(team string) int
SuddenDeath(enable bool) error
Reset() error
Owner(pointID string) (string, bool)
Contested(pointID string) bool
Points() []string
Winner() (string, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 点位标识为空白或半径非正返回错误；重复点位返回已存在错误；点位数受配置上限约束，超限返回上限错误且不改动已有点位。
2. SetOwner 对未登记点位返回未知错误，队伍名为空白返回错误；首次设置归属按配置的占点分记一次事件分，归属换队同样记事件分。
3. 同一队对已拥有的点位重复上报归属按幂等处理，不重复记事件分，也不重置连胜计数。
4. Contest 至少需要两支不同队伍，少于两支或队伍名空白返回争夺错误；参赛队伍数超过上限返回上限错误。
5. 处于争夺态的点位在 Tick 中不产出基础分；争夺解除后从解除时刻重新计分，冻结期间的分数不补发。
6. Tick 按每秒基础分乘以持有的非争夺点位数再乘以 dt 累加，不足一分的余量留到下一帧，dt 非正返回错误；ScoreDelta 的 Deltas 给本帧各队增量，Totals 给累加后的总分，都只包含本帧有变化的队伍。
7. 分数达到目标分后 Winner 返回领先队伍与 true，此后 Tick 不再改变分数；分数上限由配置硬顶，任何累加或事件分都不得越过。
8. 领先队伍达到连胜门槛后，后续基础分按连胜系数放大，系数不超过配置上限。
9. 两支队伍并列第一时才允许开启突然死亡，未并列时 SuddenDeath(true) 返回未并列错误，关闭始终允许；突然死亡期间只有占点事件计分，持有多个点不再产生基础分。
10. Reset 清空点位、归属、争夺态、分数、连胜、突然死亡标记与获胜队伍，返回后 Score 全为零。
11. Score 对未记分队伍返回零；Owner 返回归属与是否存在；Contested 返回点位是否处于争夺。
12. Snapshot 覆盖点位、归属、争夺队伍、分数、余量、连胜与突然死亡标记；Restore 整份替换，损坏数据返回快照错误。

原子与恢复约束：同一帧内先结算全部点位再统一写分，读取 Score、Owner、Contested 的调用不能看到半帧结果；同一批输入按相同顺序 Tick 必须得到相同的分数变化，回放结果可逐帧复现；快照恢复全成或全不成。点位数量、每点争夺队伍数、单队分数都有硬顶，不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有测试全部通过；不得修改测试、跳过用例或按固定输入写死结果。重放一致性与重启恢复请自行构造场景核验，只做本地实现。
