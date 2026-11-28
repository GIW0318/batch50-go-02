质量打分服务升级后，值班同学发现同一路游戏直播的回放评分忽高忽低：画面明显发糊的十分钟被判成良好，反而在场景切换的一瞬间刷出冻结告警；纯黑过场被标成最模糊，评分曲线整段塌下去。问题出在解码后亮度平面的逐帧指标与时间聚合，落点 `gsb/batch50-go-game-av-05` 的 `video_quality_aggregator.go`，类型名 `VideoQualityAggregator`，包名 `task`。

关键签名：

```go
NewVideoQualityAggregator() *VideoQualityAggregator
SetFrameSize(w, h int) error
AddFrame(index int, pts int64, luma []byte, sceneCut bool) error
Blockiness(index int) (float64, error)
Blur(index int) (float64, error)
FreezeRatio() float64
BlackRatio() float64
Pool(method string) (float64, error)
Score() (float64, error)
Grade(score float64) string
SetWeights(w Weights) error
Reset() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 帧宽高各自取 8 到 4096，单帧像素数不超过一千六百七十七万七千二百一十六，越界返回 `ErrInvalidFrameSize`；没有设置尺寸之前送帧同样按该错误拒绝。
2. `AddFrame` 的亮度平面长度必须等于宽乘高，否则返回 `ErrFrameSizeMismatch`；帧序号必须严格递增，重复或回退返回 `ErrFrameOrder`；显示时间也必须严格递增，否则返回 `ErrPTSOrder`。
3. 窗口最多保留 256 帧，超出返回 `ErrFrameLimit`，不得淘汰旧帧来腾位置。
4. 块效应按块边界与非边界的梯度差计算，模糊按高频能量衰减估计，两者都归一化到零到一；查询未知序号返回 `ErrFrameNotFound`。
5. 冻结占比按连续帧差低于门限的时长累计，而不是按帧数直接相除；场景切点后的首帧不参与冻结累计，但它的块效应与模糊仍要计入聚合。
6. 黑帧占比是窗口内平均亮度不高于 16 的帧条数占比；纯黑帧的块效应按零处理，不能因为梯度全为零就被判成最高模糊。
7. `Pool` 支持 `mean`、`worst_pct`、`scene_weighted` 三种聚合，`mean` 与 `Score` 同值；最差百分位在样本不足时取实际最差值而不是补零；未知方法返回 `ErrUnsupportedPool`。
8. `Score` 按权重把四个归一化指标合成：块效应均值、一减模糊均值、一减冻结占比、一减黑帧占比，结果四舍五入到四位小数并截断到零到一；窗口为空返回 `ErrNoFrames`。
9. `Grade` 按 0.9、0.75、0.6、0.4 四道门槛返回 A、B、C、D，低于 0.4 返回 F。
10. `SetWeights` 要求每个权重在零到一之间且总和大于零，否则返回 `ErrBadWeights`；`Reset` 清空帧并恢复默认权重。
11. 帧尺寸必须全程一致，改变尺寸要清空窗口；`Snapshot` 覆盖尺寸、帧数据、权重与统计，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。
12. 同一窗口重复计算必须得到相同分数，输出按固定小数位稳定，不随遍历顺序或时间变化。

并发与容量约束：打分协程会与送帧协程并行，`Score`、`Pool` 与逐帧指标读取必须看到完整窗口，不能读到半帧写入的中间状态；窗口帧数与单帧像素数是硬上限，超限按确定错误码拒绝。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定帧数据写死结果。并发打分与快照恢复请自行构造场景核验，只做本地实现。
