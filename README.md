对象存储的生命周期策略上个月重配过一次，随后审计发现两类对不上的地方：一批本该归档到低频的日志在同一天被直接删掉，因为过期和转储恰好落在同一时刻，策略实现先执行了删除；另一批保留一年的账务文件被提前清走，复核时发现非当前版本的天数被按对象创建时刻计算，而它变成非当前版本其实是半年后的事。还有一处更隐蔽：桶里残留了几千个分片上传，每条都盯着对象创建时间，规则里写的三天清理形同虚设，存储账单一直降不下来。相关判定要落回 `gsb/batch50-go-infra-cloud-04` 的 `object_lifecycle_planner.go`，类型 `ObjectLifecyclePlanner`，包名 `task`。

入口如下，签名与包内一致：

```go
NewObjectLifecyclePlanner(limits Limits) *ObjectLifecyclePlanner
AddRule(rule Rule) error
Rules() []Rule
Match(key string, tags map[string]string) ([]Rule, error)
Plan(key string, meta Meta, now time.Time) (Action, error)
ExpireAt(rule Rule, meta Meta) (time.Time, error)
NoncurrentPlan(key string, versions []Version, now time.Time) ([]Action, error)
AbortMultipart(key string, uploads []Upload, now time.Time) []string
Validate() error
SetClockSkew(d time.Duration) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 规则标识不能为空白、天数不能为负、至少要有一项动作（过期、转储、非当前版本过期或分片清理）；结构不合格报 `ErrInvalidRule`，标识重复报 `ErrDuplicateRule`，条数超过上限报 `ErrRuleLimit`，前缀超过长度上限报 `ErrPrefixTooLong`。
2. 注册阶段只校验结构，语义完整性由 `Validate` 兜底：转储规则缺少目标存储类别必须报 `ErrInvalidRule`，不能等到执行时才失败。
3. `Match` 同时按前缀与标签过滤，键为空白报 `ErrInvalidKey`；多条命中按最早到期、最早转储、标识升序排列，调用方拿到的是稳定顺序。
4. `Plan` 在没有规则命中时返回保持动作，原因写明无匹配规则，不返回零值动作；命中多条时按最短期限裁决，动作里带上采用的规则标识与触发时刻。
5. 天数从对象创建时刻按整日推进，不足一日不进位，也不按当前时刻重新起算；`ExpireAt` 遇到非正天数报 `ErrInvalidRule`，合法时保留创建时刻的时分秒。
6. 过期与转储时点相同时转储优先，过期顺延到下一轮再判定，不能在同一次规划里既转储又删除。
7. 非当前版本的过期按它变为非当前版本的时刻起算，而不是从对象创建时刻起算；`NoncurrentPlan` 只列出已经到期的版本，并按触发时刻升序返回。
8. 删除标记不参与转储，但仍然计入非当前版本数，版本总数超过上限报 `ErrVersionLimit`，不能靠跳过删除标记绕过上限。
9. 分片上传按发起时刻判定，超过规则里的天数才清理；`AbortMultipart` 返回待中止的上传标识并按其升序排列，未到期的上传不得出现在结果里。
10. 时钟偏移允许小幅补偿，超过一天报 `ErrInvalidSkew`；偏移会同时作用于过期、转储和非当前版本的时间比较，不能只对其中一类生效。
11. 规则注册与查询并发时必须原子可见，不得读到写了一半的规则表；`Snapshot` 覆盖规则、时钟偏移与内部状态，`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏当前规则。

硬约束：规则数、前缀长度和单对象版本数都是硬边界，超线即拒绝而不是截断或静默跳过；同一对象的规划在并发调用下只能看到完整的旧规则集或完整的新规则集；快照恢复后规则顺序与时钟偏移要继续有效，不能把已注册规则当成空表。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定前缀写死结果。并发注册与恢复请自行构造场景核验，只做本地实现。
