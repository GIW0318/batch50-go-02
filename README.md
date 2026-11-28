直播频道上线整点插播后，导播台连着出事：广告 cue 落在分片中间，切过去前三秒画面花屏；两条广告挨得太近，低优先级那条直接被吞掉，客户按合同追账；还有一晚连排了七条，超出当天总时长预算，播出日志里却没有任何拒绝记录。落点在模块 `gsb/batch50-go-game-av2-03` 的 `splice_cue_planner.go`，类型名 `SpliceCuePlanner`，包名 `task`，测试经 `gsb/batch50-go-game-av2-03` 导入实现。

关键签名：

```go
NewSpliceCuePlanner(cfg CueConfig) (*SpliceCuePlanner, error)
Align(atMs int64) int64
AddCue(id string, requestedMs, durationMs int64, priority int) (Cue, error)
SetPriority(id string, priority int) error
Validate() error
Window(fromMs, toMs int64) ([]Cue, error)
Commit() error
Cancel(id string, atMs int64) error
Cues() []Cue
Budget(dayStartMs int64) (int64, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 配置校验：`SegmentMs`、`MinGapMs`、`MaxCueMs`、`DailyBudgetMs` 必须全部为正，否则构造返回 `ErrInvalidConfig`。
2. `Align` 把请求位置向上取整到分片边界，已经对齐的原样返回；新建 cue 的起点取对齐结果，终点为起点加时长。
3. `AddCue` 的输入逐项把关：标识空白返回 `ErrInvalidCue`，重复标识返回 `ErrDuplicateCue`，时长非正返回 `ErrInvalidDuration`，时长超过单次上限返回 `ErrCueTooLong` 且不截断，优先级为负返回 `ErrInvalidPriority`，请求位置为负返回 `ErrNegativeTime`。
4. 新建 cue 处于待播状态，保留原始请求位置与时长，起点和终点必须落在分片边界上。
5. 冲突裁决先看优先级再看先后：与已有 cue 的窗口加上最小间隔后相交时，高优先级留在原位，低优先级顺延到下一个满足间隔的分片边界；顺延后仍无空位返回 `ErrNoSlot`，已有队列不得改动。相邻 cue 间隔小于下限且低优先级无处顺延时，按合并处理，把低优先级时长并入高优先级窗口尾部，不允许直接丢弃低优先级 cue。
6. 每日总时长是硬顶：同一播出日已排时长加新 cue 超过 `DailyBudgetMs` 时整批拒绝并返回 `ErrDailyBudgetExceeded`，已有队列一条都不许动；跨零点的预算按播出日开始时间归属，不按自然日切分。
7. `Commit` 成功后全部待播 cue 转为已提交，计划不可变；再次 `AddCue` 或 `SetPriority` 返回 `ErrPlannerCommitted`；重复 `Commit` 幂等成功。
8. `Cancel` 只对未开始的 cue 生效，取消后释放它占用的当日预算；未知标识返回 `ErrCueNotFound`，重复取消幂等。已经开始的 cue 被取消时标记为已生效，但不回滚已经播出的时长。
9. `Window` 返回与查询区间相交的 cue，按起点升序；起点不早于终点或区间倒序时返回 `ErrInvalidWindow`。
10. `Cues` 按起点升序返回全部记录（含取消标记）；`Budget` 返回指定播出日已排且未取消的总时长；`Validate` 要求任何时刻都不存在两个相交的插播窗口。
11. `Snapshot` 覆盖配置、cue 队列、提交状态与当日用量；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`，且不破坏当前有效状态。

硬约束：一是预算硬顶，单次时长与每日总量都不许靠顺延或合并绕过；二是幂等与不可变，重复提交同一条记录不得新增，提交后的计划不许改写。并发排 cue 与取消必须串行，读方只能看到完整旧队列或完整新队列。

验收时在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发排期与重启恢复请自行构造场景核验，只做本地实现。
