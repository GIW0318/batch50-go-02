大促前的容量评审会上，搜索集群的水位曲线一直很平，评审结论却是再加三成机器，另一套巡检脚本给出的却是维持现状；同一个池子在同一时刻被采集了两遍，斜率被算成了两倍，扩容建议单还被人反复确认了四次，最后谁也说不清到底该信哪一份，财务按旧水位批的预算第二天就被打回。请在模块 `gsb/batch50-go-infra-sre-04` 的 `capacity_headroom_planner.go` 中完善 `CapacityHeadroomPlanner`，包名 `task`，测试经 `gsb/batch50-go-infra-sre-04` 导入，把水位外推、余量判定与扩容建议收成一套可复核的实现。

关键签名：

```go
NewCapacityHeadroomPlanner(limits Limits) *CapacityHeadroomPlanner
Observe(pool string, used, cap int64, at int64) error
Trend(pool string, at int64) (Trend, error)
Headroom(pool string, at int64) (Headroom, error)
Recommend(pool string, at int64) (Plan, error)
SetPolicy(policy Policy) error
Project(pool string, at int64) (int64, error)
Ack(pool, planID string) error
Stats() Stats
SetNow(at int64) error
Pools() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Observe` 拒绝空白池名、非正容量、负水位与负时间戳，分别返回 `ErrBlankPool`、`ErrInvalidCapacity`、`ErrInvalidUsage` 与 `ErrInvalidSample`；池数超限返回 `ErrPoolLimit`。
2. 每个池的样本保留条数是硬上限，超出后淘汰最旧样本；`Stats` 报告池数、样本总数与建议数。
3. `Trend` 按最近窗口做线性拟合，给出每秒增长斜率与参与样本数；未知池返回 `ErrPoolNotFound`。
4. 样本不足 `MinSamples` 时斜率按零处理并标记需要补采样，不外推成大幅增长；水位回落后斜率同样按零处理，不产生负增长。
5. `Project` 以最近一次水位为基准，按斜率乘时间差外推，结果不小于零；未知池返回 `ErrPoolNotFound`。
6. `Headroom` 给出当前水位、容量与所需余量；余量要同时满足 N+1 故障域与目标提前量，两者取更严格的一个，不能把两段相加。
7. `Recommend` 生成带计划号、增量和有效期的扩容建议，同一池在有效期内重复请求返回同一个计划号；计划数超限返回 `ErrPlanLimit`。
8. `SetPolicy` 拒绝窗口或有效期非正、最少样本小于 1、N+1 份数小于 2、提前量为负与斜率上限非正，统一返回 `ErrInvalidPolicy`，被拒绝的策略不得覆盖原有配置。
9. `Ack` 按计划号幂等确认，重复确认仍返回成功；计划不存在返回 `ErrPlanNotFound`，已过期返回 `ErrPlanExpired`。
10. 同一池同一时刻的重复观测按幂等覆盖，不重复计入斜率，也不额外占用样本条数。
11. `Snapshot` 覆盖策略、池样本、建议与确认状态，`Restore` 整份替换；损坏或空数据返回 `ErrBadSnapshot`，且不破坏当前表。

硬约束：

- 并发与原子性：`Observe`、`Trend`、`Recommend` 与 `Snapshot` 会并发发生，读方只能看到完整的旧样本集或完整的新样本集；上限校验与写入在同一个临界区完成，超限不能留下半个池或半条样本。
- 快照与恢复：快照必须能完整重建斜率、建议与确认状态，恢复全成或全不成，坏数据不得污染现有表。
- 容量上限：池数、样本保留条数与建议数都是硬顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定水位写死结果。并发观测与重启恢复请自行构造场景核验，只做本地实现。
