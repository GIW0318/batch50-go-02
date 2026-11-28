列存写入侧这周连着出了三次事故：同一批列块两次规划出的编码方案不一样，重启后历史块的字节数对不上；几个几乎全是空值的标注列被套上了字典编码，字典头比数据本身还大，整块直接顶穿写入预算；还有一列灰度值中途出现过一次回落，差值编码把后半段算成了乱码。落点在模块 `gsb/batch50-go-data-analysis2-05` 的 `column_encoding_planner.go`，类型名为 `ColumnEncodingPlanner`，测试包名为 `task`，测试经 `gsb/batch50-go-data-analysis2-05` 导入实现，需要把列块统计、编码选择与字节预算这条链路补齐。

关键签名：

```go
NewColumnEncodingPlanner(limits PlanLimits) *ColumnEncodingPlanner
Analyze(col Column) (ColumnStats, error)
ChooseEncoding(stats ColumnStats) (string, error)
EstimateBytes(encoding string, stats ColumnStats) (int, error)
Plan(columns []Column, budget int) (BlockPlan, error)
ColumnChoice(plan BlockPlan, name string) (EncodingChoice, bool)
Encodings() []string
PlanCount() int
Snapshot() ([]byte, error)
Restore(data []byte) error
Reset() error
```

处理口径：

1. 空列名报 `ErrEmptyColumn`；既没有取值也没有空值计数报 `ErrNoRows`；预算小于等于零报 `ErrInvalidBudget`；列数超过 `MaxColumns` 报 `ErrBlockTooLarge`。
2. 统计过程只读：`Analyze` 不得改动入参，重复调用同一列必须得到同一组数值；行数取取值条数加空值数。
3. 统计口径包含不同取值数、连续段数与最长段、取值字节长度之和、最短取值长度、空值比例，以及是否全部为非负且不降的十进制整数。
4. 估算口径：明文为长度和加行数；游程为段数乘三加不同值乘二再加空值；字典为不同值乘最短长度加二的和，再加行数与空值；差值为行数乘最短长度加一，仅在数值且不降时可用；位宽打包为行数乘位宽字节数，再加不同值乘二。
5. 选择取估算字节最小的编码；字节数相同时按游程、位宽打包、差值、字典、明文的固定优先级裁决，不得依赖 map 遍历顺序。
6. 全空列选择游程编码，不计字典开销，估算字节数按常量给出，不能随空值行数线性增长。
7. 差值编码遇到一次负增量时整列回退到其他编码，不做分段处理，也不能把回落点之后的值当增量继续累加。
8. 整块合计为各列估算之和，非明文编码每列另计四字节头部；合计不得超过预算。
9. 超预算时按列顺序逐列回退到明文，`Fallbacks` 记录回退列数；全部回退后仍超预算报 `ErrBudgetTooSmall`，不得只交半份方案。
10. 预算刚好等于两种方案字节数之和时，按列顺序先满足靠前收益，后面的列再在没有空间时回退。
11. 同一块重复规划必须得到完全相同的列顺序、编码与字节数；`PlanCount` 每次成功规划递增。
12. `Snapshot` 保存统计与最近方案，`Restore` 整份替换；损坏快照报 `ErrBadSnapshot`，恢复后同一块再规划的结果要与中断前完全一致。

硬约束：预算是硬顶，任何一列都不得以估算乐观为由越过上限，超限必须回退或整块拒绝；同一输入的规划结果逐字节确定，列顺序与平局裁决都不能受遍历顺序影响；快照恢复要么全成要么全不成，恢复后的统计与方案不能有一半新一半旧。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。块内超大取值与重启恢复请自行构造场景核验，只做本地实现。
