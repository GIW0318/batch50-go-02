院线音视频产线把预告片下混成立体声后，客服收到两类投诉：一类是台词变闷、人声被音乐盖住，另一类是环绕声里的雨声跑到左耳轰了一下就削顶失真；同一份素材在 7.1 和 5.1 两条产线上出来的响度还对不上，切换布局后旧矩阵的系数还残留了一部分。问题集中在下混矩阵的系数处置与余量核算，落点 `gsb/batch50-go-game-av-03` 的 `surround_downmix_planner.go`，类型名 `SurroundDownmixPlanner`，包名 `task`。

关键签名：

```go
NewSurroundDownmixPlanner() *SurroundDownmixPlanner
SetLayout(layout string) error
SetTarget(target string) error
SetCoefficients(ch string, gains []float64) error
SetLfeMode(mode string) error
SetNormalization(mode string) error
Downmix(block []float32, frames int) ([]float32, error)
Peak() float64
SetHeadroom(db float64) error
Explain() (Matrix, error)
Reset() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 布局只支持 `5.1`、`7.1`、`mono`，声道顺序依次是 L、R、C、LFE、Ls、Rs 以及 7.1 追加的 Lb、Rb；单声道布局只有一个声道。其余取值返回 `ErrUnsupportedLayout`。
2. 目标只支持 `stereo` 与 `mono`，其余返回 `ErrUnsupportedTarget`；`stereo` 的目标声道是 L、R。
3. `Downmix` 的输入是交错排列的源声道样本，长度必须等于帧数乘源声道数，帧数必须为正，否则分别返回 `ErrBlockLengthMismatch` 与 `ErrFrameRange`；输出按目标声道交错排列。
4. 默认系数为前置左、右各自一比一进入同侧；中置以约零点七零七同时进入两侧；环绕以约零点七零七进入同侧、以负的同样幅度进入对侧；单声道布局到单声道目标按一比一直通。
5. `SetCoefficients` 只接受当前布局里的源声道名和长度等于目标声道数的增益数组，增益须为有限值且绝对值不超过四，否则返回 `ErrBadCoefficients`。
6. `SetLfeMode` 支持 `off`、`passthrough`、`attenuated`：关闭时 LFE 该路在矩阵里按零增益参与，而不是按一比一直通；直通与衰减分别给出满幅与半幅。
7. `SetNormalization` 支持 `none` 与 `auto`；自动归一化按所有声道同时满幅的最坏组合估算整体增益，保证峰值不超过余量，不按实际输入峰值做事后回退。
8. `Peak` 返回最近一次下混输出的最大绝对值，尚未下混时为零。
9. `SetHeadroom` 只接受负六十到零分贝，越界返回 `ErrHeadroomRange`。
10. `Explain` 返回当前生效矩阵的源声道、目标声道与二维增益表，行对应源、列对应目标。
11. `Reset` 把布局、目标、LFE 处置、归一化与余量恢复为默认值。
12. `Snapshot` 覆盖上述配置与系数表，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与容量约束：矩阵系数与余量的修改要整体生效，`Downmix` 与修改并发时只能看到修改前或修改后的完整矩阵，不能一半新一半旧；单次调用帧数上限为六万五千五百三十六，源声道数最多八个，块长度与帧数不匹配时整块拒绝而不是截断处理。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定样本写死结果。产线要求同一片段每次都能复现同一组系数。并发下混与快照恢复请自行构造场景核验，只做本地实现。
