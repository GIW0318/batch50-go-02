凌晨告警风暴里，一条数据库主从延迟告警先被静默，解除静默后直接跳到第三级值班手机上，中间两级像没发生过；另一条告警在第二级确认超时刚好卡在阈值上就被提前升级，值班组长翻遍记录也说不清当时用的是哪版策略。请在模块 `gsb/batch50-go-infra-sre2-05` 的 `escalation_policy_evaluator.go` 中把 `EscalationPolicyEvaluator` 的严重度路由、确认超时、逐级计时与静默处理理顺，包名 `task`，测试经 `gsb/batch50-go-infra-sre2-05` 导入。

关键签名：

```go
NewEscalationPolicyEvaluator(cfg EvaluatorConfig) *EscalationPolicyEvaluator
PutPolicy(p Policy) error
Route(a Alert) (string, error)
Report(a Alert) (AlertState, error)
Acknowledge(alertID string, at time.Time) error
Resolve(alertID string, at time.Time) error
Tick(now time.Time) ([]EscalationEvent, error)
Silence(policyID string, from, to time.Time) error
State(alertID string) (AlertState, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `PutPolicy` 要求策略编号与严重度非空、层级列表非空，否则分别返回 `ErrPolicyIDRequired` 与 `ErrInvalidPolicy`；层级数受 `MaxLevels` 硬顶，策略数受 `MaxPolicies` 硬顶，超出分别返回 `ErrLevelLimit` 与 `ErrPolicyLimit`。
2. 同一策略编号再次提交视为更新，只影响之后新建的告警，新告警按新层级表计时；编号不存在时按新增处理。
3. `Route` 要求严重度完全相等且策略标签全部被告警标签覆盖，未命中返回 `ErrNoPolicy`；多条策略同时命中时取标签更多的一条，标签数相同按策略编号升序。
4. `Report` 要求指纹非空，空白返回 `ErrFingerprintRequired`；新告警停在第一级，层级名取第一级名称，确认截止时间等于上报时刻加第一级确认超时；在途告警数受 `MaxActive` 硬顶，超出返回 `ErrActiveLimit`。
5. 同一指纹重复上报按一次告警合并，只累加上报次数，不新增在途名额，不改变当前层级、层级名与截止时间。
6. `Acknowledge` 记录确认状态并停止后续升级，确认后的 `Tick` 不再产生该告警的升级事件；`Resolve` 置为已解决，之后的升级一律停止。
7. `Tick` 只在当前时刻严格超过某一级的确认截止时间时升级，恰好等于阈值仍停留在当前级，不得提前升级。
8. 每次升级最多前进一级并发出带告警编号、原层级与新层级的事件；到达最后一层后不再产生事件，层级保持不变。
9. `Silence` 的窗口长度受 `MaxSilence` 硬顶，起点不早于终点返回 `ErrSilenceWindow`；静默窗口内升级事件被压制但计时保留，窗口结束后已过期的升级步骤一次性跳过，不逐级补发。
10. 策略在途切换时，旧告警继续沿用创建时的策略快照与层级表，即使新策略删除了对应层级也不受影响；新建告警才读新策略。
11. 计时推进必须单调，`Tick` 收到早于上次的时刻时不得回退层级与截止时间，也不产生事件；`State` 返回层级、层级名、截止时间、确认与解决状态、上报次数。
12. `Snapshot` 覆盖策略表、静默窗口、在途告警、层级水位与截止时间；`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot` 且不破坏当前状态，恢复后升级计时从原截止时间继续。

硬约束：同一指纹的并发上报只能产生一个在途告警，计数原子累加；静默窗口、策略替换与计时推进共用同一临界区，不能出现半更新快照；策略层级数、在途告警数与静默时长都是硬上限。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发上报与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

在包目录执行：

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-infra-sre2-05`，源码文件为 `escalation_policy_evaluator.go`，包名为 `task`。
