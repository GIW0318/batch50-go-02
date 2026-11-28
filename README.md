热点键看板在合并几个采集分片之后彻底失准：同一个商品页的访问量被算成两倍，首页反而掉出前十；分片重跑一次，榜单又整体翻了一倍；采集进程跑满两天后内存一直涨，值班同学发现槽位数量早就超出配置。采集同学对比了两份导出，单个分片内部其实是对的，问题都出在合并与淘汰环节。落点在模块 `gsb/batch50-go-data-analysis2-04` 的 `heavy_hitter_tracker.go`，类型名为 `HeavyHitterTracker`，测试包名为 `task`，测试经 `gsb/batch50-go-data-analysis2-04` 导入实现，需要把固定槽位的频次摘要、淘汰与分片合并补齐。

关键签名：

```go
NewHeavyHitterTracker(shardID string, limits TrackerLimits) *HeavyHitterTracker
Add(key string, n int64) error
Estimate(key string) (int64, int64)
Total() int64
Distinct() int
TopK(k int) ([]Counter, error)
Merge(other *HeavyHitterTracker) error
Decay(factor int64) error
Evictions() int
MergeCount() int
Snapshot() ([]byte, error)
Restore(data []byte) error
Reset() error
```

处理口径：

1. 容量、合并次数、衰减轮次必须为正，否则加键报 `ErrInvalidCapacity`；空键报 `ErrEmptyKey`，增量小于等于零报 `ErrInvalidCount`。
2. `Add` 累计估计频次与总量；同一键多次累加，估计频次与总量同步相加，总量只统计实际受理的增量，被拒绝的请求不计入。
3. 槽位满时淘汰当前估计频次最小的键并计入 `Evictions`，`Distinct` 不得超过 `Capacity`；被淘汰的键之后再次出现时沿用淘汰时的最小计数作为下界，估计值不得低于真实值。
4. `Estimate` 返回估计频次与误差上界；从未出现过的键返回 0 与 0。
5. `TopK` 按估计频次降序返回，`k` 小于等于零报 `ErrInvalidK`；`k` 大于不同键数时返回全部结果。
6. 截断正好发生在同频次的键上时，按字典序决定边界，输出顺序不得受插入顺序影响。
7. `Merge` 把来源分片并入当前摘要：同键计数相加，误差上界取两者之和而不是取较大值，`MergeCount` 随之增加。
8. 同一分片重复合并必须幂等：第二次起既不加计数，也不增加 `MergeCount`。
9. `Merge` 的来源为空或指向自己报 `ErrInvalidMerge`；合并次数超过 `MaxMerges` 报 `ErrMergeLimit`，被拒绝的合并不得写入任何键。
10. `Decay` 按因子整除收缩所有计数，归零的键移出摘要；因子小于等于零报 `ErrInvalidFactor`，衰减轮次超过 `MaxDecays` 报 `ErrDecayLimit`。
11. `Snapshot` 覆盖计数、误差上界、淘汰计数与已合并分片，`Restore` 整份替换；损坏快照报 `ErrBadSnapshot`，恢复后估计值与淘汰水位要一致。
12. `Reset` 清空计数与分片记录，保留限额配置。

硬约束：槽位数是硬顶，任何时刻不同键数不得超过容量，淘汰必须当场生效而不是先收后清；同一分片重复合并的结果必须与只合并一次完全相同，计数与误差上界都不能翻倍；快照恢复要么全成要么全不成，恢复后已合并分片集合不能丢，否则重放会把频次再叠一遍。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。多分片合并与重启恢复请自行构造场景核验，只做本地实现。
