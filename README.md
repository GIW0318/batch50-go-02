赛季运营活动上线第一天，数据分析发现同一名玩家在两组实验里同时上报了奖励，另有玩家在灰度从一成调到三成后反而收不到新玩法；运维还发现，已经进组的玩家在灰度下调后被打回未分组，客服无法解释。请在模块 `gsb/batch50-go-game-other-05` 的 `experiment_bucket_allocator.go` 中把 `ExperimentBucketAllocator` 的分层互斥、灰度与粘性分桶理顺，包名 `task`，测试经 `gsb/batch50-go-game-other-05` 导入。

关键签名：

```go
NewExperimentBucketAllocator(cfg AllocatorConfig) *ExperimentBucketAllocator
DefineLayer(name string, salt string) error
DefineExperiment(e Experiment) error
Assign(unit, layer string) (Bucket, error)
SetRamp(experiment string, pct int) error
Exclude(experiment, unit string) error
Holdout(experiment string, pct int) error
Report(experiment string) (Stats, error)
Finish(experiment string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. `DefineLayer` 拒绝空白名称与空白盐值，重复层返回 `ErrLayerExists`；层数超过 `MaxLayers` 返回 `ErrLayerLimit`。
2. `DefineExperiment` 要求实验名非空且层已存在，重复实验返回 `ErrExperimentExists`；灰度比例必须在零到一百之间，否则返回 `ErrInvalidRamp`；实验数超过 `MaxExperiments` 返回 `ErrExperimentLimit`。
3. `Assign` 用玩家号与层盐的确定性摘要取模定位分桶，同一单元在同一层重复分配返回同一分桶，不因调用次数改变。
4. 灰度比例为零时不入组，返回空分组；比例拉满时所有新单元都能命中，分桶号落在零到九十九之间。
5. 命中单元按留出比例切分：桶号小于留出比例进留出组，其余在对照组与实验组之间按稳定规则二选一，组别一旦确定不再改变。
6. 同层实验互斥，一个单元在同一层最多归属一个实验；首次入组结果为准，后定义的实验不得抢占已归属单元。
7. `Exclude` 把单元加入实验排除名单，被排除单元分配时返回排除标记，不进入对照组、实验组或留出组；排除名单超过 `MaxExclusions` 返回 `ErrExclusionLimit`。
8. 灰度下调只阻止新单元入组，已入组单元保持原桶不回退；灰度上调只扩大命中集合，不重排原有分桶。
9. `Holdout` 设置留出比例，负数返回 `ErrInvalidHoldout`；留出比例与对照组上限之和超过配置上限时整份拒绝而不是截断。
10. `Report` 按实验统计总分配数、对照组、实验组、留出组与排除数，未知实验返回 `ErrExperimentNotFound`。
11. `Finish` 结束实验后不再接收新单元，已有分配与统计保留，重复结束按幂等成功。
12. `Snapshot` 覆盖层与盐、实验定义、分桶归属、排除名单与灰度水位；`Restore` 损坏载荷返回 `ErrBadSnapshot` 且不破坏当前分配，恢复后同一单元仍落在原桶。

硬约束：同一层的分配、排除与比例调整共用一个临界区，并发分配同一单元只能产生一个归属；分桶对同一单元永久粘性，已入组单元不因比例下调回退；层数、实验数、排除名单长度与留出比例都是硬上限；快照恢复要么全成要么全不成。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发分配与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
