凌晨两点，核心支付链路发生一次超时故障，复盘会上定下的行动项散落在三份表格里：负责人换了没人同步、截止时间过了没人提醒、证据链和依赖关系对不上，值班同学把升级消息发到主管后又在群里重复发了一次。请在模块 `gsb/batch50-go-infra-sre2-01` 的 `postmortem_action_ledger.go` 中把 `PostmortemActionLedger` 的登记、依赖推进、证据复核与逾期升级收成一本可恢复的台账，包名 `task`，测试经 `gsb/batch50-go-infra-sre2-01` 导入。

关键签名：

```go
NewPostmortemActionLedger(cfg LedgerConfig) *PostmortemActionLedger
Register(item ActionItem) (string, error)
AddDependency(actionID, dependsOn string) error
Start(actionID string, at time.Time) error
AttachEvidence(actionID string, ev Evidence) error
SubmitForReview(actionID string) error
Review(actionID, reviewerID string, approve bool, at time.Time) error
Escalate(actionID string, step int) (int, error)
Overdue(now time.Time) []string
Status(actionID string) (ActionState, error)
Dependencies(actionID string) ([]string, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Register` 要求来源与标题非空，任一空白整条拒绝并返回 `ErrInvalidAction`；同一来源与标题重复登记返回原编号且不新增；行动项总数受 `MaxActions` 硬顶，超出返回 `ErrActionLimit`。
2. `AddDependency` 两端都必须是已登记行动项，目标不存在返回 `ErrDependencyNotFound`；单条行动项的依赖数受 `MaxDependencies` 硬顶，超出返回 `ErrDependencyLimit`。
3. 依赖图中出现环时整批拒绝并指出环上的行动项，返回 `ErrDependencyCycle`，不得截断依赖后继续登记。
4. `Start` 只允许 `pending` 且全部依赖已关闭的行动项进入 `in_progress`，依赖未关闭返回 `ErrDependenciesOpen`，状态保持 `pending`。
5. `AttachEvidence` 只允许 `in_progress` 调用，空白证据返回 `ErrEvidenceRequired`，证据条数受 `MaxEvidence` 硬顶，超出返回 `ErrEvidenceLimit`。
6. `SubmitForReview` 要求至少一条证据且依赖全部关闭，否则分别返回 `ErrEvidenceRequired` 与 `ErrDependenciesOpen`，通过后进入 `verifying`。
7. `Review` 只复核 `verifying` 的行动项，复核人为空返回 `ErrReviewerRequired`，复核人与负责人相同返回 `ErrReviewerConflict`；通过后进入 `closed` 并记录关闭时间。
8. 复核驳回时行动项回到 `in_progress`，已用掉的升级阶梯不重置，下一次升级从原水位继续。
9. `Overdue` 只列出截止时间严格早于当前时间且未关闭的行动项，按截止时间升序；截止时间恰好等于当前时间仍算未逾期。
10. `Escalate` 只对逾期且未关闭的行动项生效，未逾期返回 `ErrNotOverdue`；step 必须等于当前水位加一，重复提交同一 step 幂等返回当前水位，跳级返回 `ErrEscalationStep`，超过 `MaxEscalationLevels` 返回 `ErrEscalationLimit`。
11. `Status` 返回状态、负责人、证据条数、依赖列表、升级水位与关闭时间，编号不存在返回 `ErrActionNotFound`；`Dependencies` 按登记顺序返回依赖编号。
12. `Snapshot` 覆盖行动项、依赖、证据、升级水位与关闭时间；`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot` 且不破坏已有台账，恢复后依赖与升级水位保持原样。

硬约束：同一来源与标题的并发登记只能产生一个编号，状态推进、证据追加与升级共用同一临界区；快照必须整份成功或整份失败；行动项、依赖、证据与升级阶梯都是硬上限，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发登记与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

在包目录执行：

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-infra-sre2-01`，源码文件为 `postmortem_action_ledger.go`，包名为 `task`。
