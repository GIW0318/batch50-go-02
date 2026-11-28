世界地图切到昼夜系统后，海边城邦连续三个白天都在下雨，玩家在同一场景里却看到山区被两套锋面叠加成暴雪；更麻烦的是服务器重启后，区域面板显示的剩余时长比实际多出一整段，危险提示还留着已经过期的锋面。请检查模块 `gsb/batch50-go-game-other2-05` 的 `weather_cycle_scheduler.go`，把 `WeatherCycleScheduler` 的昼夜阶段推进、锋面生成与区域传播、区域状态输出与快照恢复补齐；测试包名为 `task`，测试通过 `gsb/batch50-go-game-other2-05` 导入实现。

关键签名：

```go
NewWeatherCycleScheduler(cfg WeatherConfig, regions []string, adjacency [][]int) (*WeatherCycleScheduler, error)
Tick() (AdvanceResult, error)
AdvanceTo(tick int64) (AdvanceResult, error)
TickCount() int64
Phase() string
RegionState(id int) (RegionState, bool)
Regions() []RegionState
ActiveFronts() int
InjectFront(kind string, region int, duration int) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 区域列表为空返回 `ErrNoRegions`；邻接表行列数与区域数不一致，或存在单向邻居，返回 `ErrBadAdjacency`；区域数超过 `MaxRegions` 返回 `ErrRegionLimit`。
2. 初始 tick 为 0、阶段为 `day`；阶段只在 tick 边界切换，经过 `TicksPerPhase` 个 tick 才翻到 `night`，中途不出现半阶段。
3. 天气转移使用带种子的确定性表，同一份配置、同一初始状态推进同样的 tick 数必须得到完全一致的区域天气与剩余时长序列。
4. `InjectFront` 的区域越界返回 `ErrUnknownRegion`，持续时长不大于 0 返回 `ErrBadDuration`，活跃锋面数达到 `MaxFronts` 返回 `ErrFrontLimit`，被拒请求不改变任何区域状态。
5. 注入后该区域天气立即变为锋面类型，剩余时长等于注入时长，危险提示按锋面类型给出非空文本，区域阶段与全局阶段保持一致。
6. 每个 tick 活跃锋面向相邻区域传播一层，传播数量写进 `AdvanceResult`，传播深度不超过 `MaxSpread`；非相邻区域不得被直接点亮。
7. 锋面剩余时长归零时消散，消散数量写进 `AdvanceResult`，对应区域回到常态天气与空危险提示，消散后的名额立即释放。
8. `AdvanceTo` 推进到指定 tick，目标不大于当前 tick 返回 `ErrBackwardTick`；结果必须与逐个 `Tick` 完全一致，不能因为一次跨多帧而漏掉阶段切换。
9. `RegionState` 对越界区域返回 false 且不 panic；`Regions` 按区域号升序返回全部区域快照，供界面一次性渲染。
10. 锋面在 tick 边界恰好抵达相邻区域时在本 tick 入队，不推迟到下一 tick。
11. 两个锋面同时进入同一区域时按到达序号保留一个，另一个消散而不是叠加，区域天气只体现一个锋面。
12. 恢复快照后已过期的锋面立即消散，不补走传播流程，也不重复消耗传播步数。

并发与上限约束：同一世界的推进、注入与快照读取要串行化，锋面名额检查、区域天气写入与快照写入处在同一个临界区；`Snapshot` 覆盖 tick、阶段、区域天气、活跃锋面、到达序号与种子，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏当前世界状态。区域数、活跃锋面数与单 tick 传播步数都是硬上限，超限一律报错而不是静默截断。

验收在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定区域号写死结果，并发与恢复自行构造场景核验，只做本地实现。
