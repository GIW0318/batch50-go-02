运营后台的短视频缩略图拼图连续三周返工：同一支长视频生成的雪碧图，第一次排成四页，隔天重跑变成五页，运营拿着旧图去配字幕，页序对不上；拼接报表里的取帧偏移有时为正有时为负，剪辑师按偏移回查原片又找不到画面；还有一批素材把片头片花拼进了首图，客户直接投诉。落点在模块 `gsb/batch50-go-game-av2-01` 的 `thumbnail_sprite_planner.go`，类型名 `ThumbnailSpritePlanner`，包名 `task`，测试经 `gsb/batch50-go-game-av2-01` 导入实现。

关键签名：

```go
NewThumbnailSpritePlanner(cfg SpriteConfig) (*ThumbnailSpritePlanner, error)
AddInterval(startMs, endMs int64) error
AddKeyframe(atMs int64, id string) error
Plan(durationMs int64) (SpritePlan, error)
TileAt(page, index int) (Tile, bool)
Grid(page int) (PageGrid, error)
PageCount() int
Budget() (BudgetReport, error)
Commit() error
Committed() bool
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 配置校验：`TileWidth`、`TileHeight`、`Columns`、`MaxTilesPerPage`、`MaxPixelsPerPage`、`TargetIntervalMs` 任一非正，构造时返回 `ErrInvalidConfig`，不得留下半成品计划。
2. `AddInterval` 登记需要避让的素材区间，例如片头、片尾和片花；结束不晚于开始或起点为负返回 `ErrInvalidInterval`；区间允许乱序登记，取点前统一合并。
3. `Plan` 的时长必须为正，否则返回 `ErrInvalidDuration`；取样点从零开始按 `TargetIntervalMs` 等分，落在避让区间内的点直接丢弃，不补点也不前移。
4. 每个取样点向前对齐到不晚于该点最近的关键帧，并在单块记录里写入对应的关键帧标识与偏移量；`AddKeyframe` 遇到时间倒序或同一时刻重复返回 `ErrKeyframeOrder`，标识为空白返回 `ErrInvalidKeyframe`。
5. 单页排布同时受图块数与像素总量两条预算约束，超限就拆页，不缩小单图尺寸；`Grid` 返回列数、按该页实际图块数向上取整的行数、图块数与像素数；`Budget` 汇总总图块数、总像素、页数以及每页的网格明细。
6. `TileAt` 按行优先下标取块，页号或下标越界时返回 false；`Grid` 的页号越界返回 `ErrPageOutOfRange`。
7. 取样时间点、页序与偏移在同样输入下必须可重复：同一视频连续两次生成计划，逐块比对必须完全一致。
8. `Commit` 之后计划不可变，再次 `Plan`、`AddInterval`、`AddKeyframe` 都返回 `ErrPlanCommitted`；重复 `Commit` 幂等成功，尚未生成计划就提交返回 `ErrNoPlan`。
9. 视频时长不足以填满最后一页时，最后一页保留空位，不得为了消除空位重排前面各页，页序与已定块位保持不变。
10. 图块数与像素预算同时超限时，先按拆页处理，只有拆页之后仍无法满足预算才考虑降采样，且降采样不得改写已生成的页序。
11. `Snapshot` 覆盖配置、避让区间、关键帧、页计划与提交标记；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，且不得破坏当前有效状态。

硬约束：一是上限硬顶，单页图块数与像素总量都不许靠四舍五入放宽，拆页后页数只增不减；二是幂等与顺序，同一视频重复生成必须逐块一致，提交后的计划任何人不得改写。并发取帧和读计划时，读方只能看到完整旧计划或完整新计划，不能读到半页。

验收时在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发与重启恢复请自行构造场景核验，只做本地实现。
