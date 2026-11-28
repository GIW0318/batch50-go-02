一台承载数据库容器的宿主机在扩缩容之后出现分区不可读：设备映射表换入新表时只做了一半，前 512 个扇区指向新盘，后半段还停在旧表；另一次是容器仍在挂载该设备时直接销毁，之后重启找不到设备节点。回溯操作记录还看到，挂起期间连续下发两次换表时两个请求并发跑，最终落盘的是先到的那张表。值班同学还发现，条带目标的分条大小写成 7 个扇区时没有任何告警，覆盖校验直接用了没有取整的值。改动点是 gsb/batch50-go-sys-virt2-04 的 dm_table_swapper.go，类型名 DmTableSwapper，包名 task。现有入口：

NewDmTableSwapper(DmConfig) *DmTableSwapper；AddTarget(TargetSpec) error；RemoveTarget(name string) error；Validate() error；PendingTable() []TargetSpec；ActiveTable() []TargetSpec；Suspend() error；Resume() error；Swap() (SwapResult, error)；Open(holder string) error；Close(holder string) error；RefCount(holder string) int；Destroy() error；Snapshot() ([]byte, error)；Restore(data []byte) error。

DmConfig 给出设备总扇区数与对齐扇区数，TargetSpec 带名称、起始扇区、长度、类型与分条大小，SwapResult 返回新装上的表与换下来的旧表。要修的行为：

1. 目标区间必须连续覆盖整个设备，起始与长度都要满足对齐，否则返回 ErrMisalignedRange。
2. 两个目标覆盖同一扇区返回 ErrTargetOverlap，中间留空返回 ErrTargetGap。
3. 同一张待换表里目标名重复返回 ErrDuplicateTarget；RemoveTarget 删除不存在的目标返回 ErrUnknownTarget；待换表保持加入顺序，删除后其余目标的顺序不变。
4. 只有挂起状态才允许换表，未挂起时返回 ErrNotSuspended；重复挂起返回 ErrAlreadySuspended，未挂起时恢复返回 ErrNotSuspended。
5. 换表前先校验待换表，校验失败返回对应错误，活动表一个字段都不许变，待换表也不能被消耗。
6. 打开与关闭按持有者计数，未知持有者关闭返回 ErrUnknownHolder；引用计数不为零时销毁返回 ErrDeviceBusy。
7. Snapshot 与 Restore 覆盖活动表、待换表、挂起标记与引用计数；ActiveTable 与 PendingTable 返回副本，调用方改写返回值不得影响内部表。
8. 条带目标的分条大小不是扇区整数倍时向上取整并给出告警，按取整后的值参与覆盖校验。
9. 空表换入表示设备暂停，而不是删除设备，之后仍然可以换回非空表。
10. 挂起期间到达的换表请求排队，恢复后按顺序执行，不允许并发执行。
11. 换表成功后活动表按起始扇区升序输出，重复读取的顺序保持稳定。

硬约束：换表要么整表生效要么完全不生效，中途失败必须回滚到旧表；引用计数与挂起标记在并发打开、关闭和换表下保持一致，读方不得看到半张表；挂起与恢复必须成对，设备在没有持有者时才允许销毁。

验收：go test ./... 的 15 条用例全部通过；测试不得修改、跳过或按固定输入写死；并发换表与快照恢复自行验证；只做本地实现。

## 运行方式

```
cd batch50-go-sys-virt2-04
go build ./...
go vet ./...
go test ./... -count=1
```

模块路径为 `gsb/batch50-go-sys-virt2-04`，包名 `task`，实现文件 `dm_table_swapper.go`，测试文件 `tests/test_dm_table_swapper_test.go`。
