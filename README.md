季度成本例会上，财务拿着共享网关和日志平台的账单问：同一笔共享支出在两个团队的报表里加起来比总账多出三块七，某些团队权重为零却仍然收到一张零元账单，还有团队在月中补打了成本标签之后，上个月的账单金额被改了一次，也没人说得清共享池究竟按什么口径拆到项目上。请在模块 `gsb/batch50-go-infra-sre-03` 的 `cost_showback_allocator.go` 中完善 `CostShowbackAllocator`，包名 `task`，测试经 `gsb/batch50-go-infra-sre-03` 导入，把共享成本按权重分摊、直接成本归集与标签回填收成一套能对账的实现。

关键签名：

```go
NewCostShowbackAllocator(limits Limits) *CostShowbackAllocator
AddPool(pool string, amount int64) error
SetWeight(pool, tenant string, w int64) error
Allocate(pool string) ([]Charge, error)
Direct(tenant string, amount int64) error
Bill(tenant string) (Bill, error)
SetRounding(r Rounding) error
Backfill(tenant, tag string) error
Reconcile() (Report, error)
Close(pool string) error
Pools() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddPool` 拒绝空白池名与非正金额，分别返回 `ErrBlankPool` 与 `ErrInvalidAmount`；重复池名返回 `ErrPoolExists`，池数超限返回 `ErrPoolLimit`。
2. `SetWeight` 拒绝未知池、空白租户、负权重与单租户权重超过上限的情况，分别返回 `ErrPoolNotFound`、`ErrBlankTenant`、`ErrInvalidWeight` 与 `ErrWeightCap`；池内权重条目超限返回 `ErrWeightLimit`，全局租户数超限返回 `ErrTenantLimit`。
3. `Allocate` 按权重做整数分摊，各租户金额之和必须与池金额严格相等；没有权重的池返回 `ErrNoWeights`，单期分摊条目超限返回 `ErrChargeLimit`。
4. 余数按稳定顺序逐户补一分，把总额补齐到池金额；同一池在同一结算期内重复结算按幂等返回首次结果，权重变更只影响下一期，`Close` 之后才按新权重重新分摊。
5. 零权重租户不参与分摊，也不产生零元账单条目。
6. `Direct` 按租户累计直接成本，用于承接专属资源与一次性采购，零金额与负金额都返回 `ErrInvalidAmount`。
7. `Bill` 汇总共享分摊与直接成本，总额等于两者之和，并带出分摊明细与标签；未知租户返回 `ErrTenantNotFound`。
8. `Backfill` 只补充归属标签，同一标签重复回填按幂等处理；空白标签返回 `ErrBlankTag`，未知租户返回 `ErrTenantNotFound`。
9. `SetRounding` 只接受空模式与 `stable_remainder`，其他模式返回 `ErrInvalidRounding`。
10. `Reconcile` 汇总池数、已分摊总额与直接成本总额，并报告每个池的分摊是否与池金额相等。
11. 标签回填只补充归属维度，不触发已出账金额重算，历史账单的金额保持稳定。
12. `Snapshot` 覆盖池、权重、结算结果、直接成本、标签与舍入模式，`Restore` 整份替换；损坏或空数据返回 `ErrBadSnapshot`，且不破坏当前账本。

硬约束：

- 并发与原子性：`Allocate`、`Direct`、`Backfill` 与 `Snapshot` 会并发发生，读方只能看到完整的旧账或完整的新账；上限校验与写入在同一个临界区完成，超限不能留下半个池或半条分摊。
- 幂等与顺序：重复结算返回首次结果，重复回填不追加重复标签，权重变更延后到下一期生效。
- 容量上限：池数、租户数、池内权重条目与单期分摊条目都是硬顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定金额写死结果。并发结算与重启恢复请自行构造场景核验，只做本地实现。
