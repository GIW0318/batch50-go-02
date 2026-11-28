周五下午的例行发布里，订单服务从 v41 换到 v42 后出现容量缺口：值班同学用脚本连续触发推进接口，同一步被重复扩了两次，集群里新旧两个版本的副本同时顶到上限，随后旧版本被一次性删到零，网关在四十秒里持续返回 503。复盘还发现，上一轮因探针抖动被判超时的发布，回滚时把新版本已就绪的副本整批清空，旧版本还没起来业务就断了。相关问题收口到 `gsb/batch50-go-infra-cloud-01` 的 `rolling_replica_budget.go`，类型 `RollingReplicaBudget`，包名 `task`。

入口如下，签名与包内一致：

```go
NewRollingReplicaBudget(spec Spec) *RollingReplicaBudget
SetClock(now time.Time)
SetSpec(spec Spec) error
Observe(rev string, ready, total int) error
Step() (Action, error)
Pause(reason string) error
Resume() error
Promote(rev string) error
Rollback(rev string) error
Status() Status
Deadline(now time.Time) error
Revisions() []Revision
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 目标修订不能为空白，期望副本必须为正；最大激增与最大不可用不能同时为零；稳定窗口、修订历史上限、单修订副本上限、步进速率和进度时限都必须为正。任一项不合格报 `ErrInvalidSpec`，且不得改动已生效的规格与历史。
2. 观测只接受非空修订名、非负且不超过总数的就绪数；超过单修订副本上限的观测同样拒绝，报 `ErrInvalidObservation`，不写入计数。
3. 推进必须先扩后缩：总副本未达期望加最大激增时，`Step` 返回 `ActionSurge`，目标修订一次只加一个副本，`Delta` 为正一。
4. 总副本顶到上限后，只有目标修订的副本全部就绪且连续稳定满窗口，才允许收缩旧修订；每步只减一个，`ActionScaleDown` 的 `Delta` 为负一，可用副本不得低于期望减最大不可用。
5. 不可用预算耗尽时，`Step` 必须返回 `ActionWait`，不得靠继续缩旧修订完成发布。
6. 就绪数按连续稳定窗口判定：窗口内探针的瞬时抖动不清零已累计的计数，只有跌破就绪门槛才重新计时；`Status` 的稳定计数与阶段要能反映这一点。
7. `Promote` 只接受观测过的修订；非当前目标报 `ErrNotReady`，从未观测报 `ErrRevisionUnknown`，窗口未满同样报 `ErrNotReady`；达标后把该修订标为稳定，阶段置为 `complete`。
8. `Pause` 必须带非空原因，否则报 `ErrBlankReason`；暂停期间 `Step` 返回 `ActionWait` 并带上暂停理由。
9. `Deadline` 超过进度时限时冻结发布并返回 `ErrProgressTimeout`，阶段置为 `frozen`；超时只冻结发布，不回退已完成的副本替换，人工确认后仍可从冻结处继续。
10. `Rollback` 只接受曾经稳定过的修订，未知修订报 `ErrRevisionUnknown`，回滚到当前目标自身报 `ErrCurrentRevision`；回滚把上一稳定修订重新设为目标并恢复推进，期间保留当前已就绪的新修订副本，直到旧修订达标才逐步收缩，不先全量删除。
11. 修订历史超过上限时拒绝新目标并报 `ErrRevisionLimit`，已在历史里的修订、就绪记录和稳定标记不得丢弃或改写；`Revisions` 按首次观测顺序返回。
12. 并发调用 `Step` 时，没有新的观测或规格变更只允许一次真正扩缩，其余按幂等返回等待，不能重复扩缩或计数错乱；`Snapshot` 覆盖规格、修订、就绪数、稳定计数和阶段，`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：观测、推进、暂停、回滚与快照必须串行可见，快照只能看到完整的旧状态或完整的新状态，不能拍到扩了一半的修订表；副本激增、单修订上限、修订历史与步进速率都是硬边界，超线即拒绝；恢复后稳定计数与阶段继续有效，不能从头计时。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定修订名写死结果。并发推进与快照恢复请自行构造场景核验，只做本地实现。
