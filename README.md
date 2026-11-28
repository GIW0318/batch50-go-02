代理集群扩容后，客服收到一批“口令明明正确却被拒绝”的工单，日志里只留下统一的失败码，运维无法区分是用户不存在还是口令错误；另一批用户开了 UDP 关联后客户端更换源地址，转发时断时续，租约却始终不释放；还有客户端反复发送关闭请求，把同一关联的配额扣了多次，后来正常建连一直提示配额不足。审计还发现超过长度上限的域名被截断后继续解析，目标被静默改写。

落点是 gsb/batch50-go-safety-net2-04 的 socks5_association_ledger.go，类型 Socks5AssociationLedger，包名 task，测试经 gsb/batch50-go-safety-net2-04 导入。

关键签名：

```go
NewSocks5AssociationLedger(cfg LedgerConfig) *Socks5AssociationLedger
SetNow(now time.Time)
Greet(methods []byte) (Method, error)
Authenticate(user, pass string) error
Connect(addr Addr) (Assoc, error)
AssociateUDP(addr Addr) (Assoc, error)
Forward(assocID string, pkt []byte) error
Close(assocID string) error
State(assocID string) AssocState
Reap(now time.Time) int
Stats() LedgerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. Greet 只在客户端提供的方法里选择：无认证优先，其次用户名口令；两者都不支持或列表为空时返回 ErrNoAcceptableMethod。
2. 需要认证的实例在未选中用户名口令时调用 Authenticate 返回 ErrHandshakeOrder，不得跳过协商直接认证。
3. 未知用户与错误口令都返回同一个 ErrAuthRejected，对外不暴露具体原因，避免账号枚举。
4. Connect 与 AssociateUDP 要求已完成协商与认证；地址类型只接受 IPv4、域名与 IPv6，空主机返回 ErrAddressInvalid，未知类型返回 ErrAddressType。
5. 域名超过长度上限时按地址类型错误拒绝，不截断后继续解析，也不建立关联。
6. 每用户活跃关联数按配置硬顶，超限返回 ErrAssociationLimit，且不留下半建关联或占用的配额。
7. AssociateUDP 绑定客户端声明的源地址并建立租约，租约到期前可以转发；连接与 UDP 关联分别建账。
8. UDP 关联在客户端源地址变化后暂停转发但仍保留租约，直到显式关闭或到期。
9. Forward 对非 UDP 关联返回 ErrNotUDPAssociation，未知关联返回 ErrAssocNotFound，过期关联返回 ErrAssocExpired；每关联不同目标数受上限约束。
10. Close 未知关联返回 ErrAssocNotFound；同一关联重复关闭只释放一次配额，第二次仍返回成功。
11. Reap 回收到期关联并返回数量，关闭后状态为 closed，配额随之释放；未到期关联不受影响。
12. 快照覆盖关联、UDP 目标集合、租约与统计；Restore 整份替换，损坏载荷返回 ErrBadSnapshot 且保留原状态。

并发与原子约束：Greet、Authenticate、Connect、AssociateUDP、Forward、Close、Reap、Snapshot 与 Restore 在同一把锁下串行；容量检查、关联建账与配额扣减是一个临界区，同一用户的并发建连不得超卖配额，重复关闭不得重复扣减。

容量与顺序约束：每用户关联数、每关联 UDP 目标数与租约时长按配置硬顶；协商必须先于认证，认证必须先于建连，关闭后不得再转发。

验收：在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发、重启恢复与边界场景请自行构造核验，只做本地实现。
