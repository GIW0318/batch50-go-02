凌晨两点的值班群里，安全运营说一个只该出现在归档桶里的诱饵访问密钥被用来调用了对象存储接口，台账里同一条命中却被反复告警了七次，值班同学先按误报压掉，第二天审计又发现这条压制记录根本没有留痕；另一边，一条三个月前已经退役的诱饵账号又被扫描器撞到，客服翻历史投放记录时却什么也查不到。请在模块 `gsb/batch50-go-safety-vuln2-04` 的 `honeytoken_access_ledger.go` 中完成 `HoneytokenAccessLedger`（包名 `task`，测试经该模块路径导入实现），把投放、退役、访问关联、误报抑制与快照恢复收成一套可追溯的台账。

关键签名：

```go
NewHoneytokenAccessLedger(cfg LedgerConfig) *HoneytokenAccessLedger
Plant(kind, scope string) (Token, error)
Retire(tokenID string) error
Active(tokenID string) bool
Observe(ev Access) (Hit, bool)
Suppress(source string) error
IsSuppressed(source string) bool
Correlate(tokenID string, window time.Duration) []Hit
Alerts() int
Coverage() Coverage
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Plant` 的种类或范围为空白分别返回 `ErrBlankKind`、`ErrBlankScope`；成功投放返回带唯一标识与指纹的 `Token`，指纹由种类、范围与投放序号确定，重复投放不会得到相同指纹。
2. 投放总量受 `MaxTokens` 约束，单范围投放数受 `MaxTokensPerScope` 约束，超限分别返回 `ErrTokenLimit` 与 `ErrScopeLimit`，既有台账不被改写。
3. `Retire` 对不存在的标识返回 `ErrUnknownToken`；重复退役幂等成功，`Active` 对已退役标识返回假。
4. `Observe` 只对已投放的指纹产生命中，未知指纹返回假；命中记录诱饵标识、访问源、首次与最近时间与计数，严重度按高危起步。
5. 已登记抑制来源访问已投放诱饵仍要留痕，`Hit` 标记为已抑制但不计入告警数；`Suppress` 的来源为空白返回 `ErrBlankSource`。
6. 抑制名单里的来源访问从未投放过的指纹时按高危命中处理，不能因为来源在抑制名单里就直接丢弃。
7. 同一诱饵被同一来源在时间窗内多次访问只提升严重度并累加计数，不重复占用事件缓冲，也不重复计入告警条数。
8. 不同来源访问同一诱饵各自成条，`Alerts` 返回未抑制的命中条数，`Stats` 分别给出总命中、抑制数与丢弃数；事件缓冲受 `EventBuffer` 硬顶约束，缓冲满后新命中丢弃并累加丢弃计数，已记录命中不被覆盖。
9. `Correlate` 按时间窗返回该诱饵的命中，窗口以最近一次命中为终点向前回溯，结果按首次时间升序。
10. 诱饵过期后的访问不再产生新告警，但审计查询仍要能关联到历史投放记录与当时的命中明细。
11. `Snapshot` 覆盖诱饵、抑制名单、计数与缓冲；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏现有状态。

硬约束：投放与访问关联并发时，快照只能呈现完整投放或完整访问之后的台账，不得出现投放已入库而指纹尚未可查的中间态；投放总量、单范围数量与事件缓冲都是硬上限，超限只计数不扩容；重复访问的合并必须幂等，同一窗口内重放同一批访问不改变告警条数。并发、上限与恢复请自行构造场景核验。

验收：在包目录执行 `go test ./...`，现有用例应全部通过；不得修改测试、跳过用例或按固定输入写死结论。只做本地实现。
