# batch50-go-data-analysis-02

数据仓库夜里跑连接任务时出了岔子：订单表和商品维表按客户名连接，结果行数从两万涨到九十万。值班同学排查发现两边键里混着首尾空格、全角字母和大小写差异，同一批客户被拆成了好几个键；金额键按浮点比较，零点一加零点二这类尾差让一部分订单漏配；更糟的是空值被当成同一个键，一边的空值把另一边的空值全配上了，整份日报的基数完全失真。分析口径要求连接键先归一、再核对基数，超限时整批拒绝并指出膨胀最严重的键。

请在模块 `gsb/batch50-go-data-analysis-02` 的 `join_key_resolver.go` 中完善 `JoinKeyResolver`，包名 `task`，测试经 `gsb/batch50-go-data-analysis-02` 导入，只允许使用标准库。

关键签名：

```go
NewJoinKeyResolver(limits Limits) *JoinKeyResolver
DefineKey(table, column string, rule Rule) error
Keys(table string) ([]string, error)
Normalize(table string, row Row) (Key, error)
Plan(left, right string) (Plan, error)
Join(left, right Table, limit int) (Result, error)
Cardinality(left, right string) (int, error)
SetNullPolicy(p NullPolicy) error
Explain(left, right string) (Plan, error)
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `DefineKey` 的表名或列名为空白分别返回 `ErrBlankTable` 与 `ErrBlankColumn`；`Kind` 只认文本与数字两种，数字规则的 `Decimals` 必须在 0 到 9 之间，否则返回 `ErrInvalidRule`；同表同列重复定义且规则相同按幂等成功，规则不同返回 `ErrRuleConflict`。
2. 文本键先去掉首尾空白；`Fold` 为真时把大小写折叠并把全角 ASCII 字符映射成半角；`Fold` 为假时只去空白，两种配置的结果不得混用。
3. 数字键按十进制精确解析，不允许经过二进制浮点；结果按 `Decimals` 定点输出并去掉多余尾零，有效位数超出精度返回 `ErrPrecisionExceeded`，不是数字返回 `ErrNotNumeric`。
4. `Normalize` 对未登记表返回 `ErrUnknownTable`；键列在行里缺失返回 `ErrNullKey`；多键按定义顺序逐列归一，`Key.Fields` 与 `Key.Columns` 一一对应且顺序稳定。
5. 空值与空串在默认策略下都不参与匹配，也不会被归一成同一个键；切到 `NullPolicyMatch` 后只让同表同列的空值互相配对，空串仍按自身取值归一。
6. 多键连接里任一键为空，整行不参与匹配，不按其余键降级配对；这类行既不报错也不进入结果。
7. `Join` 先按左表行序、再按右表行序展开；输出中重复列名加表名前缀消歧，未重复的列保留原名，行内列值不得被另一侧覆盖。
8. 多键连接按列名配对，键的定义顺序与比较顺序都不影响匹配结果；同一份输入重复执行必须得到完全相同的行序。
9. 单键扇出受 `Limits.MaxFanout` 约束，结果总行数受 `Limits.MaxRows` 约束，超限整批拒绝并返回膨胀最严重的键；结果行数按展开后的行数计算，不按去重后的键数计算；`limit` 非正返回 `ErrInvalidLimit`。
10. `Plan`、`Cardinality` 与 `Explain` 基于最近一次 `Join` 登记的两张表，返回键列、预计展开行数与原因；表尚未登记返回 `ErrUnknownTable`。
11. `Snapshot` 保存规则、空值策略与限额；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot`；并发 `Join` 与 `DefineKey` 共用同一临界区，不允许读到写了一半的规则表。

硬约束：规则表与空值策略的读取和写入必须原子可见；扇出、结果行数与表数都是硬上限，不能靠先展开再截断绕过；同一份输入重复连接的行序必须稳定，不依赖 map 遍历顺序。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定键值写死结果；并发连接与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-analysis-02`，包名 `task`，实现文件 `join_key_resolver.go`，测试文件位于 `tests/test_join_key_resolver_test.go`。
