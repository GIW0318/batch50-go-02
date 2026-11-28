某市医疗数据开放平台按季度发布脱敏就诊明细，复核时把两批发布结果按行号对齐做差集，仍能把个别患者还原出来；运营同事还发现新一批数据加入后，上一批已发布记录所在的等价类反而变小了，合作方据此质疑匿名化承诺。相关逻辑在模块 `gsb/batch50-go-safety-other-01` 的 `k_anonymity_guard.go`，类型 `KAnonymityGuard`，包名 `task`，需要把准标识泛化、等价类划分、抑制与跨批次发布收成一套可恢复的台账。

关键签名：

```go
NewKAnonymityGuard(cfg GuardConfig) *KAnonymityGuard
DefineQuasi(columns []string) error
DefineSensitive(columns []string) error
SetK(k int) error
SetHierarchy(column string, h Hierarchy) error
Generalize(row Row) (Row, error)
Partition(rows []Row) ([]Class, error)
Suppress(rows []Row) (Result, error)
Check(rows []Row) (Report, error)
Publish(id string, rows []Row) (Result, error)
PublishedClass(id, key string) (Class, bool)
Stats() GuardStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 准标识列与敏感列必须在发布前登记：列名为空白、同一列重复登记、同一列被登记成两种角色，分别返回 `ErrBlankColumn`、`ErrDuplicateColumn`、`ErrColumnConflict`；准标识列数超过 `MaxQuasiColumns` 返回 `ErrColumnLimit`。
2. `SetK` 只接受不小于 2 的匿名度，非法值返回 `ErrInvalidK` 并且不改变当前取值；未显式设置时用配置里的默认值兜底。
3. 每列泛化层级必须显式登记：给未登记的准标识列设置层级返回 `ErrUnknownColumn`；层级为空或层数超过 `MaxHierarchyLevels` 返回 `ErrBadHierarchy`。第 0 层把原值映射到一级标签，后续层把上一级标签映射到更粗标签，逐级上升。
4. `Generalize` 按最低一级标签改写全部准标识列，非准标识列原样保留；行缺少任一准标识列返回 `ErrMissingColumn`，不得用空串顶替，也不得就地改写调用方传入的行。
5. `Partition` 要求每个准标识列都有层级，缺失返回 `ErrMissingHierarchy`；等价类键由各列的当前标签按列名字典序以竖线拼接，输出按类键升序，类内行保持原有相对顺序。
6. 等价类大小达到 k 记为可发布，小于 k 记为抑制；类上要能读到键、行数、层级与是否发布。层级到顶仍不足 k 时整类抑制，不得回退到更细层级重新分组。
7. `Suppress` 只返回达到 k 的等价类，并给出可发布行数、抑制行数与类数；抑制行数占比超过 `MaxSuppressRatio` 返回 `ErrSuppressRatioExceeded`，且不产生部分结果。
8. 等价类数量超过 `MaxClasses` 返回 `ErrTooManyClasses`；行数为零或参数非法时也要显式拒绝，不能静默返回空结果。
9. `Check` 生成体检报告：k 值、行数、类数、最小类大小、抑制行数与未达标类键清单；存在不足 k 的类时 `Passed` 为假。
10. `Publish` 以数据集编号登记发布结果，同一编号重复登记返回 `ErrDatasetExists`；发布后可按类键查询已发布等价类，统计累加批次与行数。新增行不得让已发布行的等价类缩小，只能整体上调泛化层级。
11. 敏感列只参与同值占比判断，不进入分组键；`Snapshot` 覆盖配置、列角色、层级、已发布类键与统计，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且保留原状态。

硬约束：划分与发布必须在同一临界区内完成，同一数据集编号的并发发布只能有一个成功；容量上限同时覆盖准标识列数、层级深度、等价类数与抑制比例，任何超限都不得留下半套状态；快照恢复必须全成或全不成，恢复后统计与已发布类键继续可用。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定行值写死结果。并发发布与重启恢复请自行构造场景核验，只做本地实现。