周五变更窗口，某业务集群按新基线批量下发内核参数，结果一半机器重启后参数又回到旧值，另一半机器上出现同一参数两份互相矛盾的记录。更麻烦的是一台机器在应用中途失败，脚本把整批参数回滚成了默认值，连原本已经调优过的参数也被抹掉。排查发现取值写法不统一，`1`、`Y`、`yes` 被当成三个不同的值，依赖关系没有排序，回滚还多恢复了没有动过的键。请在模块 `gsb/batch50-go-safety-sys-02` 的 `sysctl_baseline_arbiter.go` 中完善 `SysctlBaselineArbiter`，包名 `task`，测试经 `gsb/batch50-go-safety-sys-02` 导入。

关键签名：

```go
NewSysctlBaselineArbiter(cfg ArbiterConfig) *SysctlBaselineArbiter
Define(key, typ string, min, max int) error
Depends(key, dependsOn string) error
LoadProfile(name string, values map[string]string) error
Validate(profile string) error
Diff(profile string, current map[string]string) ([]Drift, error)
Plan(profile string) ([]Step, error)
Apply(profile string, current map[string]string) (Result, error)
Rollback(resultID string) error
History() []Result
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Define` 只接受 `int`、`bool`、`string` 三种类型，其它类型返回 `ErrBadType`；整数类型要求下限严格小于上限，否则返回 `ErrBadRange`，声明的键总数受 `MaxKeys` 硬顶限制。
2. `LoadProfile` 里出现未定义的键返回 `ErrUnknownKey`，取值超出声明范围返回 `ErrOutOfRange`，键数超过 `MaxProfileKeys` 时整份拒绝，不能只报错一部分。
3. 取值按声明类型规范化后再比较：整数去掉前导零，布尔把 `1`、`Y`、`yes`、`true`、`on` 归一为同一值，把 `0`、`N`、`no`、`false`、`off` 归一为另一值，字符串只做首尾空白裁剪。
4. `Diff` 只对取值与基线不一致的键产出 `Drift`，`Expected` 是基线规范化后的值，`Actual` 是当前规范化后的值；完全一致返回空列表，结果按键名升序。
5. `Validate` 对不存在的基线返回 `ErrNoProfile`，对已存在的基线要校验每个值都能按声明类型解析、依赖键都在基线内，任一不满足整体报错。
6. `Plan` 按依赖拓扑排序输出写入步骤，被依赖的键排在使用者之前；依赖成环时整份基线拒绝并返回 `ErrDependencyCycle`，不能按任意顺序部分执行。
7. `Apply` 复用 `Plan` 的顺序只写入发生漂移的键，`Result.Applied` 按实际写入顺序列出键名，`Result.ID` 非空且后续可用于回滚。
8. `Apply` 遇到当前值无法按声明类型解析时返回 `ErrApplyFailed` 并回填 `Result.FailedKey`，同一批里已经写入的键要恢复为应用前的值。
9. `Rollback` 只恢复本次成功写入的键；应用前已经漂移但没有被本次改动的键保持原值，不能被一并重置成基线值。已关闭的结果再次回滚返回 `ErrResultClosed`，未知标识返回 `ErrResultUnknown`。
10. `History` 按发生顺序返回每次应用的结果，成功或失败都要留痕，标识单调递增且不重复。
11. `Snapshot` 覆盖键定义、依赖关系、各基线取值与历史结果；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 并且不破坏当前状态。
12. `LoadProfile` 同名基线重复载入按整份替换处理，旧值不能残留在未出现于新取值的键上。

并发与原子约束：`Apply` 与 `Diff`、`Snapshot` 会并发发生，读方只能看到整份应用前或整份应用后的基线状态，不能读到写了一半的中间态；回滚与应用要互斥，两个应用并发时后到的请求必须基于前一次结束后的状态重新计算漂移。容量同时覆盖声明的键数、单基线键数和历史条数，超限拒绝而不是淘汰旧记录。快照恢复必须全成或全不成。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定键值写死结果。并发应用、成环基线与重启恢复请自行构造场景核验，只做本地实现。
