周三晚帮派团本打到最终首领时，战斗记录出现三类对不上的现象：两名术士先后给同一个坦克挂上同名易伤，面板只显示一层；守护姿态被后上的低优先级姿态顶掉，减伤瞬间消失；同一毫秒到期的两个持续伤害在战报里顺序每次不同，客服拿着回放也无法判断谁先结算。请在模块 `gsb/batch50-go-game-dev2-01` 的 `effect_stack_resolver.go` 中完善 `EffectStackResolver`（包名 `task`），把战斗单位的持续效果账本收成一套可恢复、可复现的裁定逻辑。

关键签名：

```go
NewEffectStackResolver(cfg EffectConfig) *EffectStackResolver
SetNow(now time.Time)
SetBase(unit string, base Stats)
Apply(aura Aura) (Applied, error)
Remove(unit, auraID string) error
Stacks(unit, group string) int
Active(unit string) []Aura
ResolveStats(unit string) Stats
Tick(now time.Time) []Expired
Dispel(unit, kind string, n int) []Aura
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 单位、效果标识、叠加组、来源任一为空白，叠加语义不属于刷新、延长、独立三者，或持续时间为零，一律判为非法并返回 `ErrInvalidAura`，且不得在账本里留下半条记录。
2. 首次施加生成一层效果，返回的单位、标识、组、来源、层数与到期时间都要可读；到期时间按当前时钟加持续时间计算。
3. 刷新语义把到期时间重设为当前时钟加持续时间，层数加一；延长语义在剩余到期时间上再加一个持续时间，层数加一；独立语义每次施加单独占一层。
4. 同一单位活跃效果数达到上限时返回 `ErrUnitLimit`；同组层数之和达到上限时返回 `ErrStackCap`，被拒绝的施加不改变已有层数与到期时间。
5. 互斥组内后上的效果优先级高于或等于在位效果时顶替，结果里列出被顶替的效果标识；优先级更低返回 `ErrLowerPriority`，在位效果保持不变。
6. 同名效果来自不同施法者时按来源分别占层，不合并成一叠。
7. 移除按单位与效果标识定位，不存在返回 `ErrAuraNotFound`；单位空白返回 `ErrInvalidAura`。
8. 组层数为该单位该组所有来源、所有效果的层数之和；未知组返回零。
9. 属性结算以单位基础属性为底，叠加每层加成；快照型加成在被顶替后不随属性变化重算，动态型必须按当前层数重算。
10. 结算按到期时间清理并返回被清理效果；同一毫秒到期的效果按施加序号稳定结算，移除顺序可复现。
11. 驱散按类别移除，按优先级从低到高最多移除指定数量，层数降为零的整体移除；单次结算移除数受上限约束，超出的留到下一次结算。
12. 快照覆盖单位、来源、层数、到期时间、基础属性与施加序号；恢复整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前状态。

并发与原子约束：同一单位的施加、移除与结算必须在同一临界区完成，容量检查与写入不可分离，并发施加不得出现层数超卖或计数丢失；快照恢复必须全成或全不成。容量约束同时覆盖单位活跃效果数、每组层数与单次结算移除数，不能靠无限追加绕过上限。

验收时在包目录执行 `go test ./...`，现有用例应全部通过；不得修改用例、跳过或按固定输入写死结果。并发、到期与恢复场景请自行构造核验，只做本地实现。
