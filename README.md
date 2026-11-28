周四晚团队副本开组，团长按职责下限编队，团里的玩家按职责报名，结果坦克位只报了两个，输出位却顶到了上限，进本后第二阶段有三人不在场，团长只能现场换人；连续两周被放进候补的成员这周直接没来，名单看起来和上周一模一样，报名截止后还有人在群里说自己被重复排进了名单。请检查模块 `gsb/batch50-go-game-other2-04` 的 `raid_roster_planner.go`，把 `RaidRosterPlanner` 的报名、职责配额、时段匹配、主力与候补轮换整理成可复现的名单；测试包名为 `task`，测试通过 `gsb/batch50-go-game-other2-04` 导入实现。

关键签名：

```go
NewRaidRosterPlanner(cfg RosterConfig) *RaidRosterPlanner
SignUp(s Signup) error
Withdraw(memberID string) error
CloseSignups() error
Plan(phases int) (RosterResult, error)
Roster() []string
Waitlist() []string
BenchStreak(memberID string) int
SignupCount() int
Reset() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 成员号为空白返回 `ErrBlankMember`；职责不是 `tank`、`healer`、`dps` 之一返回 `ErrUnknownRole`；可用时段为空返回 `ErrNoAvailability`，被拒报名不占任何名额。
2. 同一成员重复报名返回 `ErrDuplicateSignup`，已有职责、优先级与时段不能被覆盖，报名计数保持不变。
3. 报名截止后继续报名返回 `ErrSignupClosed`；重复截止按幂等处理返回 nil，不能把已截止状态翻回可报名。
4. 报名池超过总席位加候补上限时返回 `ErrWaitlistFull`，被拒报名既不占席位也不进候补，`SignupCount` 只统计被接受的报名。
5. 撤报名只移除该成员的报名并让 `SignupCount` 减一；撤一个没报名的人返回 `ErrUnknownMember`，已生成的名单不会因此自动重排。
6. `Plan` 必须在报名截止后调用，未截止返回 `ErrSignupClosed`，且不能已经生成过半份名单或改动报名池。
7. 名单人数固定为 `RosterSize`，同一成员最多占一个席位，名单与候补不得出现重复成员，两者合起来覆盖全部被接受的报名。
8. 同一职责内按优先级降序、同优先级按报名先后排序，优先级高的人先进主力；不同职责之间按坦克、治疗、输出的职责顺序成组排列。
9. 候补按与主力相同的排序规则排队，候补数量不超过 `MaxWaitlist`；被连续放入候补的成员在下一批次获得加权。
10. 同一批次重复调用 `Plan` 必须得到逐位一致的名单与候补，批次标识保持不变，底层报名池也不能被重排。
11. 某职责报名不足时允许低于下限，但不得用其他职责顶替该职责的上限；补位只能在同一职责内部进行。
12. 可用时段只覆盖部分战斗阶段的成员排在有完整时段成员之后；候补加权只影响同优先级内的顺序，不跨优先级插队。

并发与上限约束：同一批报名、撤报名与编队要串行化，席位预留与候补入队是同一个原子操作，不能出现同一成员被两个请求同时占位；已截止的报名池在编队期间只读，`Plan` 与 `Snapshot` 并发时只能看到完整旧名单或完整新名单。总席位、各职责上限、候补长度与时段重叠数都是硬上限，超限一律报错而不是静默截断。`Snapshot` 覆盖报名池、截止状态、上批名单、候补加权与批次标识，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏当前报名池。

验收在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定成员号写死结果，并发与恢复自行构造场景核验，只做本地实现。
