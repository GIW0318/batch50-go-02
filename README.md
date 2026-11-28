赛季结算前夜，反作弊值班同学发现一名冲刺榜玩家的位移样本里存在明显超速，违规积分却始终为零；另一名玩家在两次上报间隔超过回滚窗口时被逐段判定超速，申诉称只是客户端卡顿；还有玩家在爬梯状态下被按地面垂直上限记分。请在模块 `gsb/batch50-go-game-dev2-03` 的 `movement_integrity_auditor.go` 中完善 `MovementIntegrityAuditor`（包名 `task`），把位移样本的记分、衰减、隔离与窗口查询收成一套可复现的审计逻辑。

关键签名：

```go
NewMovementIntegrityAuditor(cfg AuditConfig) *MovementIntegrityAuditor
SetNow(now time.Time)
Ingest(sample Sample) error
Score(player string) int
State(player string) (PlayerState, bool)
Violations(player string) []Violation
Window(player string, from, to time.Time) []Sample
Isolate(player string) error
Release(player string) error
Decay(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 玩家标识空白、样本序号非正、上报时间为零的样本一律拒绝并返回 `ErrInvalidSample`，不得写入样本窗口。
2. 相邻样本按时间差计算水平速度，超过角色上限按超速记分，恰好等于上限不记分；垂直速度单独按上限判定。
3. 无碰撞支撑的滞空样本按更高分值记分；穿越封锁格的样本按封锁格分值记分，两类都与超速分开累计。
4. 违规积分按玩家累计，违规明细按样本序号升序返回，每条带代码、分值与发生时间。
5. 样本间隔超过回滚窗口时不做逐段速度判定，只按端点水平距离与时间差做粗校验。
6. 重复序号的样本不重复记分；乱序到达的样本按时间重排后再判定。
7. 垂直位移在爬梯或载具状态下按放宽上限判定，状态来源缺失时按默认上限。
8. 每玩家样本窗口有上限，超出后丢弃最旧样本；窗口查询按闭区间过滤并按时间、序号排序。
9. 积分按时间衰减，自该玩家首个样本起每满一个衰减间隔扣固定分值，最低为零，返回本次实际扣除的总分。
10. 积分达到阈值才能隔离，低于阈值返回 `ErrBelowThreshold`，重复隔离返回 `ErrAlreadyIsolated`；隔离名单有上限，超出返回 `ErrIsolateLimit`。
11. 隔离期间继续接收样本但冻结积分，上榜资格同时冻结；解除隔离清空积分并恢复资格，未隔离时解除返回 `ErrNotIsolated`。
12. 快照覆盖样本窗口、积分、违规明细、隔离状态与衰减进度；恢复整份替换，损坏快照返回 `ErrBadSnapshot` 且当前状态不变。

并发与原子约束：同一玩家的样本写入、记分与隔离判定必须串行化，阈值比较与状态变更在同一临界区完成；快照恢复全成或全不成。容量约束覆盖每玩家样本窗口与隔离名单，不能靠无限追加绕过上限。

验收时在包目录执行 `go test ./...`，现有用例应全部通过；不得修改用例、跳过或按固定输入写死结果。并发、衰减与恢复场景请自行构造核验，只做本地实现。
