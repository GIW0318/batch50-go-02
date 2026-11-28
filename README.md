联合登录切换到第二家签发方后，值班同事发现同一批断言在旧签发方侧全部通过，在新签发方侧却时而过期、时而未生效；把一台签发机的系统时间向后拨了两秒后，之前被拒的断言又成批放行，审计追查时说不清是哪一版时间口径放行的。请在模块 `gsb/batch50-go-safety-auth-03` 的 `assertion_time_arbiter.go` 中把 `AssertionTimeArbiter` 的签发方时钟估计、密钥代际与时间窗裁决理顺，包名 `task`，测试经 `gsb/batch50-go-safety-auth-03` 导入。

关键签名：

```go
NewAssertionTimeArbiter(cfg ArbiterConfig) *AssertionTimeArbiter
SetNow(now time.Time)
RegisterIssuer(issuer string, policy IssuerPolicy) error
Policy(issuer string) (IssuerPolicy, bool)
ObserveClock(issuer string, issuedAt time.Time) error
Skew(issuer string) time.Duration
SampleCount(issuer string) int
RegisterKey(issuer, keyID string, notBefore, notAfter time.Time) error
Admit(assertion Assertion) (Verdict, error)
KeyState(issuer, keyID string, at time.Time) (KeyGen, error)
RetireKey(issuer, keyID string, at time.Time) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. 签发方标识空白返回 `ErrInvalidIssuer`；策略的最大存活期、单次偏移步长、样本上限任一非正返回 `ErrInvalidPolicy`；签发方数量受配置硬顶约束，超出返回 `ErrIssuerQuota`。
2. 同一签发方重复登记返回 `ErrIssuerExists`；`Policy` 返回已登记策略，未登记时第二返回值为假。
3. `RegisterKey` 与 `RetireKey` 遇到未登记签发方返回 `ErrUnknownIssuer`，遇到未登记密钥返回 `ErrUnknownKey`，被拒绝的调用不得改写密钥表。
4. `ObserveClock` 按本地时刻减签发时刻估算偏移，每次修正幅度不超过策略的单次步长；样本数达到上限后淘汰最旧样本，`SampleCount` 与 `Skew` 反映当前估计。
5. 签发方时钟被向后拨动时，偏移估计不得一次性放宽超过单次观测上限，回落必须逐次收敛，不能因为一次异常样本把估计清零或翻倍。
6. 有效窗口取 `NotBefore` 与 `NotOnOrAfter` 的交集，再与签发时刻加最大存活期的上界取交集；`NotOnOrAfter` 缺失时按最大存活期补足，`Verdict` 要带回实际生效的上下界。
7. 收到时刻不早于有效上界判 `expired`，早于有效下界判 `not_yet_valid`，`NotBefore` 晚于 `NotOnOrAfter` 判 `window_invalid`；这些裁决通过 `Accepted` 与 `Reason` 表达，不返回错误。
8. 未来签发时间超过容差时拒绝，但落在容差内的未来时间只做接受判定，不改变该签发方的偏移估计。
9. 密钥退役后形成宽限窗，窗口内只接受签发时间早于退役时刻的断言，晚于退役时刻的新断言一律拒绝；宽限窗结束后该代密钥彻底退出。
10. `KeyState` 报告密钥标识、生效窗口、退役时刻与 `active`、`grace`、`retired` 三态之一；密钥在签发时刻不在生效窗口内时裁决按密钥无效处理。
11. `Snapshot` 覆盖签发方策略、偏移估计、样本计数、密钥代际与退役状态；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot` 且不得破坏当前可用状态，恢复后同一断言得到与中断前一致的裁决。

硬约束：`ObserveClock`、`Admit` 与 `RetireKey` 共用同一临界区，裁决读到的策略、偏移与密钥状态必须是同一份快照；快照读取原子，恢复要么全成要么全不成；签发方数量、每方样本数与密钥数都是硬上限，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发裁决与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
