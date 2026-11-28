周一凌晨，邮件网关升级后值班室同时收到两类告警：合作方财务域发来的对账单被整批退信，而另一批发件域明显伪造的推广邮件却被放行；同一封邮件在十分钟内被重复投递三次，审计里出现三条互相矛盾的结论，递归查询量还把上游解析服务打满。排查发现发件人策略、签名校验和域对齐三处各算各的，查询预算没有统一记账，重复投递也没有合并。

落点是 gsb/batch50-go-safety-net2-01 的 email_auth_aligner.go，类型 EmailAuthAligner，包名 task，测试经 gsb/batch50-go-safety-net2-01 导入。

关键签名：

```go
NewEmailAuthAligner(cfg AlignerConfig) *EmailAuthAligner
SetNow(now time.Time)
SetRecords(records RecordSet)
Evaluate(msg Message, records RecordSet) (Verdict, error)
CheckSPF(ip netip.Addr, domain string) SPFResult
CheckDKIM(msg Message) []DKIMResult
CheckDMARC(fromDomain, spfDomain, dkimDomain string) DMARCResult
Align(orgDomain, fromDomain string, mode AlignMode) bool
Budget() BudgetState
ResetBudget()
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 邮件标识、发件域、信封域或来源地址任一为空或非法时，直接返回 ErrInvalidMessage，且不消耗任何查询预算。
2. Evaluate 汇总 SPF、DKIM、DMARC 三方结论：SPF 通过且至少一条对齐的 DKIM 通过才给出 accept，缺一方只能降级。
3. 发件域策略为 reject 且两条链路都未通过时给出 reject；策略为 quarantine 时给出 quarantine；两者都必须带可读原因。
4. 任一环节返回临时失败时整封邮件给出 defer，不能因为其它环节通过就放行，也不写最终拒绝记录。
5. CheckSPF 按记录里的授权网段判定 pass 或 fail，域没有记录时返回 none；空应答单独计入 EmptyResponses，与未配置区分。
6. 包含与重定向查询共用一套预算：包含链走到第 11 次查询时必须按永久错误处理而不是放行，重定向超过 5 层同样报永久错误，单封查询总数超限返回 ErrBudgetExhausted 并标记 Exhausted。
7. CheckDKIM 逐条解析 DKIM-Signature，读出去重后的签名域、选择器与 c= 规范化方式，规范化方式原样写回结果。
8. 正文长度标签超过实际正文长度时该条签名判 fail，不得按截断后的正文算出通过；标签合法时按标签截取参与校验。
9. CheckDMARC 读取 _dmarc 的 p= 策略，并对 SPF 域与 DKIM 域分别做对齐判定，任一对齐即视为通过，策略字段原样返回。
10. Align 在 strict 下要求域完全相等；签名通过但签名域与发件域只做到组织域对齐时，strict 判失败而 relaxed 判通过；未知模式返回 ErrUnknownAlignMode。
11. 同一邮件标识重复投递按幂等处理，直接返回首次结论，不重复记账，也不追加第二条审计。
12. 抽样比例未覆盖的邮件按标识的确定性哈希落到非拒绝分支，且不写最终拒绝记录；被抽样覆盖的邮件才执行完整裁决。

并发与原子约束：Evaluate、CheckSPF、CheckDKIM、Snapshot 与 Restore 在同一把锁下串行，预算累加与结论落账必须原子；同一标识的并发投递只能记账一次，不同标识之间互不阻塞。

容量与恢复约束：包含、重定向与查询总数按配置硬顶，超限不得部分记账；快照覆盖预算计数、已决议结论与记录集合，Restore 整份替换，损坏载荷返回 ErrBadSnapshot 且保留原状态。

验收：在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发、重启恢复与边界场景请自行构造核验，只做本地实现。
