月初一次磁盘告警后，运维把日志轮转从按天改成按大小，第二天审计发现两件事：`/var/log/app` 下多出一个指向系统目录的符号链接被当成了当前日志，另一个节点的轮转把还在写的文件改名后新建文件失败，旧日志被留成了孤儿。同时保留策略只顾份数，把总字节预算撑爆，磁盘又满了。安全评审要求轮转链路每一步都可校验、可恢复。请在模块 `gsb/batch50-go-safety-sys-03` 的 `log_rotation_fence.go` 中完善 `LogRotationFence`，包名 `task`，测试经 `gsb/batch50-go-safety-sys-03` 导入。

关键签名：

```go
NewLogRotationFence(cfg FenceConfig) *LogRotationFence
Register(name, path string, policy Policy) error
Plan(name string, size int64, now time.Time) (RotationPlan, error)
Validate(name string, meta FileMeta) error
Commit(name string, plan RotationPlan) error
Retention(name string) []string
Reopen(name string) error
History(name string) []string
Current(name string) string
List() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Register` 校验名称与路径，名称为空、路径为空或含 `..`、`MaxBytes` 非正、`MaxFiles` 小于 1 都拒绝；同名重复登记返回 `ErrDuplicateTarget`，登记总数受 `MaxTargets` 硬顶限制。
2. `Plan` 对未登记目标返回 `ErrUnknownTarget`；当前字节数低于 `MaxBytes` 返回 `ErrNotDue`，既不生成计划也不推进序号。
3. 达到阈值时计划从当前路径指向 `<path>.<序号>`，序号为已提交序号加一，`At` 原样保留传入时间；未提交前重复 `Plan` 序号不变。
4. `Validate` 对符号链接返回 `ErrSymlinkTarget`，对父目录被替换返回 `ErrParentReplaced`，权限位与登记策略不符返回 `ErrModeMismatch`，属主或属组不符返回 `ErrOwnerMismatch`。
5. `Commit` 只接受序号和起始路径都与当前状态匹配的计划，否则返回 `ErrStalePlan`；提交成功后轮转文件进入历史、序号推进、目标进入等待重开状态。
6. 等待重开期间 `Current` 返回刚轮转出的文件，`Reopen` 成功后退回基础路径；没有等待状态时 `Reopen` 返回 `ErrNoPendingRotation`。
7. 新文件必须继承旧文件的属主与权限位；属主设置失败时整次轮转失败，不得留下已经创建的新文件，旧文件保持为当前日志。
8. 保留策略同时受份数与总字节约束，按更严格的一方裁剪，当前文件不占份数额度，`Retention` 返回需要保留的轮转文件名。
9. 新文件创建或元数据设置失败要清理半成品，历史与序号回到提交前状态，不能出现缺号的轮转链。
10. 轮转与重开之间进程中断后，`Restore` 以序号最大且校验通过的文件为当前日志，半成品文件不得被当成当前日志。
11. `History` 按序号升序返回已轮转文件，`List` 返回登记名称的有序列表。
12. `Snapshot` 覆盖每个目标的策略、当前路径、序号、等待状态与历史；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

并发与原子约束：`Plan` 与 `Commit` 并发时同一目标只允许一个计划提交成功，另一个必须拿到 `ErrStalePlan`；`Snapshot` 只能读到整份已提交状态，不能看到历史已追加而序号未推进的中间态。属主继承、半成品清理与序号推进由同一次提交承担，任何一步失败整体回退。容量约束同时覆盖登记目标数、单目标保留份数和总字节预算，超限按更严格预算裁剪而不是无限保留。快照恢复必须全成或全不成。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定路径写死结果。并发提交与中断恢复请自行构造场景核验，只做本地实现。
