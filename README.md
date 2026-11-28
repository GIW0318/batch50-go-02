促销开始后采样率被临时调高，同一笔下单调用在网关采到了、在库存服务又没采到，运营拿着半截调用链找不到慢在哪；值班先后改了两次采样率，第二次被冷却窗口挡回，却没人说得清当前全局阈值到底是多少。请在模块 `gsb/batch50-go-infra-sre2-04` 的 `trace_sampling_arbiter.go` 中把 `TraceSamplingArbiter` 的服务登记、一致性采样、预算与优先级保底理顺，包名 `task`，测试经 `gsb/batch50-go-infra-sre2-04` 导入。

关键签名：

```go
NewTraceSamplingArbiter(cfg SamplingConfig) *TraceSamplingArbiter
RegisterService(name string, rate float64) error
Decide(traceID, service string, priority bool, now time.Time) (Decision, error)
DecisionFor(traceID string) (Decision, bool)
AdjustRate(service string, newRate float64, now time.Time) (float64, error)
Budget(service string, now time.Time) (used, limit int, err error)
Services() []string
GlobalThreshold() int
Decisions() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `RegisterService` 要求服务名非空，空白返回 `ErrServiceRequired`；重复登记返回 `ErrServiceExists`；采样率必须落在 0 与 1 之间，越界返回 `ErrInvalidRate`；服务总数受 `MaxServices` 硬顶，超出返回 `ErrServiceLimit`。
2. 全局阈值取所有已登记服务采样率的最小值乘以一万后向下取整，同一 trace 标识在不同服务上即使各自采样率不同，也按这个全局阈值得到一致判定，不得按服务各自阈值分裂。
3. `Decide` 对未登记服务返回 `ErrServiceUnknown`，trace 标识空白返回 `ErrTraceRequired`；桶号由 trace 标识确定，同一标识重复调用返回同一桶号与同一阈值。
4. 判定结果按 trace 标识缓存，重复调用返回缓存结果并把 `Cached` 置真；缓存条数受 `MaxDecisions` 硬顶，超出时按最旧淘汰，`Decisions` 返回当前缓存条数。
5. 高优先级链路有每服务每秒的保底名额，名额未用尽时即使普通预算为零也判定采样，且不消耗普通预算。
6. 高优先级保底名额用尽后，普通链路仍按每服务每秒预算继续判定，不能因为保底耗尽就把整批链路一律拒绝。
7. 每个普通链路判定消耗一个预算名额，超过 `ServiceBudget` 的链路判定为不采样；降级顺序按 trace 标识固定，不得随机丢弃。
8. 预算窗口按整秒推进，当前时刻进入下一秒时已用名额清零，同一秒内多次查询返回同一计数。
9. `AdjustRate` 的新采样率越界返回 `ErrInvalidRate`，单次调整幅度超过 `RateStep` 返回 `ErrRateStepTooLarge`，距上次成功调整不足 `Cooldown` 返回 `ErrCooldown`；被冷却挡回时当前阈值保持不变。
10. `AdjustRate` 成功后返回新采样率并重算全局阈值，已有缓存判定不因阈值变化而改写，新 trace 按新阈值判定。
11. `Snapshot` 覆盖服务表、采样率、预算窗口与判定缓存；`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot` 且不破坏当前仲裁器，恢复后预算与阈值继续可用。

硬约束：同一 trace 的并发判定只能产生一条缓存记录，采样率调整与预算推进共用同一临界区；快照必须原子读取、恢复要么全成要么全不成；服务数、缓存条数与每服务预算都是硬上限，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发判定与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

在包目录执行：

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-infra-sre2-04`，源码文件为 `trace_sampling_arbiter.go`，包名为 `task`。
