网络设备管理网关上个月留下一串对不上的单子：一包认证被设备重传，计费里就多出一条记录；有人在授权阶段拿另一台设备的共享密钥去凑证明，居然也被放行；一条会话已按工单关闭，几分钟后迟到的计费包又把会话表开了回来。

接入层要求把认证、授权、计费收进一张会话账本，会话号与序号严格配对，正文必须绑在本设备的共享密钥上，落点是 `gsb/batch50-go-safety-auth2-05` 的 `tacacs_session_arbiter.go`，类型 `TacacsSessionArbiter`，包名 `task`。

关键签名：

```go
NewTacacsSessionArbiter(cfg ArbiterConfig) *TacacsSessionArbiter
SetDeviceSecret(device, secret string) error
SetCredential(user, password string) error
Seal(device string, seq uint8, payload string) ([]byte, error)
OpenSession(device, user string) (Session, error)
BindSession(id string) error
Authenticate(seq uint8, body []byte) (Reply, error)
Authorize(seq uint8, cmd Command) (Decision, error)
Account(seq uint8, rec Record) error
CloseSession(reason string) error
SessionState(id string) State
GrantCommand(device, command string, allowed bool) error
AccountingCount(id string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

`ArbiterConfig` 携带 `MaxSessionsPerUser`、`MaxCommandsPerDevice`、`MaxAccountingRecords`；`Session` 携带 `ID`、`Device`、`User`、`Phase`、`NextSeq`；`Reply` 携带 `Seq`、`Status`、`Message`、`Authenticated`；`Command` 携带 `Name`、`Args`、`Proof`；`Decision` 携带 `Seq`、`Allowed`、`Reason`；`Record` 携带 `Task`、`Bytes`；`State` 携带 `ID`、`Device`、`User`、`Phase`、`NextSeq`、`Closed`、`Reason`、`AuthOK`、`Authorized`、`Commands`、`Accounting`。阶段常量是 `PhaseAuthenticating`、`PhaseAuthorizing`、`PhaseAccounting`、`PhaseClosed`，应答状态是 `StatusPass`、`StatusFail`，授权原因取 `ReasonGranted`、`ReasonDefaultDeny`。

处理口径：

1. 设备、用户、共享密钥、口令为空白时分别返回 `ErrInvalidInput` 或 `ErrBlankIdentity`；`OpenSession` 遇到未登记共享密钥的设备报 `ErrUnknownDevice`，遇到未登记口令的用户报 `ErrUnknownUser`。
2. `OpenSession` 建立的会话标识非空、阶段为认证中、首包序号为 1，并绑定到当前连接；同一用户的未关闭会话数受 `MaxSessionsPerUser` 硬顶，超限报 `ErrSessionLimit`；`BindSession` 对不存在的会话报 `ErrSessionNotFound`，对已关闭的会话报 `ErrSessionClosed`，没有绑定会话就发包报 `ErrNoSession`。
3. `Seal` 用共享密钥与序号派生混淆键，正文按字节异或后返回；设备或明文为空白报 `ErrInvalidInput`。`Authenticate` 收到的序号必须等于当前期望序号，否则报 `ErrOutOfSync` 且不得推进序号；正文解不开或结构对不上报 `ErrBodyCorrupt`。
4. 口令不符时返回 `Status` 为 `StatusFail` 的应答而不返回错误，序号照常推进，阶段停在认证中；成功时阶段进入授权中并把 `AuthOK` 置真。
5. 阶段与包类型必须匹配：未完成认证就授权报 `ErrNotAuthenticated`，未完成授权就计费报 `ErrNotAuthorized`，认证阶段重复投递认证包报 `ErrPhaseMismatch`。
6. `Authorize` 的证明必须能被本会话设备的共享密钥打开，打不开按 `ErrSessionMismatch` 拒绝；命令名与报文不一致报 `ErrBodyCorrupt`。授权结论按命令表给出：登记且允许返回 `ReasonGranted`，未登记或显式禁止返回 `ReasonDefaultDeny`；每次授权推进序号并累加 `Commands`。
7. `GrantCommand` 对空白设备或命令报 `ErrInvalidInput`；每设备条目受 `MaxCommandsPerDevice` 硬顶，超限报 `ErrCommandLimit`，更新已有条目不计新增。
8. `Account` 只在计费阶段合法，成功时追加记录并推进序号；缓冲受 `MaxAccountingRecords` 硬顶，超限报 `ErrAccountingFull`，`AccountingCount` 反映已落条数。
9. `CloseSession` 记录关闭原因并置为已关闭，之后任何报文与重复关闭都报 `ErrSessionClosed`；`SessionState` 要能读出阶段、下一序号、关闭标记与原因、认证与授权标记以及两类计数。
10. `Snapshot` 覆盖共享密钥、用户口令、命令表、会话序号与阶段、计数和计费缓冲；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot`；恢复后会话从原序号继续，已关闭的会话不得复活。
11. 同一序号的重传必须返回上次缓存的应答，且不得重复写计费记录。
12. 授权阶段换用另一台设备的共享密钥时按会话不匹配拒绝，不得回落到认证阶段用过的密钥；会话封闭后迟到的计费包不得重新开表，只落一条丢弃审计。

硬约束：同一会话的认证、授权、计费必须串行，序号校验、阶段迁移与计数写入在同一临界区完成，不同会话不得互相阻塞；未关闭会话数、每设备命令条目、每会话计费条数都是硬顶，超出时拒绝而不是覆盖。快照与恢复必须全成或全不成，恢复过程中不得让外部读到半份会话。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定报文写死结果。并发会话、重传幂等和重启恢复请自行构造场景核验，只做本地实现。
