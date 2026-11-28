跑酷关卡里角色沿动画路线跑完一段后总是贴到墙边，换成原地动画后位移又叠了两次，续跑时同一段位移被重复累计；上下坡的竖直位移混进了水平速度，转向时朝向还会翻过大半圈。落点在 `gsb/batch50-go-game-render2-02` 的 `root_motion_extractor.go`，类型名 `RootMotionExtractor`，包名 `task`。

关键签名：

```go
NewRootMotionExtractor(cfg ExtractorConfig) (*RootMotionExtractor, error)
AddClip(spec ClipSpec) error
SetStepFrames(n int) error
Extract(clipID string) (ExtractResult, error)
StepDelta(clipID string, from, to int) (SegmentDelta, error)
InPlace(clipID string) ([]BoneFrame, error)
Rebase(clipID string, at int) error
LoopDelta(clipID string) (SegmentDelta, error)
MissingRoot(clipID string) (bool, string)
Stats(clipID string) (RootMotionStats, error)
Clips() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

需要落实的行为：

1. 片段标识空白、同一标识重复登记、根骨名为空白，都要在写入前拒绝，分别返回 `ErrEmptyClipID`、`ErrDuplicateClip`、`ErrRootBoneRequired`；单片段帧数受配置里的上限硬顶，超限返回 `ErrFrameLimit` 并且不登记该片段。
2. 步长只接受正整数，`SetStepFrames` 收到零或负数返回 `ErrInvalidStep`；步长决定一段增量跨多少帧。
3. `Extract` 按帧间隔累计根骨平移，只累计水平分量 X 与 Z，竖直分量不进入位移增量；每段增量的起止帧号要能对上原始帧序列。
4. 朝向只保留绕竖直轴的水平朝向角，解耦后按段写入 `YawDeg`；俯仰与横滚分量直接丢弃，水平朝向不参与位移累计。
5. `StepDelta` 给出闭区间两帧之间的位移与朝向差，from 大于 to 或下标越界返回 `ErrInvalidRange`。
6. `InPlace` 返回扣掉累计位移的原地化轨道，首帧位置落在原点。
7. 缺少根骨时 `Extract` 按零位移返回并记录原因，`MissingRoot` 给出布尔值与原因文本，两者口径一致。
8. `LoopDelta` 用首尾帧差值给出接缝补偿量，循环片段的累计位移加上该补偿后回到起点。
9. 同一片段重复 `Extract` 得到相同增量；`Stats` 给出帧数、段数、是否缺根骨、累计位移与循环次数，段数要与实际分段一一对应。
10. `Rebase` 把累计起点移到指定帧，续跑以该帧为零点；同一片段被重复 `Rebase` 时累计位移不翻倍，只在续跑路径生效。
11. 根骨带非均匀缩放时，先按缩放还原平移再解耦朝向，缩放系数不进入位移增量。
12. 循环片段首尾朝向差超过半圈时按最短弧取补偿，不能直接相减得到超过半圈的角度。

硬约束：抽取幂等，同一片段反复抽取得到相同增量，`Clips` 按登记顺序返回；`Rebase` 与续跑共用同一份累计量，重复调用不得把位移叠成两倍。快照与恢复要么整体生效要么完全不生效，`Snapshot` 覆盖片段、抽取结果与累计量，`Restore` 载荷损坏返回 `ErrBadSnapshot`，且不能破坏当前可用状态。帧数上限是硬边界，超限只能报错，不允许静默截断帧。

验收时在本包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定帧号写死结果；缩放根骨、过半圈朝向与重复续跑请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render2-02`，包名 `task`，实现文件 `root_motion_extractor.go`。在包目录执行：

```bash
go test ./...
```
