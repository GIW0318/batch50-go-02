周四凌晨，一台应用主机上的进程连续崩溃，值班同事却发现同一批进程有的留下完整核心文件、有的什么都没留：设置了特权位的守护进程在配置里被显式改回可转储，依旧按最严格策略被拒绝；配置了管道处理器的服务，处理器在中途退出后工单仍被标成已转储；另一个租户的卷宗写到一半磁盘报错，配额却没有退回，后续正常转储全部失败。请在模块 `gsb/batch50-go-safety-sys2-03` 的 `coredump_policy_arbiter.go` 中完善 `CoredumpPolicyArbiter`（包名 `task`，测试经 `gsb/batch50-go-safety-sys2-03` 导入实现），把转储判定、命名、配额与保留清理收成一套可恢复的台账。

关键签名：

```go
NewCoredumpPolicyArbiter(limits Limits) *CoredumpPolicyArbiter
SetNow(now time.Time)
SetPattern(pattern string) error
SetUmask(mask int) error
Track(proc ProcInfo) error
Exec(pid int, creds Credentials) (ProcInfo, error)
Evaluate(proc ProcInfo) Decision
ComposeName(proc ProcInfo, now time.Time) (string, error)
Reserve(tenant string, size int64) (Ticket, error)
Commit(ticket Ticket, written int64) error
Abort(ticket Ticket) error
Sweep(now time.Time) int
Dumps(tenant string) []DumpRecord
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 进程号非正、租户为空白必须在登记前拒绝；未登记的进程执行换映像返回进程未找到，不得凭空生成记录。
2. 有效身份与真实身份不一致，或能力集非零的进程默认不转储，判定理由必须落在特权上。
3. 可转储标志在换映像后按新凭证重算：换成特权映像后立即失效，即使调用方把标志显式改回也不得放行。
4. 核心大小上限为零的进程不转储；管道处理器只接收核心流，判定不得给出文件路径与文件模式。
5. 管道处理器的读取端提前关闭时按截断记录，不判转储成功，卷宗状态与审计里都要留下截断标记。
6. 文件转储以真实用户为属主，基础权限 0666 按掩码收敛；掩码超出 0..0777 必须拒绝，默认掩码为 0077。
7. 命名模板支持 %p 进程号、%t 时间戳、%u 真实用户与 %% 字面量，未知占位符与空模板拒绝；模板长度受 `MaxPatternLen` 限制。
8. 同名卷宗按时间戳与进程号去重，重复命名追加递增后缀，已有名字不得被覆盖。
9. 预留时单卷宗不得超过 `MaxDumpSize`，租户未结算量加新预留不得超过 `MaxTenantBytes`；超限请求不得留下票据或改动已有账目。
10. 提交必须使用未结算票据，结算字节数要与预留一致；未知票据与已结算票据分别返回不同错误。
11. 写盘中途失败按中止处理：不留半份卷宗，配额全额退回，租户可以马上重新预留。每租户保留份数受 `MaxRetained` 限制，超出时按最老优先清理，`Sweep` 返回清理数量。
12. `Snapshot` 覆盖模板、掩码、进程、票据、卷宗与租户用量；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前有效状态。

并发与容量约束：同一租户的预留、配额判定与票据落账必须在一个临界区内完成，不能先检查后写入；提交与中止要原子地改动卷宗和配额；快照恢复全成或全不成；单卷宗、单租户总量与保留份数三道上限都不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定进程号写死结果。并发预留、管道截断与重启恢复请自行构造场景核验，只做本地实现。
