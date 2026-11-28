容器运行时上线大页内存池之后，几台宿主机上的虚拟机频繁报内存分配失败：NUMA 节点 0 上的 2MB 页明明还有空闲，负载却被压到节点 1；同一批虚拟机释放后重新申请时页数对不上，超售比例也被悄悄突破。监控上还看到，节点 0 的预留数与占用数被记在同一栏，回收一次之后两个数字就对不上。运维还发现，预留之后一直没被使用的页既不回到空闲，也不释放超售额度，热迁移在 1GB 池紧张时甚至用一批 2MB 页顶上。问题集中在 gsb/batch50-go-sys-virt2-02 的 hugepage_pool_allocator.go，类型名 HugepagePoolAllocator，包名 task。现有入口：

NewHugepagePoolAllocator(PoolConfig) *HugepagePoolAllocator；Reserve(id string, size HugepageSize, pages, node int) error；CancelReservation(id string) error；Allocate(reservationID, allocID string, size HugepageSize, pages, node int) (AllocResult, error)；Release(allocID string) error；NodeFree(node int, size HugepageSize) int；Defrag(node int) int；SetOvercommit(percent int) error；AllocStats() PoolStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

PoolConfig 给出每个节点的 Pages2MB、Pages1GB、是否允许跨节点回退、初始超售百分比与预留存活期；AllocResult 带分配号、档位、页数、节点与 CrossNode 标记。要修的行为：

1. 只支持 2MB 与 1GB 两档，其他档位返回 ErrUnsupportedSize，页数为零按无效请求拒绝。
2. Reserve 只记账不占用真实页，NodeFree 必须同时扣掉已预留与已占用，跨节点借出的页要同时从借出节点的余量里扣除。
3. 同节点页数不够且允许回退时改从另一节点续借，分配结果用 CrossNode 标出来源。
4. 不允许回退时本地不足直接返回 ErrNoFreePages，任何计数都不改变。
5. Allocate 必须凭已存在的预留推进，预留号不存在返回 ErrUnknownReservation；CancelReservation 只撤销尚未转成占用的预留，撤销后对应页数立即回补节点余量。
6. 预留与实际占用分开记账，释放只归还到原池原节点；重复释放同一分配返回 ErrDoubleRelease。
7. 超售百分比硬上限为 400，越界返回 ErrOvercommitCap，下限为 100。
8. AllocStats 分档给出 Reserved 与 InUse，Snapshot 与 Restore 覆盖节点余量、预留表与占用表，恢复后统计与恢复前一致，快照数据损坏时 Restore 返回错误并保持当前状态可用。
9. 1GB 池不足时不得用 2MB 页拼凑，只能跨节点回退或者直接失败。
10. Defrag 只搬移未分配的页槽位并返回整理数量，已分配页的节点归属不得改变，空闲页总数保持不变。
11. 预留超时未使用要自动回收，回收的页不计入超售额度，也不影响已占用页；超时判定依赖预留存活期与调用方给出的时刻。

硬约束：同一节点的预留与分配在并发请求下记账必须一致，页数不允许重复出售；超售比例是硬上限，任何路径都不得越过；恢复快照后再次分配的结果必须与快照时刻的余量吻合。

验收：go test ./... 的 15 条用例全部通过；测试不得修改、跳过或按固定输入写死；并发预留与快照恢复自行验证；只做本地实现。

## 运行方式

```
cd batch50-go-sys-virt2-02
go build ./...
go vet ./...
go test ./... -count=1
```

模块路径为 `gsb/batch50-go-sys-virt2-02`，包名 `task`，实现文件 `hugepage_pool_allocator.go`，测试文件 `tests/test_hugepage_pool_allocator_test.go`。
