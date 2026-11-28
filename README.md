夜战场景换成探针体积光照后，角色走过帐篷边缘时整块地面忽明忽暗，换装界面里的金属反光会变成一片死黑；同一位置连续采样两次亮部对不上，探针改过名字之后旧单元还在参与插值；某个坏掉的探针把整个单元的颜色拖成 NaN，画面直接黑屏。问题落在探针网格的插值与失效降级上，落点 `gsb/batch50-go-game-render-04` 的 `light_probe_interpolator.go`，类型名 `LightProbeInterpolator`，包名 `task`。

关键签名：

```go
NewLightProbeInterpolator(cfg ProbeConfig) *LightProbeInterpolator
AddProbe(id string, pos Vec3, sh []float64) error
RemoveProbe(id string) error
SetCell(cellID string, probes [4]string) error
CellAt(pos Vec3) (string, error)
Sample(pos Vec3) (Sample, error)
Weights(pos Vec3) ([4]float64, error)
MarkInvalid(id string) error
ClearInvalid(id string) error
IsInvalid(id string) bool
Rebuild() error
ProbeCount() int
CellCount() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 标识空白、坐标非有限、球谐长度与配置不符都要在写入前拒绝，分别返回 `ErrBlankProbeID`、`ErrInvalidPosition`、`ErrInvalidSH`；探针总数受上限硬顶，超限返回 `ErrProbeLimit`。
2. 同一标识重复加入返回 `ErrDuplicateProbe`；`RemoveProbe` 对未知标识返回 `ErrUnknownProbe`，并连带删除引用它的单元。
3. 单元标识空白返回 `ErrBlankCellID`，四个位置必须是四个互不相同的已存在探针，重复成员返回 `ErrDuplicateCellMember`，未知探针返回 `ErrUnknownProbe`；单元数受上限硬顶。
4. 同一单元标识重复登记按更新处理；四点必须构成有体积的四面体，四点共面的退化单元返回 `ErrDegenerateCell`，不能产生 NaN 权重。
5. 位置落在单元内时按重心坐标给权重，顺序与 `SetCell` 的探针顺序一致，权重和归一为一，`CellAt` 返回所属单元。
6. 位置落在所有单元之外时 `Weights` 返回 `ErrOutsideCells`，`Sample` 回退到最近的有效探针并在结果里标记回退。
7. 单元边界上的点按固定规则归入确定单元，同一位置多次查询与遍历顺序无关。
8. `Sample` 返回加权后的球谐系数与权重；单元内四个探针都有效时，结果就是四个探针的加权和。
9. `MarkInvalid` 把探针标记为失效，重复标记幂等；失效探针不参与加权，其权重按相邻有效探针的比例重分配，结果带降级标记且每次采样最多出现一次；`ClearInvalid` 恢复为有效。
10. `Rebuild` 在没有单元时返回 `ErrNoCells`，有单元时重建索引并成功返回；`ProbeCount` 与 `CellCount` 如实反映当前数量。
11. `Snapshot` 覆盖探针、球谐、单元、失效标记与索引；`Restore` 后采样结果与快照时一致，损坏负载返回 `ErrBadSnapshot`，且不得破坏当前状态。

并发、容量与恢复约束：采样与标记失效会被渲染线程和资源线程同时调用，读方不得看到半份探针表，权重求和必须在同一份快照上完成；探针数与单元数是硬顶，超限只能报错；快照整体替换，失败不留半份状态。

验收时在本包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定坐标写死结果。退化单元、边界归属、并发采样与快照恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render-04`，包名 `task`，实现文件 `light_probe_interpolator.go`。在包目录执行：

```bash
go test ./...
```
