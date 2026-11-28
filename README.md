开放世界角色跑动时手臂抖动、回放时膝盖反折，问题都压在动画压缩这一层。美术按逐帧烘焙的通道交给运行时压成关键帧轨道后，重建姿态在中间帧明显偏离原采样，四元数通道偶尔整段翻面；循环走路的接缝每圈都跳一下，长通道压到一半进程被热重启，恢复回来轨道少了一截。落点在 `gsb/batch50-go-game-render2-01` 的 `animation_curve_compactor.go`，类型名 `AnimationCurveCompactor`，包名 `task`。

关键签名：

```go
NewAnimationCurveCompactor(cfg CompactorConfig) (*AnimationCurveCompactor, error)
AddChannel(spec ChannelSpec) error
SetTolerance(tol float64) error
Compress(channelID string) (ChannelStats, error)
CompressAll() ([]ChannelStats, error)
Evaluate(channelID string, at float64) (Vec4, error)
LoopPin(channelID string) error
Keys(channelID string) ([]Sample, error)
Stats(channelID string) (ChannelStats, error)
Trim(channelID string, maxKeys int) error
Channels() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

需要落实的行为：

1. 通道标识为空白、同一标识重复登记、样本时间戳非严格递增，都要在写入前拒绝，分别返回 `ErrEmptyChannelID`、`ErrDuplicateChannel`、`ErrSampleOrder`，已有通道不受影响。
2. 容差只接受正数，`SetTolerance` 收到零或负数返回 `ErrInvalidTolerance`；容差是每个分段重建误差的上限，同一通道在更紧的容差下必须保留更多关键帧。
3. 标量通道按相邻关键帧线性插值重建，四元数通道按最短弧插值并在输出前单位化，`Evaluate` 取两个关键帧正中的时刻要落在中间姿态上。
4. 压缩只按分段最大重建误差删点，单调线性通道压完只留两端两个关键帧，`ChannelStats` 要如实给出输入点数、关键帧数、删除数与实际最大误差。
5. 压缩之前调用 `Evaluate` 返回 `ErrNotCompressed`；未知通道的查询与压缩返回 `ErrUnknownChannel`。
6. `CompressAll` 给每个已登记通道各出一份统计，条数与通道数一致，顺序按登记顺序而不是映射遍历顺序。
7. `Trim` 把关键帧压到给定上限以内，两端关键帧必须保留，上限小于二时返回 `ErrTrimTooSmall`。
8. 循环通道经 `LoopPin` 固定首尾两端，接缝两侧的重建值不得因删点而回跳。
9. 单通道采样点数超过分块窗口时按窗口推进压缩，窗口交接处复用上一个窗口的末关键帧，不额外插入新的关键帧。
10. 四元数在计算误差前先做半球连续化，同一姿态的正负两种四元数表示不能被当成大误差。
11. 快照覆盖通道登记、原始样本、关键帧、容差与循环标记，恢复后 `Keys` 与 `Stats` 和快照时一致；负载损坏返回 `ErrBadSnapshot`，且不能破坏当前可用状态。
12. 快照允许在压缩中途保存，恢复后继续压缩，最终关键帧轨道与不间断压缩逐字段相同。

硬约束：压缩过程不带全局可变状态，同一输入反复压缩得到逐字段相同的关键帧轨道；快照与恢复要么整体生效要么完全不生效，恢复期间读方不得看到只装了一半的通道表。关键帧数与容差都是硬边界，超限只能报错，不允许静默截断样本。

验收时在本包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定时间戳写死结果；循环接缝、正负四元数与中途快照恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render2-01`，包名 `task`，实现文件 `animation_curve_compactor.go`。在包目录执行：

```bash
go test ./...
```
