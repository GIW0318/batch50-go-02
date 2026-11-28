设备码登录上线后，电视端用户接连抱怨：用户码输错一次再输对，页面直接提示整条登录失效；同一台电视快速点两次重试，一次拿到令牌，另一次只看到空白页；测试同学把用户码里的连字符去掉能进，大小写混着打却时好时坏。请在模块 `gsb/batch50-go-safety-auth-02` 的 `device_code_flow_governor.go` 中把 `DeviceCodeFlowGovernor` 的签发、轮询与批准状态机理顺，包名 `task`，测试经 `gsb/batch50-go-safety-auth-02` 导入。

关键签名：

```go
NewDeviceCodeFlowGovernor(cfg GovernorConfig) *DeviceCodeFlowGovernor
Begin(clientID, scope string) (DeviceGrant, error)
NormalizeUserCode(raw string) (string, error)
Poll(deviceCode string) (PollResult, error)
Approve(userCode, subject string) error
Deny(userCode, reason string) error
Lookup(deviceCode string) (DeviceGrant, bool)
PendingCount(clientID string) int
Stats(clientID string) (FlowStats, error)
Expire(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. 客户端号与授权范围任一为空白都必须当场拒绝，分别返回 `ErrInvalidClient` 与 `ErrInvalidScope`，不得留下待决设备码。
2. `Begin` 产出 pending 状态的设备授权：设备码非空，用户码长度取配置值且只含去混淆字母表，轮询间隔取默认值，过期时刻等于签发时刻加设备码存活期。
3. 每客户端待决设备码数量受配置硬顶约束，超出返回 `ErrClientQuota` 并且不得挤掉已有设备码；`PendingCount` 给出当前待决数量。
4. `NormalizeUserCode` 先去掉连字符、下划线与空格再转大写；含 I、L、O、0、1 这类易混字符或输入为空时返回 `ErrUserCodeInvalid`，合法输入归一化后可重复归一化结果不变。
5. `Poll` 首次返回 pending 与当前间隔；间隔未到就再次轮询返回 `slow_down`，并把下一次间隔翻倍写回设备码状态。
6. 轮询不存在的设备码返回 `ErrDeviceNotFound`，不得误判为已过期或已消费。
7. `Approve` 按归一化后的用户码定位流程，用户码不存在返回 `ErrUserCodeNotFound`，主体为空白返回 `ErrInvalidSubject`。
8. 批准后的首次轮询发放非空令牌并立即转为已消费，第二次轮询只报告已消费状态且不再带令牌。
9. `Deny` 记录拒绝原因，之后轮询返回 denied 与原因；原因为空白返回 `ErrReasonRequired`；已批准或已拒绝的流程再次决策返回 `ErrFlowDecided`。
10. 批准前连续输错用户码达到次数上限时，整条设备码失效，而不是只拒绝当前这一次输入；失效后再提交正确用户码也不能批准。
11. 归一化后与其他待决设备码撞码时，后签发的一方重新生成用户码，不能覆盖先签发的流程；这一条要看生成与占用检查的先后顺序。
12. 批准与设备轮询并发时令牌只能发放一次，未抢到的一方必须观察到确定的已消费状态，不能两个调用各拿一份令牌。

硬约束：设备码占位、用户码占用表与轮询间隔更新共用同一临界区，并发批准与轮询不得重复发令牌；待决数量、用户码长度与单码存活期都是硬上限，不能靠无限追加绕过；`Snapshot` 覆盖设备码、用户码、状态、间隔与过期时刻，`Restore` 整份替换且损坏载荷返回 `ErrBadSnapshot`，恢复后待决流程仍按原用户码可批准。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发批准与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
