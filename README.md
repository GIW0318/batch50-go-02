周五晚高峰，邮件出口网关的一次例行发布后，安全组连着收到三条互相矛盾的告警：一批外发会话在对端没有宣告 STARTTLS 的情况下照样把口令发了出去；另一条会话的证书链校验通过，可证书上的主机名和 EHLO 域名对不上，网关仍然接受了升级；还有一个已登录账号沿用了升级前的旧能力表，绕过了升级后本应重新协商的准入判断。值班同学回滚后发现统计口径也乱了：重启前的拒收记录全部归零，会话数、命令数和收件人计数各自从头开始，对不上工单。

改动落在模块 `gsb/batch50-go-safety-netfix-01` 的 `smtp_starttls_guard.go`，类型 `SmtpStartTlsGuard`，包名 `task`，只使用标准库。关键签名：

```go
NewSmtpStartTlsGuard(cfg Config) *SmtpStartTlsGuard
Config.Validate() error
Ehlo(sessionID, host string, caps []string) error
StartTls(sessionID string, cert []byte) error
Auth(sessionID, user, pass string) error
Relay(sessionID, from string, rcpt []string) error
Close(sessionID string) error
Session(sessionID string) (SessionState, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
Stats() Stats
ParseCertChain(data []byte) ([]CertLink, error)
```

处理口径：

一、上限配置必须自洽：会话数、单会话命令数、单封收件数任一非正，或受信签发者名单为空，校验时按 ErrInvalidConfig 拒绝。

二、EHLO 是会话的唯一入口：会话号或域名空白分别返回 ErrBlankSessionID 与 ErrBlankHost；会话总数超限返回 ErrSessionLimit；同一会话命令数超限返回 ErrCommandLimit；每成功一条命令计数加一。

三、能力表按空白归一：逐项去首尾空白、转大写、去重、按升序保存，`auth plain` 视为一项能力；同时记下 EHLO 域名和明文状态。

四、在 EHLO 之前调用 STARTTLS、AUTH 或 RELAY 一律返回 ErrNoEhlo，不能默认放行；被拒绝的命令不得改写已有计数与会话状态。

五、STARTTLS 只在对端宣告过 STARTTLS 能力时可用。对端没有宣告时，必须按策略拒绝本次升级并把会话标记为不可用，不得静默退回明文继续收信。

六、证书材料按行给出，每行三列以竖线分隔：subject、issuer、SAN 列表；首行是叶证书，后续每行是上一张的签发者。链不连续、末行 issuer 不在受信名单，返回 ErrCertChainInvalid；列数不足或内容为空返回 ErrBadCertBlob。

七、链可信不等于可用：叶证书的 SAN 必须覆盖 EHLO 域名，比较忽略大小写，通配符只匹配一级标签；域名不符返回 ErrCertHostMismatch，会话保持明文，不得升级。

八、升级成功后要清空升级前的能力表，后续 AUTH 与 RELAY 只认升级后重新 EHLO 得到的能力，旧能力不能继续放行；已升级会话再次升级按 ErrAlreadyUpgraded 拒绝。

九、AUTH 要求会话已升级，否则返回 ErrTlsRequired；当前能力不含 AUTH 返回 ErrCapabilityMissing；口令错误返回 ErrAuthFailed，成功后记录账号，重复认证返回 ErrAlreadyAuthed。

十、RELAY 要求会话已认证，否则返回 ErrAuthRequired；发件人为空返回 ErrBlankSender；收件人含回车换行、竖线、反引号或包含 `..` 的路径片段一律返回 ErrBadRecipient；单封收件人超过上限返回 ErrRecipientLimit，整封拒收，不增加消息数与收件人计数。

十一、CLOSE 关闭会话后，该会话的任何命令返回 ErrSessionClosed；未知会话返回 ErrSessionNotFound；重复关闭按幂等成功处理，不重复扣减活跃会话数。

十二、快照覆盖会话、能力、升级状态、账号、命令与收件人计数以及汇总统计；恢复后计数继续累加；损坏数据返回 ErrBadSnapshot，且不得破坏当前会话。

硬约束：同一会话的命令判定与计数、会话建立与上限检查必须在同一临界区完成，并发 EHLO 不得让活跃会话数越过上限，也不能出现计数丢失；关闭、升级与整封拒收按幂等和顺序处理，重复调用不改变结果；会话数、命令数与单封收件数都是硬上限，不允许靠追加记录绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改用例、跳过或按固定输入写死结果；并发与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
