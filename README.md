周五晚间的赛事回放导出流水线出了岔子：同一段比赛录像，剪辑台按 29.97 丢帧标注的入点，转码机读出来差了整整两秒，慢动作片段的首尾对不上；跨零点之后的加时赛区间被算成了将近一整天，统计报表里的时长直接爆表。值班同学换了两台机器复跑，偏差稳定复现，说明不是偶发抖动，而是换算口径本身写错了。问题集中在时间码换算这一层，落点 `gsb/batch50-go-game-av-01` 的 `smpte_timecode_arbiter.go`，类型名 `SmpteTimecodeArbiter`，包名 `task`。

关键签名：

```go
NewSmpteTimecodeArbiter() *SmpteTimecodeArbiter
SetRate(rate string) error
ToFrames(tc string) (int64, error)
FromFrames(n int64) (string, error)
Add(tc string, frames int64) (string, error)
Duration(from, to string) (int64, error)
Compare(a, b string) (int, error)
Validate(tc string) error
Normalize(tc string) (string, error)
SetWrap(enabled bool) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 支持的时基只有 `23.976`、`24`、`25`、`29.97`、`29.97df`、`30`、`59.94`、`59.94df`，其余标注一律返回 `ErrUnsupportedRate`，不得悄悄回退到默认时基继续换算。
2. 时间码固定为 `HH:MM:SS:FF`，小时取 0 到 23、分与秒取 0 到 59，帧位上限随当前时基的名义帧率变化；越界、缺段、非数字都返回 `ErrInvalidTimecode`。
3. `Normalize` 去掉首尾空白并把各段补齐两位；段数不对或数值越界时返回 `ErrInvalidTimecode`。
4. `ToFrames` 返回从 `00:00:00:00` 起算的帧序号；非丢帧时基按名义帧率编号，丢帧时基要剔除被跳过的帧号。
5. 29.97 丢帧在每个整分钟跳过 00、01 两个帧号，因此这两个帧号本身不合法，校验时必须拒绝。
6. `FromFrames` 是 `ToFrames` 的逆映射，负数和达到整日帧数的值都返回 `ErrFrameRange`，最大合法值对应 `23:59:59:xx`。
7. `Add` 在整日内回绕，负数表示向前回退，结果始终落在合法区间内。
8. `Duration` 给出起点到终点的正向距离；未开启回绕时终点早于起点返回 `ErrBackwardRange`。
9. `Compare` 按帧序号比较并返回 -1、0、1，不允许按字符串比较。
10. `SetWrap` 控制跨零点区间的处理方式，切换只影响后续调用。
11. 59.94 丢帧的跳号数量与整日有效帧数按自己的时基规则核算，不能套用 29.97 的常数。
12. `Snapshot` 覆盖时基、回绕开关与内部序号；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，失败时当前状态必须保持不变。

并发与容量约束：换算方法会被多路导出任务同时调用，`SetRate` 与换算之间必须保持原子，读方只能看到切换前或切换后的完整时基，不能读到一半新一半旧；帧序号在整日区间内封闭，`Add` 的偏移量再大也只能落在零到整日帧数减一之间，不允许溢出或落出区间；整日帧数与每分钟跳号数量必须随当前时基重新核算，换一个时基后不得沿用上一套表。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定时间码写死结果。并发换算与快照恢复请自行构造场景核验，只做本地实现。
