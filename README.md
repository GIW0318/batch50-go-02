钓鱼小游戏上线后，玩家反馈同一条鱼有人几秒就收上来，有人一直拉不断线，界面上的张力条还会在成功上钩那一刻突然跳满；更奇怪的是鱼竿耐久在断线之后也被扣掉，重连回来线长和张力都回到开局值。请检查模块 `gsb/batch50-go-game-other2-03` 的 `fishing_tension_solver.go`，把 `FishingTensionSolver` 的逐帧推进、张力与鱼体力结算、断线与上钩判定以及过程快照补齐；测试包名为 `task`，测试通过 `gsb/batch50-go-game-other2-03` 导入实现。

关键签名：

```go
NewFishingTensionSolver(cfg FishingConfig, durability int) (*FishingTensionSolver, error)
Start(seed uint64) error
Tick(in TickInput) (TickResult, error)
Tension() float64
Stamina() float64
LineLength() float64
State() string
Durability() int
TicksUsed() int
StruggleLevel() int
Abort() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `MaxTicks` 不大于 0、`BreakTension` 不大于 0、初始体力不大于 0 或耐久小于 1 时构造失败，返回 `ErrInvalidConfig`，不能返回半初始化实例。
2. 开局前调用 `Tick` 返回 `ErrNotStarted`；`Start` 之后状态为 `reeling`，已用帧数清零，鱼体力回到配置初值，线长回到初始值。
3. 同一帧同时要求收线与松线视为非法输入，返回 `ErrConflictingInput`，该帧不推进任何数值，也不消耗帧预算。
4. 收线帧张力按 `ReelStep` 增加，松线帧按 `SlackRelief` 回落但不低于 0；僵持帧按 `StruggleStep` 小幅累加，三种输入都只影响本帧结算。
5. 收线帧鱼体力按 `StaminaDrain` 下降，松线与僵持帧不扣体力；鱼体力最低为 0，不能出现负数。
6. 张力严格超过 `BreakTension` 时判为断线，状态置为 `broken`，本次不扣鱼竿耐久，之后的 `Tick` 与 `Start` 都返回 `ErrRoundOver`。
7. 鱼体力降到 0 且该帧处于收线状态时判为上钩，状态置为 `landed` 并扣 1 点耐久，返回结果里上钩标记为真。
8. 单局帧数达到 `MaxTicks` 仍未结束，下一帧返回 `ErrTickBudget`，状态保持不变，已用帧数不得越界。
9. `Abort` 把状态置为 `aborted` 并保留已用帧数；报废、断线或上钩之后再调用 `Tick` 一律返回 `ErrRoundOver`。
10. 耐久为 0 时 `Start` 返回 `ErrRodBroken`，不允许零耐久开局，也不能在开局时预扣耐久。
11. 张力恰好等于断线阈值时判为安全，只有严格超过才断线；鱼体力在收线窗口外耗尽时进入僵持而不直接判定成功，僵持期间只累加张力、不扣耐久。
12. 恢复快照发生在断线判定同一帧时，以快照前的状态继续推进，不重复扣耐久，也不把该帧的断线结论带回来；上钩同理，恢复后不得重复结算同一次上钩的奖励。

并发与上限约束：同一实例的推进、查询与快照读取要串行化，断线判定、耐久扣减与快照写入处在同一个临界区；`Snapshot` 覆盖状态、帧号、张力、体力、线长、耐久、鱼档位与种子，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏当前进度。单局帧数、张力上限与耐久都是硬上限，超限一律报错而不是静默截断，也不能靠无限累加绕过。

验收在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定帧号写死结果，并发与恢复自行构造场景核验，只做本地实现。
