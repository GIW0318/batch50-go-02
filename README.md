剪辑时间线上线吸附之后，剪辑师反馈三件事：拖片段时明明对准了标记，松手却跳到隔壁网格线；两个机位标记中间的位置，每次吸附到不同的一条，回放时构图来回变；把几个联动片段挪到零点左边以后，整组一起偏了一截，音画对位全错。落点在模块 `gsb/batch50-go-game-av2-05` 的 `timeline_snap_resolver.go`，类型名 `TimelineSnapResolver`，包名 `task`，测试经 `gsb/batch50-go-game-av2-05` 导入实现。

关键签名：

```go
NewTimelineSnapResolver(cfg SnapConfig) (*TimelineSnapResolver, error)
SetGrid(gridMs int64) error
SetTolerance(tolerancePx float64) error
SetZoom(zoom float64) error
AddMarker(id string, atMs int64, kind string, priority int) error
RemoveMarker(id string) error
Snap(refMs int64) (SnapResult, error)
Move(clipID string, toMs int64) (SnapResult, error)
AddToGroup(groupID, clipID string, offsetMs int64) error
GroupClips(groupID string) []string
Position(clipID string) (int64, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 配置校验：网格间距、像素容差、每像素毫秒数必须全部为正，否则构造返回 `ErrInvalidConfig`。
2. `SetGrid`、`SetTolerance`、`SetZoom` 的非法值分别返回 `ErrInvalidGrid`、`ErrInvalidTolerance`、`ErrInvalidZoom`；有效容差按像素容差乘每像素毫秒数、再除以缩放级别换算成时间单位。
3. `AddMarker` 逐项把关：标识空白返回 `ErrInvalidMarker`，类别只接受标记与片段边缘两种、其余返回 `ErrInvalidKind`，位置为负返回 `ErrNegativeTime`，重复标识返回 `ErrDuplicateMarker`；每条标记登记时记录创建序号。
4. `RemoveMarker` 对未知标识返回 `ErrMarkerNotFound`，移除之后该点不再参与裁决。
5. `Snap` 的候选包括网格线、标记和片段边缘，只有落在有效容差内的候选才参与比较，网格线的优先级最低。
6. 裁决先比优先级，高者胜出；优先级相同取距离更近者；距离仍然相同取创建序号更早者。参考点落在两个标记正中间时，按创建顺序取先创建的那一个。没有任何候选落在容差内时返回未吸附，位置保持参考点原值。
7. `Move` 先解析吸附目标再落位；同一个目标重复移动必须幂等，位置与返回值都不变。
8. `AddToGroup` 记录组内相对偏移，联动片段整组只吸附一次，组内相对偏移保持不变；同一片段重复入组返回 `ErrDuplicateMember`。联动组跨越时间线零点时，网格吸附按绝对时间计算，不能按相对偏移平移。
9. 缩放级别改变后，既有吸附结果不回溯重算，只有之后的解析才使用新容差。
10. `Snapshot` 覆盖网格、容差、缩放、标记及其创建序号、联动组与片段位置；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，且不得破坏当前有效状态。

硬约束：一是顺序与幂等，候选裁决必须严格按优先级、距离、创建序号的次序给出唯一结果，重复移动不得改变落点；二是快照恢复，组内偏移、标记序号和片段位置必须一起恢复，恢复后再次吸附的结果要和快照前一致。并发加标记与吸附时，读方只能看到完整旧候选集或完整新候选集。

验收时在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发编辑与重启恢复请自行构造场景核验，只做本地实现。
