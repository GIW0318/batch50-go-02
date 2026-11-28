新赛季开放师徒系统后，客服工单集中爆发：有的玩家和师傅反复点拜师，界面提示成功但师徒面板里出现两条记录；有的徒弟已经跟三个师傅同时挂着关系，师傅名额也被超额占用；出师那天奖励邮件发了两封，仓库里多出一份同款坐骑；更麻烦的是，玩家在解除关系当天就重新拜师，系统照着自然日判断冷却，凌晨解除的玩家直接绕过了二十四小时限制。运维重启服务器后，师徒关系与任务进度全部清零，客服只能凭截图手工补发。

改动落在模块 `gsb/batch50-go-game-otherfix-01` 的 `mentor_apprenticeship_ledger.go`，类型 `MentorApprenticeshipLedger`，包名 `task`，只用标准库。关键签名：

```go
NewMentorApprenticeshipLedger(cfg Config) *MentorApprenticeshipLedger
Config.Validate() error
SetNow(now time.Time)
Register(mentorID, apprenticeID string) error
Progress(mentorID, apprenticeID, task string, delta int) error
Graduate(mentorID, apprenticeID string) (Reward, error)
Terminate(mentorID, apprenticeID, reason string) error
Status(mentorID, apprenticeID string) (Relation, bool)
Apprentices(mentorID string) []string
CooldownUntil(mentorID, apprenticeID string) (time.Time, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
Stats() Stats
```

处理口径：

一、配置必须自洽：师傅等级门槛、单师傅徒弟名额、单徒弟师傅数量、任务条目上限、任务目标值任一非正，必做任务列表为空，冷却小时数为负，或玩家名册为空，校验按 ErrInvalidConfig 拒绝。

二、拜师双方标识空白或相同返回 ErrBadRelation；名册里查不到的玩家返回 ErrPlayerUnknown；跨服返回 ErrServerMismatch；师傅等级低于门槛或师傅等级不高于徒弟返回 ErrLevelTooLow。

三、同一对师徒已存在活跃关系返回 ErrAlreadyBound；师傅在册活跃徒弟达到名额返回 ErrMentorFull；徒弟同时挂的活跃师傅达到上限返回 ErrApprenticeBusy；失败的请求不得留下半条关系或占用名额。

四、成功拜师写入活跃关系，记录开始时刻，任务进度为空表，师傅的徒弟列表按拜师顺序追加。

五、任务进度按任务名累加，单次增量必须为正，否则返回 ErrBadDelta；未知关系返回 ErrRelationNotFound；已出师或已解除的关系返回 ErrRelationClosed。

六、单个关系最多记录配置允许的任务条目数，新增条目超过上限返回 ErrTaskLimit；任务名空白返回 ErrBadRelation。

七、单项进度封顶到任务目标值，超过部分不再累加，其它任务互不影响。

八、出师要求必做任务全部达到目标值，否则返回 ErrNotReady；成功后关系转为已出师，记录关闭时刻与奖励标识，返回的奖励带师傅、徒弟、道具、数量、经验与发放时刻。

九、同一条关系重复出师只发一次奖励，第二次调用返回已经领取错误，不得再生成奖励记录，也不得重复计数。

十、解除要求填写原因，空白返回 ErrBadReason；成功后关系转为已解除并记录关闭时刻，从该时刻起算冷却截止时间，冷却期内重新拜师返回冷却未结束错误，已出师关系的解除返回 ErrRelationClosed。

十一、快照覆盖全部关系、任务进度、奖励标识、关闭与冷却时刻以及计数；恢复后已出师关系不能再领取奖励，冷却继续有效；损坏数据返回 ErrBadSnapshot，且不得破坏当前台账。

十二、Apprentices 只列出活跃徒弟，CooldownUntil 返回已解除关系的冷却截止时刻，Status 返回关系副本，外部修改副本不影响台账。

硬约束：同一对师徒的注册、进度与出师判定必须串行，并发拜师只能有一个成功，失败方不得占用名额；出师奖励与关系状态、计数在同一临界区落定，重复调用按幂等处理；单师傅名额、单徒弟师傅数、任务条目数与冷却时长都是硬上限，不能靠追加记录绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改用例、跳过或按固定输入写死结果；并发拜师与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
