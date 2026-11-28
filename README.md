新赛季首日，赛事裁判端给出一份卡组合法结论，对手随即申诉：主牌里同名法术放了三张，传说随从带了两张，备牌还塞着一张限一卡，而其中几张卡在轮换后早已退出卡池。更麻烦的是，同一份卡组连续校验两次，提示条目数量不一致，选手无法据此修改。请在模块 `gsb/batch50-go-game-dev2-02` 的 `deck_legality_checker.go` 中完善 `DeckLegalityChecker`（包名 `task`），把卡池、张数、禁限与主备牌合计收成一套可复现的裁定。

关键签名：

```go
NewDeckLegalityChecker(cfg DeckConfig) *DeckLegalityChecker
SetNow(now time.Time)
AddCard(deck string, card Card, count int) error
RemoveCard(deck, cardID string) error
Count(deck, cardID string) int
SetFormat(format string) error
Format() string
Validate(deck string) Report
Explain(deck, cardID string) (RuleHit, bool)
BannedList(format string) []string
Sideboard(deck string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 卡组标识、卡牌标识为空白，或数量小于一时拒绝，分别返回 `ErrInvalidDeck`、`ErrInvalidCard`、`ErrInvalidCount`，被拒绝的请求不得改变已有张数。
2. 同一卡组内同一张卡多次加入按张数累加；同一张卡以不同异画编号出现时按卡牌标识合并计数，不按印刷编号各算一张。
3. 单卡组总张数达到上限后返回 `ErrDeckFull`；卡池内不同卡牌标识数达到上限后返回 `ErrPoolLimit`；两个上限都按已有数据判定，失败请求不占用名额。
4. 赛制未选择时校验给出不合法结论；选择不存在的赛制返回 `ErrUnknownFormat`，已选中的赛制可通过查询取回。
5. 禁用表按赛制返回排好序的副本，调用方修改返回值不得影响内部数据；未知赛制返回空表。
6. 校验按固定优先级给出首个致命结论：禁用、出池、超张数、传说超一、英雄数量、阵营不一致、卡组超限、备牌超限；同时命中的其他条目仍保留在提示里，不得只留第一条。
7. 同名卡张数超过上限判为超张数；传说卡超过一张单独判为传说超一；限一张的卡在主牌与备牌合计超过一张时按合计拒绝，不区分主备牌。
8. 英雄必须恰好一张；非英雄卡牌的阵营必须与英雄一致，否则分别给出英雄数量与阵营不一致的致命结论。
9. 卡池按赛制轮换窗口判定：轮换生效当天按新卡池校验，旧卡即使前一晚还能用也判不合法。
10. 备牌数量与主备牌合计都有上限，超限时返回 `ErrSideboardLimit`；备牌校验与主牌校验共用同一份计数。
11. 同一卡组重复校验必须幂等返回同一结论；按卡牌标识查询命中条目，未命中返回 `false`。快照覆盖卡组、张数、赛制与卡池，恢复整份替换，损坏快照返回 `ErrBadSnapshot`，恢复后已选赛制与张数必须保持。

并发与原子约束：同一卡组的加入、移除与校验要在同一临界区完成，容量检查与写入不可分离；快照恢复全成或全不成。容量约束覆盖卡组张数、卡池卡牌数与规则提示条目数，不能靠重复追加绕过。

验收时在包目录执行 `go test ./...`，现有用例应全部通过；不得修改用例、跳过或按固定输入写死结果。并发与恢复场景请自行构造核验，只做本地实现。
