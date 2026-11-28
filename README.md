周五傍晚排班表刚发出来，值班群里就吵开了：同一名同学被排在两个首尾相接的班次上，节假日那几段没人愿意接，换班在群里口头说好之后系统里的班次却一直没换；更麻烦的是上一轮夜班交接只留在聊天记录里，到底谁接手了哪一段班次说不清。请在模块 `gsb/batch50-go-infra-sre-02` 的 `oncall_shift_planner.go` 中完善 `OncallShiftPlanner`，包名 `task`，测试经 `gsb/batch50-go-infra-sre-02` 导入，把排班均衡、换班审批与交接记录收成一套可追溯的实现。

关键签名：

```go
NewOncallShiftPlanner(limits Limits) *OncallShiftPlanner
AddMember(m Member) error
AddShift(s Shift) error
Assign(from, to int64) ([]Slot, error)
Swap(a, b SlotRef) ([]Slot, error)
Approve(swapID string) error
Cancel(swapID string) error
Handoff(slot SlotRef, note string) error
Load(from, to int64) (map[string]int, error)
SetFairness(f Fairness) error
SetNow(at int64) error
Members() []Member
PendingSwaps() []SwapRequest
Handoffs() []Handoff
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddMember` 拒绝空白标识与重复标识，分别返回 `ErrBlankMember` 与 `ErrMemberExists`；成员数是硬上限，超限返回 `ErrMemberLimit`，既有成员不变。
2. `AddShift` 拒绝空白标识、非正区间与负起点，分别返回 `ErrBlankShift` 与 `ErrInvalidShift`；重复标识返回 `ErrShiftExists`，班次数超限返回 `ErrShiftLimit`。
3. `Assign` 只填补尚未排人的班次，按开始时间升序输出；已经排好的班次在再次调用时保持原成员不动。
4. 排班先补齐无人班次，再按加权总时长均衡：同一成员不得承担首尾相接或时间重叠的相邻班次，节假日班次按配置权重计入负载；这条限制只作用于相邻班次，不扩展到同一天里不相邻的其他班次。
5. 起止相等、起点大于终点或区间为空时返回 `ErrInvalidRange`，并且不得改动任何班次的成员。
6. `Load` 按区间统计每个成员的加权负载，只统计开始时间落在 `[from,to)` 内的班次。
7. `Swap` 生成待审批请求并返回两个槽位交换后的预览，原班次在审批通过前保持不动；同一对槽位重复提交返回 `ErrSwapExists`，待审批数超限返回 `ErrPendingLimit`。
8. `Approve` 只对待审批请求生效，生效后两个槽位成员互换；请求不存在返回 `ErrSwapNotFound`；审批超时按拒绝处理并保留原班，不自动改派。
9. `Cancel` 撤销待审批请求，已生效的换班不因单方撤销而回退；撤销后再审批同一请求返回 `ErrSwapNotFound`。
10. `Handoff` 必须绑定存在的已排人槽位与非空备注，分别返回 `ErrSlotNotFound`、`ErrSlotUnassigned` 与 `ErrBlankNote`，记录时间取当前时刻；重复交接按班次与接手人幂等，不追加第二条记录。
11. `Snapshot` 覆盖成员、班次、已生效排班、待审批请求、交接记录与公平参数，`Restore` 整份替换；损坏数据返回 `ErrBadSnapshot`，且不破坏当前表。

硬约束：

- 并发与原子性：`Assign`、`Swap`、`Approve` 与 `Snapshot` 会并发发生，读方只能看到完整的一张表；上限校验与写入在同一个临界区完成，超限不能留下半个成员或半个班次。
- 幂等与顺序：同一区间重复排班不重新洗牌，已生效的换班不因撤销或超时自动回退。
- 容量上限：成员数、班次数与待审批换班数都是硬顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发排班与重启恢复请自行构造场景核验，只做本地实现。
