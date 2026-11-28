# batch50-go-data-analysis-03

数据导入平台周四上线新的 CSV 识别流程后，报表侧连续报了三次口径问题：同一批订单明细，第一次导入把数量列识别成整数，第二次只多了一行备注就整体降成字符串，聚合指标算不出来；空单元格和被引号包住的空串被当成同一种缺失，缺失率忽高忽低；还有一份文件里两个表头都叫金额，后一列把前一列覆盖，指标列整体错位。分析口径要求列类型按固定偏序向上收敛，表结构可解释、可复算、可恢复。

请在模块 `gsb/batch50-go-data-analysis-03` 的 `schema_inference_planner.go` 中完善 `SchemaInferencePlanner`，包名 `task`，测试经 `gsb/batch50-go-data-analysis-03` 导入，只允许使用标准库。

关键签名：

```go
NewSchemaInferencePlanner(limits Limits) *SchemaInferencePlanner
Feed(rows [][]string) error
Schema() (Schema, error)
Column(name string) (ColumnType, bool)
Promote(column string, t ColumnType) error
SetSampleLimit(n int) error
Finalize() (Schema, error)
Coerce(row []string) ([]any, error)
Explain(column string) (Trace, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Feed` 第一批的第一行是表头，空批次返回 `ErrNoHeader`；表头列数超过 `Limits.MaxColumns` 返回 `ErrColumnLimit`；后续批次行宽与表头不一致返回 `ErrRaggedRows`；任一单元格长度超过 `Limits.MaxCellLen` 返回 `ErrCellTooLong`，整批校验通过才提交。
2. 空白表头单元格用 `column_<序号>` 占位，序号从 1 开始；重复表头按出现次序加 `_2`、`_3` 后缀，若与已有列名再次冲突则继续递增；列顺序保持首次出现顺序。
3. 类型按整数、定点小数、布尔、日期时间、字符串的偏序向上收敛：整数遇到小数升为小数，任一侧落到字符串即整列为字符串，布尔与数字混合也落到字符串。
4. 空单元格是长度为 0 的字段，不参与类型投票但计入缺失；字面量空串以一对双引号的形式到达，按字符串参与投票；两者都不得被折算成零值或互相顶替。
5. 列一旦提升为字符串就不再回退，后续再喂纯数字样本也不改变结论；布尔与日期时间只在样本全部同型时成立。
6. `Promote` 只能向上提升：同型幂等，整数到小数、整数到字符串、布尔或日期时间到字符串允许，其余返回 `ErrNoDowngrade`；未知列返回 `ErrUnknownColumn`，非法类型值返回 `ErrInvalidType`。
7. `SetSampleLimit` 只接受正数，否则返回 `ErrInvalidSampleLimit`；样本上限按行计，达到上限后继续 `Feed` 只做格式校验，不再参与类型投票。
8. `Finalize` 返回稳定结构并冻结当前结论，冻结后再 `Feed` 不影响已输出的类型；还没有任何样本时 `Schema` 返回 `ErrNoSchema`。
9. `Coerce` 按推断类型逐列转换：整数转 `int64`、小数转 `float64`、布尔转 `bool`、日期时间转 `time.Time`、字符串原样返回；宽度不符返回 `ErrRaggedRows`，值不匹配返回 `ErrBadValue`。
10. `Explain` 回填该列的当前类型、样本数、缺失数与收敛原因，供口径复核使用。
11. `Snapshot` 保存表头、列类型、缺失与样本计数、样本上限和冻结状态；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot`；`Feed`、`Promote`、`Finalize` 共用同一临界区。

硬约束：单批样本要么整批计入要么整批拒绝，不允许半批生效；列数、单元格长度与样本行数都是硬上限，不能靠先收后截绕过；同一批输入重复推断必须得到相同的列顺序和类型结论，不依赖 map 遍历。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定样本写死结果；并发导入与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-analysis-03`，包名 `task`，实现文件 `schema_inference_planner.go`，测试文件位于 `tests/test_schema_inference_planner_test.go`。
