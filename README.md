某容器平台的镜像层缓存连续两次告警：同一个稀疏卷被两个容器同时写入后，宿主机上的磁盘占用从 2GB 跳到 21GB，容器重启又读回了旧数据；运维在一条快照链上删掉中间快照后，保留下来的快照读出的扇区和删除前不一致，整台虚拟机恢复也因此失败。清理现场时还发现，全零的大块写入把簇配额吃光，真正有数据的卷反而分配不到簇。排查范围收敛到虚拟机磁盘镜像的簇分配与写时复制链，改动点为 gsb/batch50-go-sys-virt2-01 的 sparse_disk_allocator.go，类型名 SparseDiskAllocator，包名 task。现有入口如下：

NewSparseDiskAllocator(DiskConfig) *SparseDiskAllocator；Create(sizeBytes int64) error；Write(offset int64, data []byte) error；Read(offset int64, length int) ([]byte, error)；Snapshot(name string) error；DropSnapshot(name string) error；Restore(name string) error；RefCount(cluster int) int；Capacity() (int, int)；Trim(offset, length int64) (int, error)；SnapshotNames() []string；UsedBytes() int64。

DiskConfig 只有两个字段：ClusterSize 是单簇字节数，MaxClusters 是整卷允许分配的簇上限；ClusterSize 常量取 4096，所有偏移与长度都按传入的簇大小对齐。错误统一用导出的 Err 变量给出。要修的行为：

1. Create 只登记逻辑容量，初始不分配任何簇；Capacity 返回已分配簇数与上限，UsedBytes 初始为零。
2. 写未分配簇时新分配一簇并把引用计数置 1；写已被快照共享的簇必须先复制出新簇再改写，原簇内容保持不变。
3. 读空洞返回等长全零，读已写区域原样返回写入内容，跨簇读取按扇区顺序拼接。
4. 写入区间越过逻辑容量返回 ErrOutOfRange，返回前不得改动任何已有簇的内容。
5. 分配簇数超过 MaxClusters 返回 ErrClusterLimit，已分配计数与原有数据同时保持不变。
6. 一次写入跨多个簇时按簇边界拆开分配，读回内容与写入逐字节一致，簇内偏移正确。
7. Snapshot 让全部已分配簇的引用计数加一，DropSnapshot 减一并立即回收归零的簇；SnapshotNames 按名字升序返回，与创建先后无关。
8. 删除不存在的快照返回 ErrUnknownSnapshot，同名快照重复删除同样报错，其他快照不受影响。
9. Restore 把数据视图恢复到指定快照的内容，恢复后每个簇的引用关系与容量计数都要一致。
10. Trim 释放区间覆盖的簇并返回释放个数，被快照引用的簇只减引用不立即回收；区间只覆盖部分簇时其余数据保持可读。
11. 全零写入不分配簇而记为空洞，既不消耗配额，也不增加引用计数。
12. 同一簇被多个快照共享时只复制一次；Trim 丢弃整段之后簇号可以复用，但旧快照读到的仍然是旧数据。

硬约束：簇分配与引用计数在并发写入下必须保持一致，同一簇在同一时刻只能由一个写入者完成分配或复制；容量上限是硬边界，任何超限写入都要在改动数据之前被拒绝，不能先写后回滚；快照恢复后继续读写不得看到半新半旧的内容，恢复期间到达的写入要么整体落在旧视图，要么整体落在新视图。

验收：go test ./... 的 15 条用例全部通过；测试不得修改、跳过或按固定输入写死；并发写入与快照恢复自行验证；只做本地实现，交付源码与跑测记录。

## 运行方式

```
cd batch50-go-sys-virt2-01
go build ./...
go vet ./...
go test ./... -count=1
```

模块路径为 `gsb/batch50-go-sys-virt2-01`，包名 `task`，实现文件 `sparse_disk_allocator.go`，测试文件 `tests/test_sparse_disk_allocator_test.go`。
