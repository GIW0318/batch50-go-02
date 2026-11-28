周四凌晨的备份窗口刚结束，值班同学发现保留计划把一条仍被增量依赖的全量备份也列进了可删除集合，手工执行后又留下两条断链，业务库的可用恢复点从十二个掉到三个。请在模块 `gsb/batch50-go-infra-sre2-02` 的 `backup_chain_planner.go` 中把 `BackupChainPlanner` 的备份登记、依赖闭包、保留计划与恢复链算清，包名 `task`，测试经 `gsb/batch50-go-infra-sre2-02` 导入。

关键签名：

```go
NewBackupChainPlanner(cfg PlannerConfig) *BackupChainPlanner
Register(b Backup) (string, error)
LinkParent(backupID, parentID string) error
Complete(backupID string, sizeBytes int64) error
PlanRetention(now time.Time) (DeletionPlan, error)
ApplyPlan(plan DeletionPlan) (int, error)
Delete(backupID string) (int, error)
RecoverableChain(restorePointID string) ([]string, error)
Status(backupID string) (BackupStatus, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Register` 要求备份编号非空，空白返回 `ErrBackupIDRequired`；类型只认 `full` 与 `incremental`，其他取值返回 `ErrInvalidKind`；同一编号重复登记幂等返回原编号，不产生第二份记录。
2. `LinkParent` 要求子备份与父备份都已登记，不存在返回 `ErrBackupNotFound`；父备份必须已完成，否则返回 `ErrParentNotCompleted`；只有增量备份能挂父链，全量备份挂父链返回 `ErrInvalidKind`。
3. 链深度从全量算起为 1，超过 `MaxChainDepth` 返回 `ErrChainDepthLimit`；单链备份数超过 `MaxBackupsPerChain` 返回 `ErrChainLengthLimit`；被拒绝的挂链不得改写已有父子关系。
4. `Complete` 记录完成状态与字节数，重复完成保持首次结果不重复计费；所有已完成备份的字节总和超过 `MaxTotalBytes` 时返回 `ErrTotalBytesLimit`，本次完成不得生效。
5. `PlanRetention` 以当前时刻减去 `Retention` 为过期线，只把已完成且早于过期线的备份列入可删除集合；每条链最近一次全量与仍被保留的增量都要保护，计划携带生成代次。
6. `ApplyPlan` 先比对生成代次，代次不一致返回 `ErrStalePlan`；一致时只删除计划内编号并连带处理其增量，返回实际删除条数。
7. `Delete` 删除仍有子增量的增量备份返回 `ErrHasDependents`，不得留下断链；删除全量必须连带删除其全部增量并返回删除总数；编号不存在返回 `ErrBackupNotFound`。
8. `RecoverableChain` 返回从全量到目标恢复点的完整编号列表，顺序由旧到新；链上任一成员缺失或未完成都返回 `ErrUnrecoverable`。
9. 增量备份的父链缺失时标记为不可恢复，返回 `ErrUnrecoverable`，不得自动挂到更早的全量备份上继续参与恢复。
10. 同一恢复点存在多条等价链时选择链更短且时间更新的那条，链长相同再比较末端备份时间。
11. 保留策略要求保留最近一次全量时，它依赖的旧全量即使已经超过过期线也不能删除，必须随保留集合一起留下。
12. `Snapshot` 覆盖备份、父子关系、完成状态、字节数与生成代次；`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot` 且不破坏当前计划，恢复后恢复链仍可重算。

硬约束：保留计划基于调用瞬间的快照，计划生成后新登记的备份不得改变本次结果，执行陈旧计划必须被拒绝；登记、挂链、完成与删除共用同一临界区，父子关系与字节计数不能半更新；链深度、单链备份数与总字节都是硬上限。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发计划与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

在包目录执行：

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-infra-sre2-02`，源码文件为 `backup_chain_planner.go`，包名为 `task`。
