三消活动新关卡上线当晚，客服收到同一类战报：玩家把两颗宝珠对调，界面先闪出一组三连，随后整块棋盘错位，得分比同关卡的其他人低一截，重开一局又恢复正常；另有玩家在第三段连锁时掉线，回来看到棋盘上残留着几组没消掉的同色，下一步却直接结算了其中一部分。问题集中在模块 `gsb/batch50-go-game-other2-01` 的 `match3_cascade_resolver.go`，需要把 `Match3CascadeResolver` 的交换校验、消除、坍塌、补充与快照链路补齐；测试包名为 `task`，测试通过 `gsb/batch50-go-game-other2-01` 导入实现。

关键签名：

```go
NewMatch3CascadeResolver(cfg BoardConfig, tiles []int) (*Match3CascadeResolver, error)
Board() [][]int
Cell(c Coord) (int, error)
TrySwap(a, b Coord) (StepResult, error)
FindMatches() []MatchGroup
ClearMatches() (int, error)
Gravity() int
Refill() (int, error)
Resolve() (StepResult, error)
SetRefillQueue(vals []int) error
QueueRemaining() int
Undo() error
MovesLeft() int
Score() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 棋盘宽高均不小于 3，颜色数不小于 3，格子总数必须等于宽乘高，取值落在 1 到颜色数之间，初始棋盘既不能有空洞也不能已经存在三连；任一条件不满足返回 `ErrInvalidBoard`，构造不得留下半成品实例。
2. `Cell` 越界返回 `ErrOutOfBounds`；交换只接受上下左右相邻的两格，斜向、同一格都返回 `ErrNotAdjacent`，校验必须在改动棋盘之前完成。
3. 交换之后横竖都没有三连时，必须把两格换回去并返回 `ErrNoMatch`，棋盘、得分与剩余步数都要保持交换前的值。
4. 交换成立时扣一次移动预算并完成对调，本步的消除与计分交给后续步骤；剩余步数为 0 时任何交换都先返回 `ErrMoveBudget`，不再判定匹配。
5. 横连与竖连都按从上到下、从左到右的固定顺序识别，每条连线只返回一个匹配组，组内给出坐标列表以及横向、纵向标记，不重复计分。
6. 每消除一格记 10 分，第 k 波按 k 倍记；`ClearMatches` 只把匹配格置空并返回消除格数，不做下落也不补格，空洞统一用 0 表示。
7. `Gravity` 逐列把残余格子压到底部并返回真正移动过的格子数；`Refill` 在 `SetRefillQueue` 预置的确定性队列上按列从左到右、同列自下而上取色填洞，返回填充个数。
8. `Resolve` 在没有匹配时是空操作，返回零得分与 nil 错误；有匹配时按波次循环执行消除、坍塌与补充，波次计数从 1 开始，总分累加进实例得分。
9. 一次交换同时形成横竖两条匹配时只生成一个特殊块，特殊块类型按交叉形状裁决，不要按两条连线各生成一个。
10. 补充队列耗尽后继续用同一种子续生成，同一局重放时补充顺序与结果必须完全一致，不能引入时间或随机源。
11. 级联达到 `MaxCascade` 后剩余匹配保留到下一步处理，不要在同一次请求里继续往下结算。
12. `Undo` 回到最近一次成功交换前的棋盘、得分与剩余步数；没有可回退的交换时返回 `ErrNoUndo`，且不能把快照之外的计数一起回滚。

并发与上限约束：同一实例的交换、消除与快照读取要串行化，预算检查、棋盘修改与快照写入处在同一个临界区；`Snapshot` 覆盖棋盘、得分、剩余步数、待处理匹配、补充队列游标与种子，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏当前棋盘。移动预算、最大波次、棋盘尺寸与补充队列长度都是硬上限，超限一律报错而不是截断。

验收在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定棋盘点位写死结果，并发与恢复自行构造场景核验，只做本地实现。
