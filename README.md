# batch50-go-data-analysis-01

数据平台的值班同学周一核对延迟日报时发现两处对不上：同一份服务网格采样被两个采集侧分别上报，合并后的总观测数比两边相加少了一截，P95 从一百八十毫秒跳到二百六十毫秒；另一台采集器夜里重启，桶计数从零重新上报，合并方把差额当成负增量，正无穷桶里的数字反而越滚越大。日报口径要求直方图能反复合并、能快照恢复、分位数可逐日复算，出问题时要能指出是哪个直方图的边界或高水位不一致。

请在模块 `gsb/batch50-go-data-analysis-01` 的 `histogram_merge_ledger.go` 中完善 `HistogramMergeLedger`，包名 `task`，测试经 `gsb/batch50-go-data-analysis-01` 导入，只允许使用标准库。

关键签名：

```go
NewHistogramMergeLedger(limits Limits) *HistogramMergeLedger
Define(name string, bounds []float64) error
Observe(name string, v float64) error
Merge(name string, other Snapshot) error
Quantile(name string, q float64) (float64, error)
Count(name string) int64
Sum(name string) float64
Buckets(name string) []Bucket
Reset(name string) error
Names() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Define` 的边界是桶的分界点，必须全部有限且严格递增，至少两项；名称为空白返回 `ErrBlankName`，边界不满足返回 `ErrInvalidBounds`，被拒绝的请求不得注册直方图。
2. 单只直方图的边界数受 `Limits.MaxBuckets` 限制，直方图总数受 `Limits.MaxHistograms` 限制，超限分别返回 `ErrBucketLimit` 与 `ErrHistogramLimit`，既有直方图原样保留。
3. `Observe` 对未定义名称返回 `ErrUnknownHistogram`；非有限值返回 `ErrInvalidValue`；小于首个分界点的值返回 `ErrValueOutOfRange`，不进入任何桶。
4. 观测值落入左闭右开区间：等于某分界点的值进入以该分界点为下界的桶，大于等于最高分界点的值进入上界为正无穷的末桶。
5. `Count` 返回累计观测数，`Sum` 返回观测值之和；`Buckets` 按分界点升序返回副本，末桶上界为正无穷，调用方改动返回切片不得影响内部计数。
6. `Quantile` 的 q 必须落在闭区间内，否则返回 `ErrInvalidQuantile`；没有任何观测时返回 `ErrEmptyHistogram`；结果按桶内线性插值计算，q 为 1 时取最高分界点，不在正无穷桶内向外推算。
7. `Merge` 要求同名快照的边界逐项相等，否则整份返回 `ErrBucketMismatch`；快照里的桶计数是同一来源各桶各自的累计上报值，出现回退时按数据缺失处理，只保留高水位，不回填，也不把差值计入正无穷桶。
8. 同一名称重复 `Define` 且边界完全相同时按幂等成功处理，已有计数保留；边界任一项不同则整份拒绝并返回 `ErrBoundsConflict`。
9. `Reset` 把该直方图的桶计数、总数、总和与高水位清零，边界保留；名称不存在返回 `ErrUnknownHistogram`。
10. `Names` 按字典序返回现有直方图名称，空集合返回空切片而不是 nil。
11. `Snapshot` 要同时保存边界、各桶累计上报值、高水位、总观测数与总和；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot` 且不得破坏当前有效状态。
12. 观测、合并、重置与快照共用同一临界区；同一批并发 `Observe` 全部成功后，`Count` 必须等于成功次数之和，不能丢计数。

硬约束：并发写入必须串行且不可丢计数；直方图数、单图边界数都是硬上限，不能靠追加绕过；快照恢复要么全成要么全不成，恢复后分位数按原桶计数复算。观测与合并必须原子生效，同一份快照重复合并不得让计数翻倍。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定数值写死结果；并发观测与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-analysis-01`，包名 `task`，实现文件 `histogram_merge_ledger.go`，测试文件位于 `tests/test_histogram_merge_ledger_test.go`。
