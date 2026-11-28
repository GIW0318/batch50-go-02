周五下午，对象存储运维按批次导入第三方归档，解包脚本刚跑完，安全组就在主机上发现多出一份计划任务脚本：归档清单里写着普通日志路径，实际落盘却跳到了根目录之外；同一次导入里还有一条符号链接指向另一条符号链接，审计结论给的是放行，事后复核才看出问题。另一个投诉来自容量侧：一份压缩包解压后把临时盘写满，而清单上看不出异常。现在把解包前的清单审计收口到模块 `gsb/batch50-go-safety-vuln-01` 的 `archive_traversal_auditor.go`，类型 `ArchiveTraversalAuditor`，包名 `task`，按归档逐条给出结论，整包超预算时必须拒绝而不是放行一半。

关键签名保持：

```go
NewArchiveTraversalAuditor(defaults Budget) *ArchiveTraversalAuditor
OpenArchive(id string, entries []Entry, limits Limits) error
Normalize(name string) (string, error)
Check(entry Entry) (Verdict, error)
Audit() (Report, error)
Explain(name string) (Reason, error)
SetBudget(b Budget) error
Commit(plan []string) error
Sweep() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 归档标识为空白、清单为空时直接拒绝；条数、累计解压字节、累计解压字节与归档字节之比三项都要在装载阶段核完，任一项越界整包拒绝，不得留下已装载的部分状态。
2. 条目名先按点段和重复分隔符归一：`.` 与空段丢弃，`..` 允许在根目录内回退；回退越过根目录报 `ErrTraversal`；绝对路径、盘符、反斜杠、末尾点段一律报 `ErrBadName`。
3. `Normalize` 只做词法归一，不触碰磁盘；`Check` 返回 `Verdict`，带归一后的名字、放行标记和 `Reason`，干净普通文件为 `ReasonOK`，且不得改写调用方传入的条目。
4. 符号链接目标同样参与逃逸判定：绝对目标、盘符目标、反斜杠目标和越出根目录的相对目标都按 `ReasonSymlinkEscape` 拒绝；目标指向归档内另一条符号链接时按逃逸风险拒绝，不再跟随第二层。
5. 完全重复的条目名只按首次声明裁定，后一条既不占字节预算，也不产生第二条结论，更不得覆盖首条的放行结果。
6. 压缩比熔断按累计解压字节与归档字节之比计算，接近阈值但未超过时仍放行；归档字节为零或为负的条目按超预算处理。
7. `Audit` 按归一后的条目名稳定排序，给出放行数、拒绝数、累计解压字节与整体压缩比；同一归档重复审计必须返回同一份结论，不能累加计数。
8. `Commit` 只接受已审计归档，空计划报 `ErrBadPlan`，计划里出现未放行或未声明的条目报 `ErrUnknownEntry`；成功后再次提交报 `ErrAlreadyCommitted`。
9. 同一归档的审计与提交必须串行裁决；并发提交只能有一个赢家，其余必须拿到 `ErrAlreadyCommitted`，不能出现两次成功。
10. `Sweep` 清掉已提交的归档并返回清理条数；`Explain` 返回某条目的 `Reason`，未审计报 `ErrNotAudited`，条目不存在报 `ErrUnknownEntry`。
11. `Snapshot` 覆盖归档清单、审计结论、提交标记与预算，`Restore` 整份替换；损坏数据报 `ErrBadSnapshot`，且不得破坏当前可用状态，恢复后审计与说明仍可查到原结论。

硬约束：装载、审计、提交共享同一把锁，预算核对与写入是一个临界区；条数、字节与压缩比三类上限同时生效，不能靠追加条目绕过；快照恢复全成或全不成。验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定名字写死；并发与恢复场景自行验证，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-safety-vuln-01`，源码文件是 `archive_traversal_auditor.go`，测试位于 `tests/test_archive_traversal_auditor_test.go`，包名均为 `task`。只使用标准库。
