音频编辑器上线长录音波形后，剪辑师一直抱怨：放大到某个级别，鼓点的尖峰整段消失，缩回去又出现；录音边录边看时，每追加一秒界面就卡住重绘整条波形；把素材截短之后，波形尾巴还多出一截，标尺和声音对不上。落点在模块 `gsb/batch50-go-game-av2-04` 的 `waveform_peak_pyramid.go`，类型名 `WaveformPeakPyramid`，包名 `task`，测试经 `gsb/batch50-go-game-av2-04` 导入实现。

关键签名：

```go
NewWaveformPeakPyramid(fanout, levels int) (*WaveformPeakPyramid, error)
Build(samples []float64) error
Append(samples []float64) error
Level(level int) ([]PeakBucket, error)
LevelCount() int
BucketAt(level, bucket int) (PeakBucket, bool)
Range(level, from, to int) (PeakBucket, error)
Trim(sampleCount int) error
Samples() int
Reset() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 配置校验：聚合倍数至少为二，层数落在一到八之间，越界时构造返回 `ErrInvalidConfig`，不得先生成半套级别；倍数与层数确定之后，重建、追加和截断都沿用同一套参数，不允许中途改档。
2. `Build` 全量重建：第零级每若干采样一个桶，桶的最小与最大取区间内采样极值，计数为该桶实际采样数；采集到的顺序不得打乱。
3. 桶数按实际采样数向上取整；采样数为奇数时，最后一级末桶只含单点也照样成桶，不得把这个点丢掉。
4. 空桶填零：没有任何采样的桶最小与最大都记为零、计数为零；相邻级边界对齐，第 k 级一个桶正好覆盖第 k-1 级的若干桶，不许错位。
5. `Level` 返回该级桶集合，层号越界返回 `ErrLevelOutOfRange`；`LevelCount` 返回配置层数；`BucketAt` 越界时返回 false，不返回半个桶。
6. `Range` 在闭区间上合并最小、最大与计数；下标为负、越界或起止颠倒返回 `ErrRangeInvalid`。
7. `Append` 只重算受影响的末桶，结果必须与把老采样和新采样一起重建一致；空切片不改变任何状态。追加跨越当前块边界时只重算受影响末桶，不得整段重算。
8. `Trim` 同步裁剪所有级别；负值返回 `ErrInvalidSampleCount`，超过当前采样数返回 `ErrTrimBeyond`；截断到非桶边界时按整桶向上取整保留，各层长度必须一起收敛。
9. `Samples` 返回当前采样数；`Reset` 清空采样与全部级别但保留层数配置，重置后各级应为空而不是残留旧桶，之后还能继续追加新采样并从空级别重新长出来。
10. 并发读取与追加交错时，读方要么看到完整的旧级别，要么看到完整的新级别，不能读到半更新的桶或长度不一致的层。
11. `Snapshot` 覆盖倍数、层数、采样数与各级桶；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，且不得破坏当前有效状态。

硬约束：一是并发与原子性，新级别整份发布，读取期间不得出现半帧数据；二是容量与上限，层数与倍数固定封顶，追加与截断都不得让级别数量或桶数无界增长。

验收时在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发追加与重启恢复请自行构造场景核验，只做本地实现。
