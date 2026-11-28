渗透测试报告里写到，后台的防伪令牌在查询串里被完整带出，另一个接口把同一个令牌复制给了两个不同会话，而 Cookie 的域写成上级域之后把同名的严格域 Cookie 顶掉了；研发复现时还发现同一个会话连续提交同一令牌，日志里被记成了两条不同的复用记录，统计报表因此虚高，谁都说不清到底有几个会话真的被攻破。请在模块 `gsb/batch50-go-safety-vuln2-05` 的 `csrf_token_auditor.go` 中完成 `CsrfTokenAuditor`（包名 `task`，测试经该模块路径导入实现），把令牌熵、会话绑定、复用判定与 Cookie 属性审计收成一条可复核的审计链。

关键签名：

```go
NewCsrfTokenAuditor(cfg AuditConfig) *CsrfTokenAuditor
AddSample(s Sample) error
SampleCount() int
Entropy(sess SessionID) int
EntropyTier(sess SessionID) string
CheckBinding(token string, sess SessionID) error
CheckReuse(tokens []TokenUse) []Finding
CheckCookie(s Sample) []Finding
PlanSessions(ids []SessionID) ([]SessionID, []SessionID)
Report() Report
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddSample` 的会话标识或令牌为空白分别返回 `ErrBlankSession`、`ErrBlankToken`；样本总数受 `MaxSamples` 硬顶约束，超限返回 `ErrSampleLimit`，已有样本不变。
2. 同一会话重复提交样本按幂等处理，保留首次样本，`SampleCount` 不递增。
3. `Entropy` 按令牌长度与字符集类别折算位数：类别取小写、大写、数字、符号四类的合计规模，每字符位数取下整的对数，再乘长度；纯重复单一字符的令牌位数按零计。
4. `EntropyTier` 按位数分档，低于 `MinEntropyBits` 的为 weak，介于其与强档门槛之间的为 medium，其余为 strong。
5. `CheckBinding` 对未登记的会话返回 `ErrUnknownSession`，令牌与会话样本不一致返回 `ErrBindingMismatch`，一致时返回成功。
6. `CheckReuse` 对同一会话内重复提交同一令牌按重放记录，同一会话只记一条，不重复计入复用计数。
7. 同一令牌出现在两个不同会话里按跨会话复用判最高档，即使两个会话属于同一用户也不降档。
8. `CheckCookie` 检查同站策略、安全属性与仅 HTTP 标记：`SameSite` 为 None 却缺少安全属性按策略失效记录，缺少仅 HTTP 标记单独记录，其余属性齐全的样例不产出条目。
9. 域写成上级域的 Cookie 覆盖同名严格域 Cookie 时按失效处理，两个 Cookie 都要出现在证据里。
10. 令牌只出现在查询串而未出现在表单体里时按泄露记录，且不重复计入复用计数。
11. `PlanSessions` 按 `MaxSamples` 把待审计会话切成已覆盖与未覆盖两段，顺序保持输入顺序；未覆盖会话在报告中如实列出。
12. `Snapshot` 覆盖样本、计数与已产出结论；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot`，恢复后 `Report` 的样本数与结论数与恢复前一致。

硬约束：样本登记与审计并发时，单次审计只看到登记完成前后的完整样本集合，不得出现样本已计入而令牌尚不可查的中间态；样本预算与样本总数都是硬边界，超限只拒绝新样本，不允许靠扩容绕过；同一会话重复审计必须幂等，结论条数不随重跑次数增长。并发、预算与恢复请自行构造场景核验。

验收：在包目录执行 `go test ./...`，现有用例应全部通过；不得修改测试、跳过用例或按固定输入写死结论。只做本地实现。
