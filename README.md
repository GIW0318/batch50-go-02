口令参数升到第三代后，安全组要求老用户在下次登录时顺手重算，结果登录高峰把认证集群拖到超时；更麻烦的是，有用户在同一分钟内连续登录三次，凭据版本一会新一会旧，客服查到的摘要有三份，谁也说不清哪一份还在生效；参数回滚后，新注册的账号又写回了被回滚的旧版本。请在模块 `gsb/batch50-go-safety-auth-05` 的 `credential_rehash_planner.go` 中把 `CredentialRehashPlanner` 的版本阶梯、登录期迁移预算与票据状态理顺，包名 `task`，测试经 `gsb/batch50-go-safety-auth-05` 导入。

关键签名：

```go
NewCredentialRehashPlanner(cfg PlannerConfig) *CredentialRehashPlanner
SetNow(now time.Time)
RegisterPolicy(version int, params Params) error
CurrentVersion() int
RollbackPolicy(version int) error
Enroll(userID, fingerprint string, version int) error
Credential(userID string) (Credential, bool)
Plan(userID string) (RehashPlan, error)
BeginRehash(userID string) (Ticket, error)
CommitRehash(ticketID, fingerprint string, version int) error
AbortRehash(ticketID string) error
TicketState(ticketID string) (Ticket, bool)
Budget(userID string) (BudgetState, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. 版本号非正返回 `ErrInvalidVersion`；同一版本重复登记返回 `ErrPolicyExists`，被拒绝的登记不得改写阶梯。
2. 新版本必须高于当前最高版本，回退返回 `ErrVersionRegression`；新版本参数在迭代次数与内存两块上都不能弱于前一代，否则返回 `ErrPolicyWeaker`。
3. `CurrentVersion` 返回已登记的最高版本；未登记任何版本时为零值，后续登记从该值继续比较。
4. `Enroll` 只接受已登记版本，未知版本返回 `ErrUnknownVersion`；指纹为空白返回 `ErrInvalidFingerprint`，凭据记录带用户、指纹、版本与登记时刻。
5. `Plan` 对落后于当前版本的凭据给出 `Needed` 为真、来源版本与目标版本；预算耗尽时计划仍要返回，只把 `Queued` 置真，不能报错。
6. 同一用户同时只允许一个在途重算票据，第二次 `BeginRehash` 返回 `ErrConcurrentRehash`；票据带用户、来源版本、目标版本、开启时刻与 open 状态。
7. `CommitRehash` 只接受 open 票据，写回新指纹与目标版本并消耗该用户一次预算；已关闭票据再次提交返回 `ErrTicketClosed`，票据不存在返回 `ErrTicketNotFound`。
8. `AbortRehash` 把票据置为 aborted，旧凭据与旧指纹保持不变，且不消耗迁移预算；中断后预算仍可用于后续尝试。
9. 已是最新版本的凭据再次上报，不消耗迁移预算，也不产生重算票据，计划里 `Needed` 为假。
10. 回滚某版本后，新登记必须落在回滚后仍允许的最低版本上，已迁移到被回滚版本的凭据仍可验证，不能被清空或降级。
11. 迁移中途中断后按同一票据重试要幂等，同样只写出一份凭据摘要，不能出现两份并存的版本记录。

硬约束：同一用户的计划、开启票据与提交共用同一临界区，并发提交只有一个成功，失败方不得消耗预算；每用户每个时间窗的迁移次数与在途票据数都是硬上限，超出只排队不失败；`Snapshot` 覆盖版本阶梯、凭据、票据与预算窗口，`Restore` 整份替换且损坏载荷返回 `ErrBadSnapshot`，恢复后票据与预算继续有效。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发重算与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
