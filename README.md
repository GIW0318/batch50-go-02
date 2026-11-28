风控与校验服务上线一批新规则后，值班监控发现某个接口在特定输入下 CPU 被瞬间打满，日志里只剩一条超时；回溯排查发现规则里叠了两层无界量词，而规则平台的风险列只显示低危；另一条带大上界的重复被直接判成最高危，导致整批发布被卡住；还有被抑制的规则从报表里彻底消失，复测时没人能解释原因；手写的转义星号被当成通配重复又报了一次。请修 `gsb/batch50-go-safety-vuln-04` 的 `redos_pattern_auditor.go`，类型 `RedosPatternAuditor`，包名 `task`，把规则下发前的回溯风险审计、降级与抑制收成一套可复核的口径。

关键签名保持：

```go
NewRedosPatternAuditor(b Budget) *RedosPatternAuditor
AddRule(id, pattern string) error
Analyze(id string) (Finding, error)
Risk(id string) Level
Rewrite(id string) (string, error)
SetBudget(b Budget) error
Compile(id string) (*regexp.Regexp, error)
Report() []Finding
Suppress(id, reason string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 规则标识或模式为空白直接拒绝；模式先编译校验，语法错误报 `ErrBadPattern`；标识重复报 `ErrDuplicateRule`，已有规则不得被后一条覆盖。
2. 单条模式长度、捕获组数受 `Budget` 硬顶，分别报 `ErrPatternTooLong`、`ErrGroupLimit`；超限规则不进入规则表，也不占用后续审计次数。
3. `Analyze` 基于语法树识别可空内层量词、相邻量词与有歧义的分支前缀；标识不存在报 `ErrRuleNotFound`，分析结果要带风险档和可读原因。
4. 风险分档固定为无、低、中、高、最高五档：嵌套无界量词判最高；`(a|aa)+` 这类分支前缀歧义判高；`\d+\d+` 这类相邻量词判中；单个分组外层无界重复判低；字符类上的普通量词判无。
5. 有界重复按下界与上界估算最坏展开，上界很大但内层不可空时只降一档，不能与无界嵌套同等判为最高风险，也不能因为上界写死就一律放过。
6. 转义后的元字符不参与结构分析，`\*` 是普通字符而不是重复符；转义星号与裸星号在风险判定上必须不同，前者不得触发嵌套或相邻量词结论。
7. `Rewrite` 只处理嵌套无界量词：把外层无界量词换成 `{1,256}`，其余模式原样返回；未分析的规则也要能给出稳定结果，标识不存在报 `ErrRuleNotFound`。
8. `Compile` 对正常规则返回可用的正则对象，对已抑制规则报 `ErrSuppressed`，对因预算耗尽而降级的规则报 `ErrRuleDegraded`，标识不存在报 `ErrRuleNotFound`。
9. `Report` 按风险档从高到低、同档按规则标识升序稳定输出；被抑制的规则仍参与风险统计与排序，只是在结果里标注抑制原因，不能从报表中消失。
10. `Suppress` 要求规则已存在、原因非空，重复抑制报 `ErrAlreadySuppressed`；抑制状态要随快照保留，恢复后对同一规则再次抑制仍按重复处理。
11. 审计总次数超预算只把越界的那条规则标为降级并拒绝编译，其它规则不受影响；`SetBudget` 遇到非正数报 `ErrBadBudget`；`Snapshot` 覆盖规则、审计结论、抑制原因、预算与已用次数，`Restore` 整份替换，损坏数据报 `ErrBadSnapshot` 且不动当前规则表。

硬约束：规则登记、审计、抑制与编译共享同一份规则表，登记与审计次数递增是一个临界区；模式长度、捕获组数与审计次数三类上限同时生效，不能靠拆规则绕过；快照恢复全成或全不成。验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定模式写死；并发与恢复场景自行验证，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-safety-vuln-04`，源码文件是 `redos_pattern_auditor.go`，测试位于 `tests/test_redos_pattern_auditor_test.go`，包名均为 `task`。只使用标准库。
