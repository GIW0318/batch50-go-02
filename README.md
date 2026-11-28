月初稳定性复盘会上，搜索服务的错误预算被翻了个底朝天：告警当晚短窗口烧得很凶，长窗口其实一直贴着目标线，值班同学却照短窗口把发布冻结了两天；解冻之后账面上的已消耗预算又回到了零，这个季度还能不能做变更谁也说不清；采集侧还在同一秒重放了两条采样，预算被多扣了一次。请在模块 `gsb/batch50-go-infra-sre-01` 的 `slo_burn_ledger.go` 中完善 `SloBurnLedger`，包名 `task`，测试经 `gsb/batch50-go-infra-sre-01` 导入，把多窗口燃烧率、错误预算台账与冻结解冻收成一套能对账的实现。

关键签名：

```go
NewSloBurnLedger(limits Limits) *SloBurnLedger
DefineSLO(name string, target float64) error
SetWindows(name string, ws []Window) error
Observe(name string, good, total int64, at int64) error
Burn(name string, at int64) ([]Rate, error)
State(name string, at int64) (State, error)
Freeze(name string, reason string) error
Unfreeze(name string) error
Budget(name string, at int64) (Budget, error)
Observations(name string) ([]Observation, error)
SLONames() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `DefineSLO` 拒绝空白名称与不在开区间内的目标值，分别返回 `ErrBlankSLO` 与 `ErrInvalidTarget`；同名重复定义返回 `ErrSLOExists`，既有目标值与窗口不变。
2. SLO 数量与单 SLO 窗口数量是硬上限，超限返回 `ErrSLOLimit` 与 `ErrWindowLimit`，整次请求作废，不能只收下一部分。
3. `SetWindows` 拒绝空列表、非正秒数、非正阈值与重名窗口，统一返回 `ErrInvalidWindows`；未知 SLO 返回 `ErrSLONotFound`。
4. `Observe` 拒绝失败数大于总数、负数计数与负数时间戳，返回 `ErrInvalidCounts`；未知 SLO 返回 `ErrSLONotFound`。
5. `Burn` 按窗口统计 `[at-Seconds, at)` 内的累计总数与失败数，燃烧率等于失败占比除以 `1-目标值`，输出顺序与窗口配置顺序一致。
6. 长窗口与短窗口同时超过各自阈值才判定燃烧并自动冻结，冻结原因记为 `burn_rate`；短窗口单独超限只留下观察记录，不改冻结状态。
7. `Freeze` 要求非空原因，空原因返回 `ErrBlankReason`；重复冻结只更新原因并递增冻结序号，序号从 1 开始。
8. `State` 报告是否冻结、原因、冻结序号与连续达标窗口数；未冻结时原因为空，序号保持上次的值。
9. `Unfreeze` 立即解除冻结，但不清零已消耗预算；未知 SLO 返回 `ErrSLONotFound`。
10. `Budget` 中允许额度等于总数乘以 `1-目标值`，已消耗等于失败数除以允许额度，剩余等于允许额度减失败数；允许额度为零时已消耗按零处理。
11. 同一时间点的重复观测按幂等只计一次；冻结后的自动解冻要求连续若干窗口低于阈值，中间任一窗口超限即重新计数。
12. `Snapshot` 覆盖 SLO、窗口、观测、冻结状态与序号，`Restore` 整份替换；损坏或空数据返回 `ErrBadSnapshot`，且不破坏当前账本。

硬约束：

- 并发与原子性：`Observe`、`State`、`Freeze` 与 `Snapshot` 会并发发生，读方只能看到完整的旧账或完整的新账；上限校验与写入在同一个临界区完成，超限不能留下半个窗口或半个 SLO。
- 快照与恢复：快照必须能完整描述观测与冻结序号，恢复全成或全不成，坏数据不得污染现有账本。
- 容量上限：观测保留条数是硬顶，超出后淘汰最旧样本，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定时间戳写死结果。并发冻结与重启恢复请自行构造场景核验，只做本地实现。
