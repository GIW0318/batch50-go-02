某跨区 SaaS 的日志平台向客户承诺数据驻留：审计抽查发现，租户钉扎从法兰克福改到弗吉尼亚后，未单独指定区域的数据集仍被解析到旧区；区域退役脚本又把未获授权的数据集悄悄搬到默认区域，跨境传输的定向例外还被复用到未声明的用途上。相关逻辑在模块 `gsb/batch50-go-safety-other-03` 的 `data_residency_router.go`，类型 `DataResidencyRouter`，包名 `task`，需要把区域登记、租户钉扎、数据集归属、跨境授权与退役迁移收成可恢复的路由台账。

关键签名：

```go
NewDataResidencyRouter(cfg RouterConfig) *DataResidencyRouter
DefineRegion(id string, region Region) error
Pin(tenant, region string) error
Unpin(tenant, reason string) error
Assign(tenant, dataset, region string) error
Resolve(tenant, dataset string) (Region, error)
AllowTransfer(from, to, purpose string) error
Authorize(tenant, dataset, to, purpose string) (Ticket, error)
Migrate(tenant, dataset, to string) error
Retire(region string) error
Stats() RouterStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `DefineRegion`：区域编号空白返回 `ErrBlankRegion`，重复返回 `ErrRegionExists`，区域数超过 `MaxRegions` 返回 `ErrRegionLimit`；区域结构至少带充分性认定标记。
2. `Pin`：租户空白返回 `ErrBlankTenant`，区域未登记返回 `ErrUnknownRegion`，已有钉扎时再钉扎返回 `ErrPinExists`，正在退役的区域返回 `ErrRetiring`；钉扎变更必须先显式解除旧钉扎。
3. `Unpin`：原因空白返回 `ErrBlankReason`，没有钉扎返回 `ErrNoPin`；解除后允许重新钉扎到其他区域，旧钉扎不得残留。
4. `Assign`：为租户数据集登记显式区域；区域未登记返回 `ErrUnknownRegion`，单租户数据集数超过 `MaxDatasetsPerTenant` 返回 `ErrDatasetLimit`，重复登记同一数据集返回 `ErrDatasetExists`。
5. `Resolve`：数据集有显式区域时返回它，否则继承租户钉扎；两者都没有返回 `ErrNoPin`，不得回退到任意默认区域。
6. `AllowTransfer`：按来源、目的与用途三元组登记定向例外；区域未登记返回 `ErrUnknownRegion`，用途空白返回 `ErrBlankPurpose`，例外数超过 `MaxExceptions` 返回 `ErrExceptionLimit`。
7. 定向例外只对登记的用途生效，换用途必须重新登记或走充分性认定，不能复用旧例外。
8. `Authorize`：目的区域满足充分性认定或存在对应三元组例外时签发非空票据；否则返回 `ErrTransferDenied`，且不留下半张票据。
9. 同一租户、数据集、目的区域与用途重复申请按幂等返回原票据，不新增票据计数；票据要记录来源区域、目标区域、用途与待处理状态。
10. `Migrate`：数据集不存在返回 `ErrUnknownDataset`，目标区域未登记返回 `ErrUnknownRegion`，未取得目标区域授权返回 `ErrTransferDenied`；成功后 `Resolve` 返回新区域。
11. `Retire`：区域标记退役后只迁移已获授权的数据集；未授权数据集保持原位并计入阻断统计，不得静默迁移到默认区域；继承钉扎的数据集在退役后不自动把继承来源改写为迁移目标。`Stats` 汇总区域、钉扎、数据集、票据、例外、迁移与阻断计数。

硬约束：钉扎变更、授权签发与迁移必须在同一临界区内串行判定，并发钉扎同一租户只能有一个成功；容量上限覆盖区域数、例外数与单租户数据集数，超限不得留下半套记录；快照覆盖钉扎、例外与在途票据，恢复必须全成或全不成。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定租户号写死结果。并发钉扎与重启恢复请自行构造场景核验，只做本地实现。