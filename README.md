值班账号提权后，网关侧出现两头都能写的会话：旧标签页仍能提交修改，新标签页同时也在写，审计日志里只看到同一个用户、两个不同会话标识，分不清哪一次写来自提权前；另有一次改密后旧会话在排空期结束时还能继续读，客服只能让用户手动退出。请在模块 `gsb/batch50-go-safety-auth-04` 的 `session_rotation_fence.go` 中把 `SessionRotationFence` 的会话轮换、只读排空与在途判定理顺，包名 `task`，测试经 `gsb/batch50-go-safety-auth-04` 导入。

关键签名：

```go
NewSessionRotationFence(cfg FenceConfig) *SessionRotationFence
SetNow(now time.Time)
Create(userID string, attrs Attrs) (Session, error)
Rotate(sessionID, reason string) (Session, error)
Authorize(sessionID, op string) (Decision, error)
DrainState(sessionID string) (Drain, error)
CompleteDrain(sessionID string) error
RevokeUser(userID string) int
Lookup(sessionID string) (Session, bool)
ActiveCount(userID string) int
ExpireDrains() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. 用户号为空白返回 `ErrInvalidUser`；每用户活跃会话数受配置硬顶约束，超出返回 `ErrQuotaExceeded`，被拒的创建不得占用名额。
2. `Create` 产出 active 会话，代次从 1 起，创建时刻取注入的当前时刻，角色与提权标记原样保存。
3. `Rotate` 遇到不存在的会话标识返回 `ErrSessionNotFound`，轮换原因为空白返回 `ErrInvalidReason`。
4. `Rotate` 生成新的会话标识与自增代次，新会话为 active 并沿用用户与属性，旧标识立即转入 draining。
5. 旧标识进入只读排空期，写操作一律拒绝并给出 `write_forbidden`；新标识的写操作正常放行。
6. 旧会话在排空期内的读请求仍然放行，但判定结果必须携带旧会话代号，审计能据此还原请求来自哪一代。
7. 排空期结束后旧会话的读也拒绝，且不能被再次激活；`CompleteDrain` 可提前结束排空，效果与到期一致。
8. `CompleteDrain` 对已完成的会话保持幂等，不重复改状态；对不存在的会话返回 `ErrSessionNotFound`。
9. `RevokeUser` 关闭该用户全部活跃与排空会话并返回条数，其他用户的会话不受影响，被撤销的标识不可再判定放行。
10. 同一会话的并发轮换只能产生一个新标识，成功方拿到新会话，其余调用必须观察到同一个新标识，而不是各自新建一条。
11. 轮换在配额边界失败时整体失败，不产生半轮换状态，原会话的排空标记与写权限保持原样，不能出现新旧都不完整的中间态。
12. `DrainState` 报告排空起止时刻、是否只读与是否完成；`Snapshot` 覆盖会话、代次、排空状态与属性，`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot`，恢复后排空中的会话行为与中断前一致。

硬约束：创建、轮换、撤销与排空完成共用同一临界区，配额检查与写入是同一个临界区，并发轮换不得出现双胜或双活；每用户活跃会话数与排空期长度都是硬上限，不能靠无限追加绕过；快照读取原子，恢复要么全成要么全不成。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发轮换与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
