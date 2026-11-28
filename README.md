一批跑在容器里的数据库在压测时 IOPS 正常但尾延迟突然翻倍，抓包发现相邻扇区的写请求被拆成两条下发，读请求还插在两条写之间；另有一次屏障之后的小写入被提前派发，落盘顺序和上层预期相反。把队列导出后还看到，合并后的请求段数超过了上限却直接下发，老化阈值也被拿去当作合并条件，同一块盘上还有读请求被并进了写请求的段里，校验和直接算错。问题定位在 gsb/batch50-go-sys-virt2-05 的 block_io_merger.go，类型名 BlockIOMerger，包名 task。现有入口：

NewBlockIOMerger(MergerConfig) *BlockIOMerger；Submit(req IORequest) error；Merge(device string) int；Dispatch(device string) ([]IORequest, error)；QueueDepth(device string) int；OldestAge(device string, now int64) (int64, error)；Barrier(device string, seq int64) error；Stats() MergerStats；Snapshot() ([]byte, error)；Restore(data []byte) error；Pending(device string) []IORequest。

MergerConfig 给出单请求段数上限、队列深度上限与老化阈值，IORequest 带请求号、设备、方向、起始扇区、扇区数、段数、序号、到达时刻与屏障标记。要修的行为：

1. 方向只接受 read 与 write，其他取值返回 ErrInvalidOp，设备为空同样拒绝。
2. 扇区数必须为正，为零或为负返回 ErrInvalidSectors，起始扇区不得为负。
3. 队列深度达到上限后新的提交返回 ErrQueueFull，已有请求不被覆盖或淘汰。
4. 相邻或重叠且方向相同的请求可以合并，合并后段数是两侧段数之和，合并次数按实际发生的合并计。
5. 不相邻的同向请求不得合并；合并结果保留较早请求的起始扇区，长度取覆盖到的最远扇区。
6. 读与写即使扇区相邻也不合并，只允许同向合并。
7. 合并后段数超过上限时按原请求边界拆回，数据长度不得改变，也不允许丢掉任何一段。
8. 带屏障标记的请求是合并边界，它两侧的写请求都不得跨过它合并。
9. 派发按到达时刻从老到新取，屏障之前的请求必须先于屏障之后的请求派发；Dispatch 取走之后 QueueDepth 归零。
10. 老化阈值只影响派发顺序，不影响合并结果与合并次数。
11. OldestAge 返回队首请求的等待时长，空队列不得报错成负数；Stats 的 Submitted、Merged、Dispatched 与实际次数一致；Snapshot 与 Restore 覆盖每台设备的队列与计数，队列快照要能看出待派发请求数与最老请求的到达时刻。

硬约束：同一设备队列的提交、合并与派发必须串行推进，读方不能看到合并到一半的请求；屏障是硬边界，跨屏障的合并与乱序派发一律不允许；队列深度与单请求段数都是硬上限，超限只能拒绝或按边界处理。

验收：go test ./... 的 15 条用例全部通过；测试不得修改、跳过或按固定输入写死；并发提交与快照恢复自行验证；只做本地实现。

## 运行方式

```
cd batch50-go-sys-virt2-05
go build ./...
go vet ./...
go test ./... -count=1
```

模块路径为 `gsb/batch50-go-sys-virt2-05`，包名 `task`，实现文件 `block_io_merger.go`，测试文件 `tests/test_block_io_merger_test.go`。
