某分析平台按数据集发放统计查询额度，财务对账时发现边缘查询被多放行：多笔很小的额度按浮点累加后没有超过上限，同一查询号重试又占了一份额度；一次上游超时的查询把额度永久扣掉，值班同学只能手工补账。相关逻辑在模块 `gsb/batch50-go-safety-other-02` 的 `privacy_budget_ledger.go`，类型 `PrivacyBudgetLedger`，包名 `task`，需要把额度登记、预留、提交、退回、组合与跨重启恢复做成可审计的账本。

关键签名：

```go
NewPrivacyBudgetLedger(cfg LedgerConfig) *PrivacyBudgetLedger
SetNow(now int64)
Register(dataset string, total Budget) error
Reserve(dataset, query string, cost Budget) (Ticket, error)
Commit(t Ticket) error
Refund(t Ticket, reason string) error
Remaining(dataset string) (Budget, error)
Compose(dataset string, tickets []Ticket) (Budget, error)
SetParallelGroup(dataset, group string) error
Reset(dataset string) error
Stats() LedgerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 数据集登记：编号空白、总额非正分别返回 `ErrBlankDataset`、`ErrInvalidCost`；重复登记返回 `ErrDatasetExists`；数据集数超过 `MaxDatasets` 返回 `ErrDatasetLimit`。额度一律用千分之一为单位的定点整数表示，禁止用浮点累加。
2. `Reserve`：数据集不存在返回 `ErrUnknownDataset`；查询号空白返回 `ErrBlankQuery`；代价非正返回 `ErrInvalidCost`；代价超过剩余额度时整笔拒绝并返回 `ErrBudgetExhausted`，剩余额度保持不变，不能部分扣减。
3. 预留成功返回非空票据，票据记录数据集、查询号、代价、状态与并行组；预留即占用额度，剩余额度立即扣除该笔代价。
4. 同一数据集同一查询号在票据未关闭时重复预留，按幂等返回原票据，不重复占用额度，也不新增票据计数；票据退回后同一查询号再次预留按新票据处理，旧票据提交一律拒绝。
5. `Commit`：票据不存在返回 `ErrTicketNotFound`；已提交或已退回的票据再提交返回 `ErrTicketClosed`；提交只改变票据状态，不重复扣除额度，重复提交只生效一次。
6. `Refund`：原因空白返回 `ErrBlankReason`；票据不存在或已关闭按对应错误拒绝；成功时退回全额代价、恢复剩余额度，并累加退回审计计数。
7. 串行组合把同一数据集多张票据的代价相加；票据不属于该数据集返回 `ErrTicketMismatch`；组合结果不得超过该数据集总额。
8. `SetParallelGroup` 为数据集登记并行组：数据集空白返回 `ErrBlankDataset`，数据集不存在返回 `ErrUnknownDataset`，组名空白返回 `ErrBlankGroup`；同一数据集重复登记不同组按覆盖处理。
9. 并行组内查询按组一次计入，组内代价取最大值而不是逐笔相加，组内同数据集查询不得按串行累加。
10. 预留超过 `ReservationTTL` 个时间刻仍未提交视为过期，过期票据自动退回并恢复额度、累加过期计数，但不计入组合。
11. `Reset` 把数据集用量清零：存在未关闭预留返回 `ErrActiveTickets` 且不改动状态；成功后剩余额度回到总额，审计计数保留。
12. `Snapshot` 覆盖数据集总额、用量、票据状态、并行组与统计；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前可用状态。

硬约束：额度检查与扣减必须原子完成，并发预留不得超卖；容量上限覆盖数据集数与单数据集票据数，超限不得留下半张票据；快照恢复全成或全不成，恢复后剩余额度与审计计数继续可用。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定查询号写死结果。并发预留与重启恢复请自行构造场景核验，只做本地实现。