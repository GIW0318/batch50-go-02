大促零点前，商品详情服务在流量平稳时被自动缩到只剩两个副本，零点一过立刻被压垮；事后看监控，指标采集有几分钟是空窗，控制器把“没有数据”当成了零负载，顺手还写进了稳定窗口，后面几分钟的决策一直被这几条空样本拖住。同一晚还有两次反向抖动：比例只有一点零几，向上取整硬生生多扩了一个副本；缩容时窗口里明明出现过更高的推荐值，却按最新一条低值一路缩到底。现在把这些判定收口到 `gsb/batch50-go-infra-cloud-02` 的 `hpa_decision_engine.go`，类型 `HpaDecisionEngine`，包名 `task`。

入口如下，签名与包内一致：

```go
NewHpaDecisionEngine(limits Limits) *HpaDecisionEngine
SetBounds(min, max int) error
SetReplicas(n int) error
SetTolerance(pct float64) error
SetWindow(kind string, d time.Duration) error
AddPolicy(kind, selectPolicy string, value int, period time.Duration) error
Observe(metric string, current, target float64, at time.Time) error
Samples(metric string) []Sample
Desired(now time.Time) (int, error)
Freeze(reason string) error
Unfreeze() error
Explain() (Decision, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 上下界必须满足下限不小于零、上限不小于一、上限不超过配置的总量上限且上限不小于下限，否则报 `ErrInvalidBounds` 并保留原边界；副本数本身也必须非负。
2. 容差取值限定在零到零点五之间，越界报 `ErrInvalidTolerance`；比例落在容差内时保持当前副本数并给出 `within_tolerance`；比例恰为一或正好压在容差边界时同样保持，不因向上取整多扩一个副本。
3. 稳定窗口按扩容与缩容分别设置，方向只接受 `scale_up` 与 `scale_down`，时长必须为正且不超过配置的窗口上限，否则报 `ErrInvalidWindow`。
4. 观测要求指标名非空、当前值非负、目标值为有限正数、时间戳非零，任何一项不合格报 `ErrInvalidSample` 且不落样本；单指标样本数达到上限后继续追加报 `ErrSampleLimit`。
5. 期望副本按当前副本数乘以指标比例后向上取整；同时存在多个指标时取期望值最大的那一个，并在结论里写明采用的指标与比例。
6. 扩容方向在稳定窗口内取最小的推荐值，避免一条尖峰把副本数直接顶到上限。
7. 缩容方向在稳定窗口内取最大的推荐值：窗口里出现过更高推荐时按那个值保持，不采用最新一条低值一路缩下去。
8. 某指标缺失时保持当前副本数，不按零负载处理，也不把缺失写成窗口样本，避免后续决策被空值污染。
9. 策略要求方向合法、选择规则只接受 `max` 与 `min`、变更量至少为一、周期为正；同一方向混用不同选择规则报 `ErrInvalidPolicy`；同方向多条策略按规则选出最大或最小变更量，再用它夹住本次变更。
10. 计算结果始终夹在上下界之间并给出原因：命中上限记 `clamped_to_max`，命中下限记 `clamped_to_min`，正常缩放记 `scaled`。
11. `Freeze` 必须带非空原因，否则报 `ErrBlankReason`；冻结期间 `Desired` 保持当前副本数，新的观测被拒绝并报 `ErrFrozen`，`Explain` 标出冻结状态；`Unfreeze` 后恢复计算。
12. 并发追加指标样本必须原子可见，`Desired`、`Explain` 和快照读取只能看到完整的样本集合；`Snapshot` 覆盖边界、容差、窗口、策略、副本数与样本，`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：样本追加与决策读取并发时不得丢样本、不得读到写了一半的窗口；每指标样本数、策略数、窗口时长与副本上限都是硬边界，超线即拒绝而不是截断；重启恢复后窗口边界与冻结状态要继续有效，不能把旧样本当成新样本。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定比例写死结果。并发追加与恢复请自行构造场景核验，只做本地实现。
