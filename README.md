# batch50-go-data-analysis-04

增长团队周一复盘留存时发现矩阵有两处说不通：同一个用户一月份首次下单，二月份又参加了一次活动，分群却从一月挪到了二月，整行留存跟着漂移；另一个群月初已经冻结，运营补录的迟到事件还是把历史格子改了；还有几个重度用户一周里活跃了十几次，留存分子被累加成一倍多，比率超过了一。口径要求分群只看首次活跃周期，留存按用户去重，迟到事件只能补活跃不能改归属，冻结群的回填整条拒绝。

请在模块 `gsb/batch50-go-data-analysis-04` 的 `cohort_retention_matrix.go` 中完善 `CohortRetentionMatrix`，包名 `task`，测试经 `gsb/batch50-go-data-analysis-04` 导入，只允许使用标准库。

关键签名：

```go
NewCohortRetentionMatrix(limits Limits) *CohortRetentionMatrix
Ingest(ev Event) error
Cohort(user string) (string, bool)
CohortList() []string
Matrix(from, to string) (Matrix, error)
Retention(cohort, period string) (Rate, error)
Backfill(ev Event) error
Freeze(cohort string) error
SetPeriod(p Period) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Ingest` 的用户号为空白返回 `ErrBlankUser`，事件时间为零值返回 `ErrInvalidEvent`；用户数、事件数超过 `Limits` 上限分别返回 `ErrUserLimit` 与 `ErrEventLimit`。
2. 分群只认首次活跃周期：新用户按事件所在周期分群，已有用户后续事件一律不改群；周期按左闭右开切分，跨周期边界的事件只归一个周期。
3. 默认按自然月分群，标签形如 `2026-01`；`SetPeriod` 只接受月与周，其他单位返回 `ErrInvalidPeriodUnit`，已有事件后改单位返回 `ErrPeriodLocked`。
4. 周标签按 ISO 周计算，形如 `2026-W02`，跨年周仍按 ISO 规则归属，不按自然周的日期截断。
5. 留存分母是该群全部用户，分子是目标周期内至少活跃一次的用户；同一用户同一周期多次活跃只计一次，不累加，比率不会超过一。
6. 迟到事件落在分群周期之前时只计入活跃集合，不改变首次归属；这类事件不能把用户挪到更早的群。
7. 冻结群的回填整条拒绝，不是只忽略越界部分；返回 `ErrFrozenCohort`，该群历史格子保持原值。
8. `Retention` 对未知群返回 `ErrUnknownCohort`，周期标签为空白返回 `ErrBlankPeriod`，格式与当前单位不符返回 `ErrBadPeriod`；比率等于分子除以分母，分母为零时比率为零。
9. `Matrix` 的 from 与 to 是周期标签，from 晚于 to 返回 `ErrBadRange`；`Cohorts` 只列该区间内已存在的群并按标签升序，`Periods` 按当前单位逐格枚举，`Cells` 行主序排列，周期宽度超过 `Limits.MaxPeriods` 返回 `ErrPeriodLimit`。
10. `Freeze` 只对已存在的群生效，未知群返回 `ErrUnknownCohort`；重复冻结按幂等成功处理，不新增冻结计数。
11. `Stats` 返回用户数、群数、事件数与冻结群数；`CohortList` 按标签升序返回群列表，没有群时返回空切片。
12. `Snapshot` 保存分群表与逐周期活跃集合；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot`；`Ingest`、`Backfill`、`Freeze` 与 `Matrix` 共用同一临界区。

硬约束：分群表与活跃集合的写入必须原子可见，矩阵不能读到写了一半的周期；用户数、事件数与矩阵周期宽度都是硬上限，不能靠先收后截绕过；同一用户同一周期的活跃按集合语义保存，重复写入不改变计数。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定用户写死结果；并发写入与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-analysis-04`，包名 `task`，实现文件 `cohort_retention_matrix.go`，测试文件位于 `tests/test_cohort_retention_matrix_test.go`。
