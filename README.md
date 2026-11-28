压测环境里一台跑网络转发的虚拟机上线后丢包率忽高忽低，vhost 侧日志显示设备已经写回 used 环，驱动侧却一直认为还有请求在途，队列很快被占满；把队列大小从 256 改成 1024 后情况更糟，偶发还会把未消费的描述符覆盖掉。抓包看，长度为零的链也被发布了进去，一回绕就出现索引错位。请在模块 `gsb/batch50-go-sys-virt-03` 的 `virtqueue_ring_arbiter.go` 中完善 `VirtqueueRingArbiter`，包名 `task`，测试经 `gsb/batch50-go-sys-virt-03` 导入，把描述符分配、链校验、avail 与 used 环推进收成一套可对账的实现。

关键签名：

```go
NewVirtqueueRingArbiter(limits Limits) *VirtqueueRingArbiter
SetSize(n int) error
AddBuffer(addr uint64, length int, flags uint16) (int, error)
Chain(heads []int) (int, error)
Publish(head int) error
Available() []int
Consume(used []int) error
UsedIndex() uint16
SetNotification(enable bool) error
Reset() error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `SetSize` 只接受不小于 2 且不超过 `MaxSize` 的二的幂，其余返回 `ErrQueueSize`；设置成功后整条队列回到干净状态，描述符索引从零开始重新分配。
2. `AddBuffer` 取当前最小的空闲描述符并返回其索引，地址原样保存；长度为零的缓冲区允许登记，但整链发布时必须被拦下。
3. 没有空闲描述符时 `AddBuffer` 返回 `ErrQueueFull`，不得覆盖已发布但未消费的描述符。
4. `Chain` 按给定顺序串起描述符并返回链头；成员必须是已分配且尚未发布的描述符，出现重复或环形引用返回 `ErrChainCycle`，链长超过 `MaxChain` 返回 `ErrChainTooLong`，引用未分配索引返回 `ErrBadDescriptor`。
5. `Publish` 从链头走完整条链，任何一环不可达、长度为非正或已被发布都要拒绝：不可达与零长度返回 `ErrBadDescriptor`，重复发布返回 `ErrAlreadyPublished`；被拒绝的发布不得改动 avail 环。
6. `Available` 按发布先后返回尚未消费的链头，顺序必须稳定，不能按描述符索引重排。
7. `Consume` 的每个 used 项必须对得上一个已发布链头，否则整批拒绝并返回 `ErrUnknownHead`；单批条数超过 `MaxBatch` 返回 `ErrBadBatch`；成功后对应链整体释放、从 `Available` 消失，used 索引按提交的 used 项数推进。
8. used 环按描述符头记账，一条多描述符链只占一个 used 项，链中其余描述符不单独占位；avail 索引与 used 索引各自按十六位回绕，回绕之后两者的差值仍按队列大小取模比较。
9. `SetNotification` 只切换通知开关并影响 kick 计数，关闭期间发布不增加 kick，但不得改变 `Available` 的可见性与消费顺序。
10. `Reset` 清空描述符、avail 环、used 索引与全部计数，但保留队列大小与通知开关；重置后索引可以重新分配给新缓冲区。
11. `Stats` 报告队列大小、空闲数、在途链数、kick 次数、中断次数、avail 索引、used 索引与通知开关，计数必须与操作次数对得上。
12. `Snapshot` 覆盖队列大小、描述符表、avail 环与两个索引；`Restore` 整份替换，损坏或自相矛盾的数据返回 `ErrBadSnapshot` 且不得破坏当前队列。

硬约束：

- 并发与原子性：`AddBuffer`、`Chain`、`Publish`、`Consume` 与 `Reset` 会并发发生，全部串行化；`Available`、`Stats` 与 `UsedIndex` 只能看到一次完整操作之后的状态，不能读到发布到一半的链。
- 快照与恢复：恢复后索引与描述符占用必须自洽，已发布未消费的链可继续被设备取用；恢复失败要保持原队列可用。
- 容量上限：队列大小、链长与单批消费条数都是硬顶，超限一律报错，不能靠覆盖或截断绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定描述符索引写死结果。并发发布消费与索引回绕请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-sys-virt-03`，包名 `task`，实现文件 `virtqueue_ring_arbiter.go`。在包目录执行：

```bash
go test ./...
```
