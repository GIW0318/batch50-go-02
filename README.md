月初的账务数据归档作业连续两晚把同一批流水排出错序：键值相同的两条记录在结果里来回换位，前一天导出的报表和后一天的对不上；作业跑到一半被内存告警杀掉，重启后又从头再排一遍，临时目录反而翻了一倍。值班同学手工比对了三遍，只看到键序本身是对的，重复键的先后却每次都变。落点在模块 `gsb/batch50-go-data-analysis2-01` 的 `external_sort_planner.go`，类型名为 `ExternalSortPlanner`，测试包名为 `task`，测试经 `gsb/batch50-go-data-analysis2-01` 导入实现，需要把按内存预算切分、再按扇入做多路归并的流程补成可恢复的实现。

关键签名：

```go
NewExternalSortPlanner(limits SortLimits) *ExternalSortPlanner
Plan(records []Record) (SortPlan, error)
Runs() []Run
MergePasses() int
MergeLevel(level int) ([][]int, error)
MergeBatch(runIDs []int) ([]Record, error)
SortedKeys() []string
RunFor(seq int64) (Run, bool)
TempBytes() int
Snapshot() ([]byte, error)
Restore(data []byte) error
Reset() error
```

处理口径：

1. 空键记录报 `ErrEmptyKey`，序号为负报 `ErrInvalidSeq`，内存预算小于等于零报 `ErrMemoryBudget`；这些请求不得改写已有顺串清单。
2. 按 `SortLimits.MemoryBytes` 顺序装填，累计字节超过预算前必须切开，单串字节数不得超过预算；单条记录自身字节就超过预算时报 `ErrRecordTooLarge`，不得静默截断；顺串编号从 1 开始连续递增。
3. 每个顺串要给出 `StartKey`、`EndKey`、`Count`、`Bytes`，起止键取串内最小键与最大键，串内记录按键升序排列。
4. 顺串数超过 `MaxRuns` 报 `ErrRunLimit`，所有顺串字节合计超过 `TempBytesLimit` 报 `ErrTempBudget`；两个上限都要在落盘前校验，失败时不能留下半个清单，既有顺串与合计保持原样。
5. `MergePasses` 按扇入 `MaxFanIn` 计算归并层数，`MergeLevel` 返回指定层的顺串分组，组内编号升序，组间按最小编号升序；最后一层扇入不足时按实际顺串数归并，不补空顺串。
6. `MergeBatch` 一次最多接收 `MaxFanIn` 个顺串，超出报 `ErrFanInExceeded`；空列表或未知编号报 `ErrUnknownRun`。
7. `MergeBatch` 的输出按键升序，条数等于参与顺串条数之和，不得丢记录或重复记录；键完全相同的记录要按原始输入序号的先后稳定输出。
8. `SortedKeys` 给出整份输入归并后的键序列；同一批输入重复规划必须得到完全相同的键序与分组。
9. `RunFor` 按输入序号反查记录落在哪个顺串，序号不存在时返回 false。
10. `TempBytes` 返回当前顺串字节合计，`Reset` 清空顺串、层级与合计；顺串、层级、合计三者要么一起更新，要么一起保持不动。
11. `Snapshot` 写出顺串清单、层级与合计，`Restore` 整份替换；损坏快照报 `ErrBadSnapshot`，且不得破坏当前可用状态。
12. 恢复后从已完成层继续归并，顺串边界、条数与字节数要与中断前逐项一致。

硬约束：内存预算、扇入、临时空间三条上限都是硬顶，先写后清或超限截断都不算通过；同一批输入重复规划必须逐字节一致，排序与分组不得依赖 map 遍历顺序，避免不同机器排出两种结果；快照恢复要么全成要么全不成，恢复后序号与层级不能倒退。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发与中断恢复请自行构造场景核验，只做本地实现。
