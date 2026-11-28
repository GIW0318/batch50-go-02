周四上午，边界防护设备连着吐出三类告警：一段被拆成多片的应用报文里出现互相覆盖的片段，检测引擎按后到片覆盖先到片拼出了另一份内容，绕过了规则；一组缺少首片的分片被直接交给上层，解析器把半截报文当成完整请求；还有一组在清理之后立刻用同一标识重新开始，账本里继承了上一组的字节计数。请在模块 `gsb/batch50-go-safety-net-04` 的 `fragment_overlap_fence.go` 中完善 `FragmentOverlapFence`（包名 `task`，测试经 `gsb/batch50-go-safety-net-04` 导入实现），把分片重组、重叠裁决、长度预算与超时淘汰收进同一份可恢复台账。

关键签名：

```go
NewFragmentOverlapFence(cfg ReassemblyLimits) *FragmentOverlapFence
Begin(datagramID string, now time.Time) (Reassembly, error)
DeclareTotal(datagramID string, totalLen int) error
Add(datagramID string, offset int, more bool, payload []byte) (State, error)
Finish(datagramID string) ([]byte, error)
Abort(datagramID string) error
SetPolicy(policy OverlapPolicy) error
Stats() Stats
Status(datagramID string) (State, error)
Sweep(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 标识空白返回 `ErrBlankDatagram`，重复开始返回 `ErrDatagramExists`；成功时给出开始时间与按 `Timeout` 计算的过期时间。
2. 偏移必须非负且为八的倍数，否则返回 `ErrOffsetUnaligned`；非末片的载荷长度必须是八的正倍数，空载荷与不合规长度返回 `ErrBadFragmentLength`。
3. 拒绝策略下，任何与已覆盖区间重叠的片段返回 `ErrFragmentOverlap` 并累计拒绝数，已收字节与连续前缀保持不变。
4. 首见优先策略下，重叠片段只计入尚未覆盖的字节，`State` 里的字节数是并集而非累加，连续前缀随空洞被填上而推进。
5. 载荷在加入时复制，调用方随后改写原切片不得影响最终交付内容。
6. 活跃组数、总重组字节与单组分片数分别受 `MaxDatagrams`、`MaxTotalBytes`、`MaxFragments` 限制，超限分别返回 `ErrDatagramLimit`、`ErrByteBudget`、`ErrFragmentLimit`，失败请求不得改写账本。
7. `Finish` 要求首片与末片都已到达，缺首片返回 `ErrFirstFragmentMissing`，存在空洞返回 `ErrIncomplete` 并保留该组。
8. 首片可先登记声明总长；交付要求覆盖零到声明总长且长度一致，声明值小于已覆盖范围时整组丢弃并返回 `ErrLengthConflict`，不能截断后交付。
9. 完全重复的片段按同偏移同内容去重，不重复计入字节预算，也不额外增加交付长度。
10. `Abort` 丢弃指定组并累计丢弃数，未知标识返回 `ErrUnknownDatagram`；`Sweep` 淘汰已过过期时间的组并返回数量，最旧优先；被淘汰或丢弃的标识重新开始时不得继承旧分片、旧字节计数与旧策略判定。
11. 同一组的并发 `Add` 在临界区内完成重叠判定、预算判定与写入，不能超预算或重复计数；`Snapshot` 覆盖策略、活跃组、覆盖区间、声明总长与统计，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不破坏现有状态。

并发与容量约束：重叠判定、字节预算与覆盖写入不可分割，同一组的分片只能串行落地；活跃组数、总字节、单组分片数与存活时长都是硬上限，任何失败分支都不得留下半条已写入的片段。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果，并发与重启恢复请自行构造场景核验，只做本地实现。
