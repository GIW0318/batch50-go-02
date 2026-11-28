站点切换到严格内容安全策略后，前端连续报障：内联脚本在新策略下被拦截，跨站注入的告警在报表里却查不到；图片域只写了通配子域，裸域也照常放行；同一份策略在两条网关上一个写端口一个不写，判定结果相反；灰度时把新旧两份策略叠加，结果比任何一份都宽；报告模式本来只该记录，却把正常资源拦了下来。请修 `gsb/batch50-go-safety-vuln-03` 的 `csp_directive_evaluator.go`，类型 `CspDirectiveEvaluator`，包名 `task`，把指令解析、来源匹配与多策略收窄做成可复算的准入表。

关键签名保持：

```go
NewCspDirectiveEvaluator(selfOrigin string) *CspDirectiveEvaluator
SetLimits(l Limits) error
Load(policy string) error
LoadReportOnly(policy string) error
Allows(directive, source string, ctx Context) (bool, error)
Effective(directive string) ([]Source, error)
Merge(others []Policy) error
Violation(directive, source string, ctx Context) (Verdict, error)
SetNonce(n string) error
SetHashes(kind string, hashes []string) error
Explain(directive, source string) (Trace, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 策略文本按分号切分指令，句末空段忽略；整条为空或没有任何有效指令报 `ErrEmptyPolicy`；未知指令报 `ErrUnknownDirective`，同一策略内重复指令报 `ErrDuplicateDirective`。
2. `Effective` 先取指令自身，取不到沿 `default-src` 回退；从未加载策略报 `ErrNotLoaded`；自身和 `default-src` 都没有时返回空列表，表示全拒而不是全放。
3. 来源表达式要区分 `'self'`、`'none'`、协议、主机、路径前缀、`'nonce-…'`、`'sha256-…'` 与 `'strict-dynamic'`；无法归类的写法报 `ErrBadSource`，非法的 nonce 与哈希分别报 `ErrNonceInvalid`、`ErrHashInvalid`。
4. 主机来源按协议、主机、端口、路径逐段比对，路径按前缀匹配；通配子域只匹配子域，不匹配裸域。
5. 端口省略时按协议默认端口匹配，显式写出默认端口与省略在判定上等价；非默认端口必须逐字相等。
6. nonce 只对脚本和样式生效，内联来源传空串，携带的 nonce 必须等于当前登记值；把 nonce 用到图片、连接等指令上一律不生效。
7. 哈希只对脚本和样式生效，类别只接受 `sha256`、`sha384`、`sha512`；类别或摘要不匹配不放行，同一个类别累计条数超限报 `ErrHashLimit`。
8. `strict-dynamic` 出现后普通主机与 `'self'` 白名单不再参与匹配，但 nonce 与哈希仍然放行；该指令只对脚本类与样式类指令有意义。
9. `Merge` 对每条指令取交集，只收紧不放宽；某条策略缺少该指令时先按它自己的 `default-src` 补齐再求交，不能当成不限制。
10. 报告模式不改判定，只在 `Violation` 里记录违规；返回的 `Verdict` 要能区分放行、是否违规、是否只由报告模式触发，并给出可读原因。
11. 策略数与单指令来源数受 `Limits` 硬顶，超限报 `ErrPolicyLimit`、`ErrSourceLimit`；并发加载、合并与查询共享同一份准入表，快照必须看到一致状态。
12. `Snapshot` 覆盖主策略、报告策略、已合并档案、nonce、哈希与上限，`Restore` 整份替换；损坏数据报 `ErrBadSnapshot` 且不得破坏当前判定，恢复后来源匹配与违规记录沿用原结论。

硬约束：加载、合并、设置 nonce 与查询共享同一把锁，准入表切换要么全生效要么不生效；来源数与策略数两类上限同时生效，不能靠重复条目绕过；快照恢复全成或全不成。验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定来源写死；并发与恢复场景自行验证，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-safety-vuln-03`，源码文件是 `csp_directive_evaluator.go`，测试位于 `tests/test_csp_directive_evaluator_test.go`，包名均为 `task`。只使用标准库。
