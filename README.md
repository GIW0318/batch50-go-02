周二凌晨做数据库快照，两个备份进程同时打开同一个数据文件：一个要独占尾部区间，另一个只要共享头部区间，结果两边都报告加锁成功，文件尾部被写穿。事后排查还发现，共享锁升级独占失败后原锁被顺手释放，孤儿进程留下的锁没人回收，等待图里已经成环却没有任何告警。请在模块 `gsb/batch50-go-safety-sys-04` 的 `file_lock_arbiter.go` 中完善 `FileLockArbiter`，包名 `task`，测试经 `gsb/batch50-go-safety-sys-04` 导入。

关键签名：

```go
NewFileLockArbiter(cfg LockConfig) *FileLockArbiter
Open(owner, path string) (Handle, error)
Acquire(handle Handle, start, length int64, mode Mode) (Lease, error)
Release(leaseID string) error
Upgrade(leaseID string) (Lease, error)
Downgrade(leaseID string) (Lease, error)
Query(path string) []Range
WaitFor(leaseID, blockedBy string) error
DetectDeadlock() []Cycle
Reap(owner string) int
Leases(owner string) []Lease
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 锁区间按半开区间 `[start, start+length)` 表示，`start` 或 `length` 为负返回 `ErrBadRange`；长度为 0 表示一直到文件末尾，与显式给出超大长度在冲突判定中等价。
2. `Open` 要求属主与路径非空，否则分别返回 `ErrBadOwner` 与 `ErrBadPath`；同一属主对同一路径重复打开返回同一个句柄。
3. `Acquire` 在无冲突时返回非空租约，租约记录属主、路径、起点、长度与模式；同一持有者对完全相同范围重复申请按幂等返回原租约，不新增区间计数。
4. 共享锁之间可在重叠区间共存，共享与独占、独占与独占重叠时返回 `ErrConflict` 并保持既有租约不变。
5. `Release` 只释放指定租约，未知标识返回 `ErrUnknownLease`；释放后对应区间立即从查询结果消失。
6. `Upgrade` 把共享租约升为独占，必须等待所有冲突持有者释放；存在冲突时返回 `ErrConflict`，升级失败后原共享锁必须保持有效，不能因失败的升级请求被释放。
7. `Downgrade` 把独占租约降为共享并返回租约，未知标识返回 `ErrUnknownLease`，降级不改变起点与长度。
8. `Query` 返回指定路径上当前生效的区间，按起点升序；同一属主相同模式下相邻或重叠的区间合并成一段。
9. `WaitFor` 登记一条等待边，两个租约互相等待时 `DetectDeadlock` 返回完整环；环内标识按到达顺序给出，不能只报一条边。
10. `Reap` 按持有者整组释放其全部租约并返回释放条数，不得影响其他持有者在重叠范围上的锁；未知属主返回 0。
11. 单文件区间数与等待队列长度受 `MaxRangesPerFile`、`MaxWaitQueue` 硬顶限制，超限返回 `ErrTooManyRanges` 或 `ErrWaitQueueFull`，不能静默淘汰旧条目。
12. `Snapshot` 覆盖句柄、租约、等待图与上限配置；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

并发与原子约束：同一路径上的申请、释放与升级共用一个临界区，`Query` 只能看到整份提交前或整份提交后的区间表，不能读到只登记了一半的租约；同一属主并发申请相同范围只允许产生一份租约，不能出现跨属主的锁串用。等待图推进与死锁检测要互斥，检测期间新到的等待边不能被吞掉。容量约束覆盖单文件区间数、等待队列长度与租约总数，超限一律拒绝而不是裁剪。快照恢复必须全成或全不成。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定区间写死结果。并发申请、升级失败与重启恢复请自行构造场景核验，只做本地实现。
