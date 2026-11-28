财务共享中心把季度对账表导出成表格发给外部审计方，对方回邮件说有几行的备注一打开就弹出外部程序提示，还有一列的表头在导入时直接算出了结果；值班同学把单元格内容复制出来看，前面只是一个普通的单引号加等号，肉眼完全分辨不出是公式还是文本，而补发的那份表格里同一段文字又被重复列了两次，统计口径怎么也对不上。请在模块 `gsb/batch50-go-safety-vuln2-02` 的 `spreadsheet_formula_auditor.go` 中完成 `SpreadsheetFormulaAuditor`（包名 `task`，测试经该模块路径导入实现），把单元格归一、触发符判定、按列策略裁决与去重收成一条可复核的审计链。

关键签名：

```go
NewSpreadsheetFormulaAuditor(cfg AuditConfig) *SpreadsheetFormulaAuditor
AddColumnPolicy(sheet, column string, p Policy) error
ColumnPolicy(sheet, column string) Policy
NormalizeCell(raw string) string
Unescape(raw string) (string, bool)
Classify(cell Cell) (Kind, error)
Audit(sheet Sheet) []Finding
Dedupe(findings []Finding) []Finding
Report() Report
UncoveredColumns(sheet string) []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddColumnPolicy` 的表名或列名为空白返回 `ErrBlankColumn`，策略取值不在 `PolicyFlag`、`PolicyIgnore`、`PolicyBlock` 之内返回 `ErrInvalidPolicy`；同一列重复设置以最后一次为准，不产生重复登记。
2. `NormalizeCell` 去掉前导制表符、回车换行与成对的包裹双引号，保留内容本身，结果不就地改写入参；空白单元格归一后为空串。
3. `Unescape` 识别前置单引号转义，返回还原后的文本与是否发生还原的标记。
4. `Classify` 对空白单元格返回 `ErrBlankCell`；以等号、加号、减号、at 符号开头的判为公式；以竖线或 cmd、powershell 等外部命令前缀开头的判为外部命令；`HYPERLINK` 一类超链接函数优先于普通公式单独成类；其余为干净值。
5. 已用前缀转义的单元格要先还原再判定，还原后出现触发符的按未转义处理，不能因为带了转义前缀就放行。
6. `Audit` 默认按 `PolicyFlag` 处置未登记策略的列；命中列策略为 `PolicyIgnore` 的只做记录不产出条目，`PolicyBlock` 的条目带上阻断标记。
7. 同一单元格值在同一列多行出现只产出一条 `Finding`，`Rows` 保留全部行号并按升序去重。
8. 表头里的公式与数据列里的公式分档不同，表头命中按更高一档处置，但两者都占用单表问题上限。
9. 单表单元格扫描量受 `MaxCellsPerSheet` 约束，预算耗尽后剩余列不再扫描，并通过 `UncoveredColumns` 列出；这些列不得被当作干净列计入结论。
10. 单表问题数达到 `MaxFindingsPerSheet` 后截断，报告标记截断状态；`Dedupe` 按表、列、值合并重复条目，行号取并集升序，输出顺序按表名、列名、值字典序稳定排列；对同一张表重复审计按表摘要幂等返回同样的条目数与结论。
11. `Snapshot` 覆盖列策略、单表预算与累计报告；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏现有状态。

硬约束：列策略登记与审计并发时，单次审计只看到登记前或登记后的完整策略集合，不得半新半旧；单元格预算与单表问题上限都是硬边界，超限只标记未覆盖或截断，不能把没扫到的列算成干净；同一张表连续审计必须幂等，报告里的条目数不随重跑次数增长。并发、预算与恢复请自行构造场景核验。

验收：在包目录执行 `go test ./...`，现有用例应全部通过；不得修改测试、跳过用例或按固定输入写死结论。只做本地实现。
