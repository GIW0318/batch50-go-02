双十一凌晨的变更评审里，一条本该被拦下的配置推送进了生产：冻结窗口写着到零点结束，另一条从零点开始的窗口被判成重叠，结果两侧都被当成例外放行；同一位负责人给同一张变更单申请了两次豁免，系统里留下两条记录，第二次还把到期时间改短了；更离谱的是某条豁免到期之后，前一天已经放行的变更又被追回来要求回滚。请在模块 `gsb/batch50-go-infra-sre-05` 的 `change_freeze_calendar.go` 中完善 `ChangeFreezeCalendar`，包名 `task`，测试经 `gsb/batch50-go-infra-sre-05` 导入，把冻结窗口、作用域收窄与例外审批收成一套可复核的实现。

关键签名：

```go
NewChangeFreezeCalendar(limits Limits) *ChangeFreezeCalendar
AddWindow(w Window) error
RemoveWindow(id string) error
Check(req Request, at int64) (Verdict, error)
Grant(req Request, until int64) (Exception, error)
Revoke(id string) error
Windows(from, to int64) ([]Window, error)
SetScope(scope Scope) error
Stats() Stats
Exceptions() []Exception
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddWindow` 拒绝空白标识、结束不晚于开始的区间与未知环境或未知类别，分别返回 `ErrBlankWindowID`、`ErrInvalidWindow` 与 `ErrInvalidScope`；重复标识返回 `ErrWindowExists`，窗口数超限返回 `ErrWindowLimit`。
2. 单窗口的作用域类别条目数是硬上限，超限返回 `ErrScopeLimit`；环境只认 `dev`、`staging`、`prod`，类别只认 `deploy`、`config`、`infra`。
3. 空作用域表示对所有环境、服务与类别生效；`SetScope` 设定的默认作用域会被之后新建的空作用域窗口继承，默认作用域本身也要通过同样的校验。
4. 窗口按半开区间判定，开始时刻算在窗口内、结束时刻不算；两个窗口首尾相接不算重叠，各自独立生效。
5. `RemoveWindow` 移除后同一时刻立即放行；标识不存在返回 `ErrWindowNotFound`。
6. `Check` 在命中冻结窗口且作用域匹配时返回不允许，并带出窗口标识与冻结原因；不在任何窗口内返回允许且不残留窗口引用。
7. 作用域按环境、服务与类别逐层收窄，任意一项不匹配就不命中该窗口。
8. 请求标识为空白或时间戳为负时分别返回 `ErrBlankRequestID` 与 `ErrInvalidTime`，不做任何放行判定。
9. `Grant` 必须绑定具体请求与到期时刻，到期时刻非正返回 `ErrInvalidUntil`；同一请求重复申请按请求指纹幂等返回原例外，例外数超限返回 `ErrExceptionLimit`。
10. 窄作用域例外只覆盖它命中的那一条请求，不能把宽作用域窗口整体豁免，窗口对其他请求照常生效。
11. 例外到期自动失效，之后的判定回到窗口本身；已放行的变更不因到期被追溯收回，撤销后再次申请按新例外处理。
12. `Snapshot` 覆盖窗口、默认作用域、例外与撤销状态，`Restore` 整份替换；损坏数据返回 `ErrBadSnapshot`，且不破坏当前表。

硬约束：

- 并发与原子性：`Check`、`Grant`、`Revoke` 与 `Snapshot` 会并发发生，读方只能看到完整的旧表或完整的新表；上限校验与写入在同一个临界区完成，超限不能留下半个窗口或半条例外。
- 幂等与顺序：同一请求重复申请返回原例外，撤销后再申请按新例外处理，到期判定只看判定时刻与到期时刻。
- 容量上限：窗口数、例外数与单窗口作用域类别条目都是硬顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定时间戳写死结果。并发判定与重启恢复请自行构造场景核验，只做本地实现。
