合规团队替一位客户执行数据删除，工单显示全部完成；复核时发现命中法定保留的财务分片也被清掉，另一个分片因中途失败一直没有销账，客服重放同一请求又生成了第二条记录。相关逻辑在模块 `gsb/batch50-go-safety-other-05` 的 `erasure_request_ledger.go`，类型 `ErasureRequestLedger`，包名 `task`，需要把请求受理、范围展开、销账执行、法定保留、断点重试与墓碑保留收成一套可核对的台账。

关键签名：

```go
NewErasureRequestLedger(cfg LedgerConfig) *ErasureRequestLedger
SetNow(now int64)
Submit(req Request) (ID, error)
Plan(id ID) ([]Step, error)
Apply(id ID, step string) (Step, error)
Hold(id ID, scope string, until int64) error
Release(id ID, scope string) error
Status(id ID) (Status, error)
Verify(id ID) (Report, error)
Retry(id ID) error
Stats() LedgerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Submit`：主体空白返回 `ErrBlankSubject`，原因空白返回 `ErrBlankReason`；数据集列表为空返回 `ErrEmptyDatasets`；同一数据集重复出现返回 `ErrDuplicateDataset`；单请求数据集数超过 `MaxDatasetsPerRequest` 返回 `ErrDatasetLimit`。
2. 请求指纹由主体与排序去重后的数据集组成，重复提交返回原编号，不新增请求或步骤；范围变化不在指纹内，重放请求不得改写首份范围。
3. `Plan`：请求不存在返回 `ErrUnknownRequest`；按数据集与范围展开步骤，步骤名由数据集与范围以斜杠拼接，按字典序排列，初始状态为 `pending`。
4. 单请求范围数超过 `MaxScopesPerRequest` 返回 `ErrScopeLimit`，不得截断步骤；步骤展开必须确定，重复调用得到同一序列。
5. `Apply`：步骤不存在返回 `ErrUnknownStep`；`pending` 或 `failed` 步骤执行成功后置为 `done` 并累加尝试次数；已完成步骤重放不产生第二次副作用。
6. `Hold`：范围未在请求中登记返回 `ErrUnknownScope`；到期时刻不晚于当前时刻返回 `ErrHoldWindow`；同一范围重复挂起返回 `ErrHoldExists`；挂起数超过 `MaxHolds` 返回 `ErrHoldLimit`。
7. 命中法定保留的范围转为 `held` 并记录豁免依据与保留到期时刻，未命中的范围照常销账。
8. `Release`：没有对应挂起时返回 `ErrNoHold`；解除后该范围回到可销账状态。
9. `Status` 汇总请求状态、步骤总数、完成数、挂起数、失败数与尝试次数；全部步骤完成为 `complete`，部分完成为 `partial`。
10. `Verify` 生成报告：总数、完成数、挂起数、失败数与墓碑摘要清单；只有不存在 `pending` 与 `failed` 步骤时才判定完成，墓碑只保留定位摘要与到期时刻；墓碑保留到期后由后续请求回收，不在到期瞬间自动清除。
11. `Retry`：请求不存在返回 `ErrUnknownRequest`；超过 `MaxAttempts` 返回 `ErrAttemptLimit`；重试只把失败步骤重新置为 `pending`，已完成步骤不重复执行也不重新计数。
12. `Snapshot` 覆盖请求、步骤、挂起与统计，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且保留当前可用状态；并发执行同一步骤只能有一个成功。

硬约束：范围展开、保留挂起与销账执行必须在同一临界区内判定，并发重放同一步骤只能生效一次；单请求数据集数、范围数与尝试次数受配置硬顶限制，超限不得留下半套步骤；快照恢复必须全成或全不成，恢复后步骤计数与墓碑摘要继续可用。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定主体号写死结果。并发执行与重启恢复请自行构造场景核验，只做本地实现。