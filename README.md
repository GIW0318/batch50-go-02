订单服务上线幂等改造后，客服连续收到重复扣款工单：客户在网络超时后用同一个幂等键重试同一笔下单请求，第一次其实已经写入，重试却又完整走了一遍业务流程；同一个键被两个不同请求体复用时也没有任何拦截，后到的请求直接覆盖了先到的结果。值班同学临时回滚后，另一个问题又冒出来：进程重启后已完成的幂等记录全部消失，客户端重试又开始重复执行。落点是模块 `gsb/batch50-go-app-server2-01` 的 `idempotency_key_ledger.go`，类型 `IdempotencyKeyLedger`，包名 `task`，测试经 `gsb/batch50-go-app-server2-01` 导入；要把租户、幂等键、请求指纹、在途与完成状态收成一张可恢复的服务端台账。

关键签名：

```go
NewIdempotencyKeyLedger(cfg LedgerConfig) *IdempotencyKeyLedger
Fingerprint(req Request) (string, error)
Begin(tenant, key string, req Request, now time.Time) (LedgerEntry, error)
Commit(tenant, key string, statusCode int, response []byte, now time.Time) (LedgerEntry, error)
Abort(tenant, key string, now time.Time) error
Get(tenant, key string) (LedgerEntry, bool)
Pending(tenant string) int
Count(tenant string) int
Reap(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Begin` 对空白租户或空白幂等键直接拒绝，分别返回 `ErrBlankTenant` 与 `ErrBlankKey`，被拒绝的请求不得占用键位。
2. 首次 `Begin` 必须登记在途条目，返回非空指纹，`Attempts` 从 1 开始，`StartedAt` 取传入时刻，`Count` 与 `Pending` 都为 1。
3. 同键同指纹的重试不新建条目，`Attempts` 加一并返回同一条在途记录，租户键数保持不变。
4. 指纹按请求方法、路径和请求体计算；请求体为 JSON 时按语义归一，键顺序不同而内容等价仍应判为同一请求。
5. 同键不同指纹一律报 `ErrFingerprintConflict`，原条目的指纹、状态与尝试次数都不得被改写。
6. `Commit` 只对在途条目生效，把状态码与响应正文一次性写入结果快照并转成 `completed`，同时记录完成时刻。
7. 已完成键重复 `Commit` 且结果相同按幂等返回，完成时刻不得变化；结果不同报 `ErrResultConflict`，保留第一次的状态码与正文。
8. `Abort` 只放弃在途条目；对已完成条目报 `ErrNotInFlight`；放弃后同键可按新请求重新登记，尝试次数从 1 重算。
9. `Get` 返回完成条目的结果快照，调用方改写返回的响应字节不得影响内部存储与后续重放。
10. 每租户键数受 `MaxKeysPerTenant` 硬顶，超限报 `ErrKeyLimit`，不得驱逐已有键或让计数越过上限。
11. `Reap` 清理超过保留期的完成条目与超过在途超时的未完成条目并返回清理数量；保留期边界被清理后再次提交同一个键，按新请求处理，不能复用旧结果。
12. `Snapshot` 覆盖在途与完成条目、指纹、尝试次数与时间；`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏现状；重启后从快照恢复的在途键，超时回收只允许一次补偿放行。

硬约束有两类：一是并发与原子性，`Begin`、`Commit`、`Abort`、`Reap` 与快照操作必须串行生效，同一租户同一键的并发提交只能有一个创建者，其余请求要么并入在途条目要么按指纹冲突拒绝，计数不得出现重复占用；二是容量与保留期上限，每租户键数、完成结果保留时长和在途超时都按配置硬顶，超限返回错误而不是静默淘汰。快照恢复必须全成或全不成，恢复后的指纹与状态要和写入前一致。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发重试、保留期清理与重启恢复请自行构造场景核验，只做本地实现，交付源码与运行结果。
