副本结算连续出现装备异常：有玩家把同一件武器修到显示满值，实际耐久只回到一半，账单却按全部缺失点数扣了金币；另一名玩家的护甲已经破损，客户端还在继续上报损耗，服务端每帧报错，战斗日志被刷满。相关实现落在 `gsb/batch50-go-game-dev-03` 的 `durability_ledger.go`，类型 `DurabilityLedger`，包名 `task`，测试以同一模块路径导入。

关键签名：

```go
NewDurabilityLedger(cfg DurabilityConfig) *DurabilityLedger
Equip(playerID, itemID string, max int) error
Wear(playerID, itemID string, amount int) (State, error)
Repair(playerID, itemID string, amount int) (Cost, error)
State(playerID, itemID string) (State, error)
Broken(playerID string) []string
SetRepairCap(itemID string, cap int) error
Sweep() int
Equipped(playerID string) []State
Power(playerID string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 玩家或装备标识为空白、耐久上限非正返回错误；同一玩家重复装备同一件返回已存在错误；每名玩家的装备数受配置上限约束，超限返回上限错误。
2. Wear 的损耗量必须为正，单次损耗量超过配置上限返回错误；正常损耗按原子扣减，耐久最低停在零，不能扣成负数，降到零即进入破损。
3. 已破损装备继续上报损耗按幂等成功返回，不报错，也不继续扣减耐久。
4. Broken 按装备标识升序返回该玩家当前破损的装备；破损装备不再提供属性，Power 只累计未破损装备的当前耐久。
5. Repair 的修理量必须为正，单次修理量超过配置上限返回错误；修理按实际补回的点数乘以单点价格计价，返回补回点数与金币。
6. 修理只补到修理上限，请求超过剩余可补部分时不额外收费，也不改变修理上限。
7. SetRepairCap 按装备标识设置修理上限，上限必须为正且不超过该装备的最大耐久，否则返回错误；未单独设置时按该装备的最大耐久兜底。
8. 修理解除破损后，历史损耗次数保留用于统计，不参与当前耐久。
9. Sweep 清理当前已破损的装备并返回清理件数，清理后再查询该装备返回未知错误。
10. State 返回当前耐久、最大耐久、破损标记与累计损耗次数，查询不存在的装备返回未知错误；Equipped 按装备标识升序返回该玩家的装备快照。
11. Snapshot 覆盖每名玩家的装备、当前耐久、损耗次数、修理上限与破损标记；Restore 整份替换，损坏数据返回快照错误。

并发与容量约束：同一件装备的并发损耗以原子扣减为准，任意时刻读到的耐久都不得为负，也不能超过最大耐久；并发修理与损耗不能把耐久写回旧值。每玩家装备数、单次损耗量、单次修理量、单点价格与修理上限都有硬顶，超出按错误返回而不是截断。快照恢复全成或全不成。

验收时在包目录执行 `go test ./...`，现有测试全部通过；不得修改测试、跳过用例或按固定数值写死结果。并发损耗与重启恢复请自行构造场景核验，只做本地实现。
