转码集群上线新的参考帧管理后，动作片里快速摇镜的段落开始出现顺序错乱的画面：解码器把晚到的帧先送出去，播放器又倒回来补一帧，观众看到的是来回跳的残影；某路流丢了一个包之后，后面的帧干脆全部被判成不可解码，回放服务器日志里同一个显示时间还被输出了两次；同一批素材重跑两次，坏帧出现的位置竟然还不一样。问题出在解码图像缓冲的槽位分配、参考标记与输出重排，落点 `gsb/batch50-go-game-av-02` 的 `dpb_slot_ledger.go`，类型名 `DpbSlotLedger`，包名 `task`。

关键签名：

```go
NewDpbSlotLedger() *DpbSlotLedger
SetCapacity(n int) error
Decode(pic Picture) (Slot, error)
MarkReference(slot int, longTerm bool, id int) error
UnmarkReference(slot int) error
Bump() ([]Slot, error)
OutputReady() []Picture
Flush() []Picture
SetReorderDepth(n int) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. `SetCapacity` 只接受 1 到 16，越界返回 `ErrInvalidCapacity`；容量不得缩到当前占用以下。
2. `Decode` 分配编号最小的空闲槽位，返回槽位索引、帧号、显示时间与参考标记。
3. 同一帧号重复解码返回 `ErrDuplicateFrame`，已有图像与统计不得变动。
4. 帧号不连续时按缺口数量补占位；单次跳跃最多补 8 个，超出返回 `ErrPlaceholderLimit`。
5. 槽位全满时按滑窗规则顶出最旧的短期参考；没有可顶出的参考时返回 `ErrCapacityExceeded`，不允许覆盖现有图像。
6. `MarkReference` 只能标记已占用的槽位，未知槽位返回 `ErrSlotNotFound`；长期参考上限为容量的一半且至少为 1，超限返回 `ErrLongTermLimit`。
7. `UnmarkReference` 让槽位立刻回到可复用集合。
8. `Bump` 按显示顺序输出待出队的图像，只保留重排深度以内的最新若干帧。
9. `OutputReady` 按显示顺序返回全部待输出图像，不改变状态。
10. `Flush` 一次排空全部待输出图像，并清空槽位与计数。
11. IDR 到达时清空全部槽位与长期参考标记，IDR 自身占用一个槽位。
12. `SetReorderDepth` 只接受 0 到 8；`Snapshot` 要覆盖槽位、参考标记、待输出队列与计数，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与容量约束：多路解码协程会同时调用 `Decode`、`MarkReference` 与 `Stats`，槽位分配和参考计数必须在同一个临界区内完成，读方拿到的统计要么是完整旧状态、要么是完整新状态，不能出现容量为零、计数互相矛盾的半成品；槽位容量、长期参考数与占位帧数都是硬上限，超限一律按确定错误码拒绝，不得淘汰已有图像来腾位置；各类计数要与快照保持一致，恢复之后再解码不能重复使用已被长期参考占用的编号。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定帧号写死结果。评审只看行为口径，不限定内部数据结构与遍历顺序。多路并发解码与快照恢复请自行构造场景核验，只做本地实现。
