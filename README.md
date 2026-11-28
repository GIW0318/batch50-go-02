周四下午，数据治理系统连收三条工单：风控报表把整张客户表导给了外部营销系统，导出通道只看列名不看敏感级；同一张宽表里“手机号”字段被打成“内部”和“受限”两种标签，合并后随机留了一个，审批流随后放行了本不该放行的列；一次例行分组聚合，分组人数已过门槛，输出却带着客户编号，脱敏审批仍然通过。落点是模块 `gsb/batch50-go-safety-other2-01` 的 `sensitivity_label_guard.go`，包名 `task`，类型 `SensitivityLabelGuard`，需要把敏感级标签的合并、变换传播、降级审批与导出校验收成一条可追溯的链路。

接口保持：

```go
NewSensitivityLabelGuard(limits LabelLimits) *SensitivityLabelGuard
LabelField(assetID, field, level string, categories []string) error
BatchLabel(assetID string, assigns []FieldAssign) (int, error)
Label(assetID, field string) (FieldLabel, bool)
FieldLabels(assetID string) []FieldLabel
Version(assetID string) int64
Join(a, b FieldLabel) (FieldLabel, error)
Propagate(base FieldLabel, t Transform) (FieldLabel, error)
Aggregate(spec AggregateSpec) (FieldLabel, error)
RequestDowngrade(assetID, field, target, ticket string) error
ApplyDowngrade(assetID, field, ticket string) error
SetDestinationMax(destination, level string) error
Export(assetID, destination string, fields []string) (ExportRecord, error)
Stats() LabelStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的判断：

一、资产号、字段名为空白返回 `ErrBlankAsset` 或 `ErrBlankField`；级别只认 `public`、`internal`、`confidential`、`restricted` 四档，其他值返回 `ErrUnknownLevel`；类别只认 `general`、`pii`、`financial`、`health`、`credential`，其他值返回 `ErrUnknownCategory`，拒绝时不得写入半条标签。

二、同一资产同一字段重复打同一份标签按幂等处理，类别去重后按字典序保存，资产版本号不变；级别或类别真的变了才让该资产版本号加一，字段自身携带的版本号跟随资产版本。

三、`BatchLabel` 单批条数超过 `MaxBatchFields` 返回 `ErrBatchLimit`，批内字段重名返回 `ErrDuplicateField`，超限或重名的整批都不落库；单资产字段数超过 `MaxFieldsPerAsset` 返回 `ErrFieldLimit`。

四、`Join` 取级别更高的一方；级别相同但类别不同时取更严格的类别；类别集合去重后按字典序合并。级别顺序固定为 public、internal、confidential、restricted，不能拿字符串比较代替。

五、`Propagate` 只认 `copy`、`mask`、`hash` 三种变换，其他值返回 `ErrUnknownTransform`；掩码与哈希可按 `Removed` 去掉类别，但级别不得下降；`copy` 保持级别与类别不变。

六、`Aggregate` 分组人数低于 `MinAggregateGroup` 返回 `ErrAggregateTooSmall`；人数达标且输出只含聚合度量时，输出标签可以降到 `internal` 且不带类别；输出里带唯一可识别列时仍然拒绝降级，返回 `ErrIdentifyingColumn`。

七、降级必须携带非空审批票据，缺少票据返回 `ErrTicketRequired`；目标级别不低于当前级别返回 `ErrDowngradeDenied`；一张票据只绑定一个资产的一个字段。

八、同一票据重复应用同一降级按幂等返回成功，标签与版本都不再变化；票据被换到另一个字段或另一个目标级别使用返回 `ErrTicketUsed`；票据签发后标签已经变过的，不得再用于新的降级。

九、导出目标必须先用 `SetDestinationMax` 登记允许的最高级别，未登记的返回 `ErrUnknownDestination`；任一待导出字段级别高于目标上限返回 `ErrDestinationLevel`，记录里 `Allowed` 为假，且不允许部分字段先出去。

十、`FieldLabels` 按字段名升序返回副本，调用方改动返回切片不影响内部状态；`Label` 查不到的字段返回假值。

十一、`Stats` 给出资产数、字段数、导出次数、拒绝次数与降级次数，计数只增不减，重复的幂等请求不重复计数。

十二、`Snapshot` 覆盖标签、资产版本、目标上限、票据与统计；`Restore` 整份替换，坏数据返回 `ErrBadSnapshot` 且不破坏当前状态，恢复后资产版本号接着往上走。

硬约束：同一资产的打标、降级与导出必须串行裁决，并发打标不得出现版本号重复或标签丢失，容量上限在锁内判定，超限请求不得留下半条记录；快照要么全量旧状态、要么全量新状态，恢复期间对外仍然只看到一份完整的标签表。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全过；不得修改测试、跳过用例或按固定标识写死结果；并发打标与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

在模块目录执行：

```
go test ./... -count=1
```

模块路径 `gsb/batch50-go-safety-other2-01`，包名 `task`，实现文件 `sensitivity_label_guard.go`，测试位于 `tests/test_sensitivity_label_guard_test.go`。
