账号入口上线半年后，风控在复盘里翻出三条互相打架的记录：同一个手机号在注册页提示“已注册”，在找回页却安静地发出验证码，谁都能拿这两处提示比对出账号是否存在；被节流的请求返回了另一套文案和另一个响应耗时，攻击者据此就能判断标识真伪；还有一段时间里，登录失败的请求把窗口计数打满，连注册入口都跟着被限流，正常用户完全无法注册。

安全组要求把注册、找回与登录失败三个入口的对外响应收口成同一份裁决，把存在性、节流与锁定都留在内部审计里，落点是 `gsb/batch50-go-safety-auth2-04` 的 `enumeration_response_shield.go`，类型 `EnumerationResponseShield`，包名 `task`。

关键签名：

```go
NewEnumerationResponseShield(cfg ShieldConfig) *EnumerationResponseShield
SetNow(now time.Time)
RegisterIdentifier(identifier string) error
CheckRegister(identifier string) Verdict
RequestReset(identifier string) (Verdict, error)
ObserveLogin(identifier string, ok bool) error
SetLatencyBudget(units int) error
Throttle(identifier string) bool
WindowCount(identifier string) int
Locked(identifier string) bool
AuditTail(n int) []AuditEntry
Snapshot() ([]byte, error)
Restore(data []byte) error
```

`ShieldConfig` 携带 `Window`、`MaxRequestsPerWindow`、`MaxAuditTail`、`BaseWorkUnits`、`MaxWorkUnits`、`MaxLoginFailures`；`Verdict` 携带 `Accepted`、`Status`、`WorkUnits`、`RetryAfterSeconds`；`AuditEntry` 携带 `Identifier`、`Entry`、`Exists`、`Throttled`、`Failures`、`Locked`、`WorkUnits`、`At`，入口名取 `EntryRegister`、`EntryReset`、`EntryLogin`，状态取 `ShieldStatusOK`、`ShieldStatusInvalid`。

处理口径：

1. `RegisterIdentifier` 对空白标识返回 `ErrBlankIdentifier`，同一标识重复登记按幂等成功处理，登记结果只体现在审计的 `Exists` 上。
2. `CheckRegister` 对空白标识返回 `Accepted` 为假、`Status` 为 `ShieldStatusInvalid`、`WorkUnits` 为 0 的裁决；合法标识的裁决为 `Accepted` 真、`Status` 为 `ShieldStatusOK`、`WorkUnits` 等于当前工作量预算、`RetryAfterSeconds` 为 0。
3. `RequestReset` 对空白标识返回 `ErrBlankIdentifier`，合法标识返回与注册入口同形同值的裁决；两个入口都不得用真实睡眠来表达耗时，`WorkUnits` 是唯一对外可见的耗时口径。
4. `SetLatencyBudget` 只接受大于 0 且不超过 `MaxWorkUnits` 的值，越界返回 `ErrLatencyBudget`，设置后新产生的裁决必须按新预算计算。
5. 同一标识的请求按滑动窗口计数，窗口长度取 `Window`；窗口内请求数达到 `MaxRequestsPerWindow` 时 `Throttle` 返回真，窗口滚过之后计数清零、`Throttle` 回到假。
6. `WindowCount` 只统计该标识在当前窗口内的请求数，其他标识的请求不得影响它。
7. `AuditTail` 按时间倒序返回最近的审计条目，最多返回请求条数，且总数受 `MaxAuditTail` 硬顶，超出部分丢弃最旧的一条；请求条数为零或负数时返回空结果，不得返回全部。
8. `ObserveLogin` 记录失败次数，连续失败达到 `MaxLoginFailures` 时该标识进入锁定，`Locked` 返回真，审计条目的 `Failures` 与 `Locked` 要能对上；一次成功登录把失败计数清零并解除锁定。
9. `Snapshot` 要覆盖已登记标识、窗口计数、失败与锁定状态、审计尾部与当前工作量预算；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏现场，恢复后窗口计数、锁定状态和审计尾部都要能继续使用。
10. 已注册与未注册的标识在找回入口必须返回同一结论、同一份工作量单位，存在性只能出现在内部审计里。
11. 节流命中后的对外结论必须与正常路径完全一致，只允许在审计条目上标注节流。
12. 同一标识在注册与找回之间切换时必须共用一份窗口计数，不得各记一套。

硬约束：窗口计数与裁决要在一个临界区内完成，同一标识的并发请求不得丢计数或重复放行；每窗口请求数、窗口时长、锁定时长口径、审计尾部长度与工作量预算都是硬顶，超出时拒绝而不是截断语义。快照与恢复必须全成或全不成，恢复过程中不得让外部读到半份窗口。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发计数、窗口滚动和重启恢复请自行构造场景核验，只做本地实现。
