周二下午，运维在跳板机上排查一批无法输入的会话：某个同事的终端被别人接管，值班同学以为同属主之间天然可以互相输入，没有申请授权就直接写入；一张注入票据过了窗口期，终端还在，脚本却继续往旧伪终端里灌命令；还有一台机器的属主会话崩溃后，终端立刻被分配给新会话，旧会话的残留数据串到了新用户屏上。请在模块 `gsb/batch50-go-safety-sys2-05` 的 `pty_injection_arbiter.go` 中完善 `PtyInjectionArbiter`（包名 `task`，测试经 `gsb/batch50-go-safety-sys2-05` 导入实现），把终端所有权、注入授权与待回收清理收成一套可恢复的台账。

关键签名：

```go
NewPtyInjectionArbiter(limits Limits) *PtyInjectionArbiter
SetNow(now time.Time)
SetSession(session string)
Allocate(owner string) (PTY, error)
Attach(ptyID, session string) error
EndSession(session string) []string
GrantInject(ptyID, to string, ttl time.Duration) (Ticket, error)
RevokeInject(ticket string) error
CanInject(ptyID, from string) bool
Write(ptyID string, data []byte) (int, error)
Release(ptyID string) error
PTYInfo(ptyID string) (PTY, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 属主为空白必须在分配前拒绝；每用户存活伪终端数受 `MaxPTYPerUser` 限制，超限不得留下半条分配记录。
2. 分配返回非空标识与属主，初始状态为 active；同一用户多次分配得到互不相同的标识。
3. 控制终端只能由一个会话持有；同一会话重复挂接按幂等成功，另一个会话挂接返回会话占用；未知终端与已释放终端分别拒绝。
4. 向终端写入必须由当前会话发起：持有会话可以直接写入，其他会话只有持有有效注入票据才允许，否则返回未授权；未挂接或已释放的终端一律拒绝。
5. 单次写入字节数受 `MaxWriteBytes` 限制，超限整次拒绝，不能截断后写入一部分。
6. 注入票据绑定终端与会话，票据到期或撤销后终端仍在，但注入按拒绝处理。
7. 同一属主的两个会话之间注入也要显式授权，不能因为属主相同就放行。
8. 票据时长必须为正且不超过 `MaxTicketTTL`；每终端有效票据数受 `MaxTicketsPerPTY` 限制，超限请求不得留下票据。
9. 属主会话崩溃后终端进入待回收态，不再接受新的挂接，也不立即分配给新会话，必须等待回收完成后才能重新使用。
10. 释放终端后其票据全部失效，重复释放按幂等成功；未知终端返回不存在。
11. `Snapshot` 必须覆盖终端、持有会话、票据、待回收状态与时钟；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前有效状态。

并发与容量约束：分配计数、挂接绑定、票据发放与释放必须在一个临界区内完成；待回收状态的迁移不能与新的分配交错；每用户终端数、每终端票据数与单次写入字节数三道上限不能靠重试绕过；快照恢复全成或全不成。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发写入、票据到期与重启恢复请自行构造场景核验，只做本地实现。
