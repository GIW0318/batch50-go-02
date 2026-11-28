剪辑师反馈节目切换时右声道总有一下爆音，交叉淡化听起来像硬切；同一段素材第二次排期时重叠长度忽然从两百采样变成八百，导出后又对不上波形；还有一档整点节目连切三次，中间那段被前后两次淡化同时压住，导播只能临时手切。落点在模块 `gsb/batch50-go-game-av2-02` 的 `audio_crossfade_scheduler.go`，类型名 `AudioCrossfadeScheduler`，包名 `task`，测试经 `gsb/batch50-go-game-av2-02` 导入实现。

关键签名：

```go
NewAudioCrossfadeScheduler(cfg CrossfadeConfig) (*AudioCrossfadeScheduler, error)
RegisterClip(c Clip) error
SetOverlap(from, to string, samples int) error
Schedule(from, to string, atSample int64) (Fade, error)
GainAt(fadeID string, position float64) (GainPair, error)
Splice(fadeID string) (SpliceResult, error)
Validate() error
Cancel(fadeID string) error
Stats() SchedulerStats
Fades() []Fade
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 配置校验：`MinOverlapSamples` 为正、`MaxOverlapSamples` 不小于最小、`DefaultOverlapSamples` 落在两者之间，任一不满足时构造返回 `ErrInvalidConfig`。
2. `RegisterClip` 拒绝标识空白、采样率非正、长度非正的素材并返回 `ErrInvalidClip`；同一标识重复登记返回 `ErrDuplicateClip`，先登记的素材不得被覆盖。
3. `SetOverlap` 只接受区间内的采样数，低于最小或高于最大返回 `ErrOverlapOutOfRange`；改写只影响之后的新计划，已排定的淡化窗口不得变动。
4. `Schedule` 起止素材相同返回 `ErrSameClip`，任一素材未登记返回 `ErrInvalidClip`，起点为负返回 `ErrNegativePosition`；成功时起点即窗口起点，终点为起点加重叠长度，重叠默认取配置值。两段素材采样率不同时，重叠长度按较高采样率折算，折算结果仍受上限硬顶。
5. 同一对素材、同一位置重复排期必须幂等，返回同一条淡化记录，计划条数保持不变。
6. 新淡化与已有淡化在采样轴上相交时返回 `ErrFadeConflict`，原计划整份保留，条数与窗口都不许改动；连续三次切换时中间段会被前后两次淡化同时覆盖，这种情况同样拒绝并保留原计划。
7. `GainAt` 的进度只接受零到一之间，越界返回 `ErrPositionOutOfRange`；增益沿等功率曲线变化，出向与入向的平方和恒为一，出向随进度单调下降。
8. 重叠两端的增益必须精确落在零与一，比较时按容差判定，不允许靠四舍五入蒙过。
9. `Splice` 遇到重叠区跨越素材边界时按较短一侧截断，窗口终点不超过起点加目标素材剩余长度，并给出截断标记与剩余可用采样数。
10. `Validate` 要求所有生效淡化两两不相交，任意采样时刻只有一段主音轨；`Cancel` 只对未开始的淡化生效，未知标识返回 `ErrFadeNotFound`，重复取消幂等；`Stats` 汇总总条数、生效条数、重叠总量与截断次数。
11. `Snapshot` 覆盖配置、素材表、淡化记录、覆盖设置与取消标记；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，且不破坏当前有效状态。

硬约束：一是区间独占，同一采样点只允许一段主音轨，淡化窗口两两不得相交；二是幂等与上限，重复排期不得新增记录，重叠长度受配置上限硬顶。并发排期与读计划时只能看到完整旧计划或完整新计划，取消与排期交错也不能留下半条记录。

验收时在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发排期与重启恢复请自行构造场景核验，只做本地实现。
