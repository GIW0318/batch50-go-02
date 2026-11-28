代码安全评审时，一位同事指出订单服务的加密工具类里同一个随机数被两次用来加密不同请求，另有一处认证标签只有六十四位，还有一份配置把分组模式写成了电子密码本；复核时又发现同一段密钥材料在三个文件里出现，报告却按文件拆成了三条，评审会开到一半也没人说得清到底该修几处，回归时扫描结果又因为文件顺序不同变了一次。请在模块 `gsb/batch50-go-safety-vuln2-03` 的 `crypto_misuse_auditor.go` 中完成 `CryptoMisuseAuditor`（包名 `task`，测试经该模块路径导入实现），把调用点扫描、阈值判定、密钥关联与报告收成一套可复核的误用分档流程。

关键签名：

```go
NewCryptoMisuseAuditor(cfg AuditConfig) *CryptoMisuseAuditor
SetThreshold(kind string, v int) error
Threshold(kind string) int
ScanSite(site CallSite) []Finding
ScanFile(path string, sites []CallSite) []Finding
LinkKey(keyID string, sites []CallSite) error
LinkedSites(keyID string) []string
Dedupe(findings []Finding) []Finding
Report(scope string) Report
Coverage() Coverage
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `SetThreshold` 的类别名不在支持的六类之内返回 `ErrUnknownKind`，阈值给负数返回 `ErrNegativeThreshold`；未显式设置时认证标签按九十六位、盐按十六字节、迭代次数按十万次兜底，`Threshold` 如实返回当前生效值。
2. `ScanSite` 识别电子密码本模式并按最高档记录；识别过短的认证标签、全零或单一重复字符构成的静态初始向量、盐长度不足与迭代次数过低，各自独立成档。
3. 同一调用点同时命中多类问题时只输出最高档的一条结论，但两类问题的证据都要保留，不能只留下其中一类。
4. 干净调用点不产出任何条目；文件名为空白时返回 `ErrBlankFile`。
5. `LinkKey` 的密钥标识为空白返回 `ErrBlankKeyID`；同一密钥下同一随机数被多个调用点使用按随机数复用处理，产出一条结论并关联全部文件与行号。
6. 同一随机数出现在不同密钥下不算复用，不能合并成一条，也不能互相抬高严重度。
7. `Dedupe` 按类别与文件合并，行号取最小，证据取并集并按字典序稳定排列，重复扫描同一文件不产生叠加条目。
8. `Report(scope)` 按范围汇总调用点数、结论数与各严重度计数，范围为空时统计全部；`Coverage` 给出已扫描、部分覆盖与跳过的数量。
9. 单轮调用点数量受 `MaxSitesPerRound` 约束，单文件结论数受 `MaxFindingsPerFile` 约束；达到上限后截断并把该文件标为部分覆盖，剩余问题不得算作已修复。
10. 同一密钥材料在多个文件出现只报一次，`LinkedSites` 返回全部关联位置并按文件、行号升序；每密钥关联的调用点数受 `MaxSitesPerKey` 硬顶约束，超限返回 `ErrSitesPerKeyLimit`，已有关联保持不变。
11. `Snapshot` 覆盖阈值、已扫描计数与已产出结论；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot`，恢复后同一批调用点的分档结论与恢复前一致。

硬约束：扫描与密钥关联并发时，报告只能看到关联完成前后的完整集合，不得出现一半位置已关联、一半还缺失的中间态；阈值表在扫描过程中被修改时，单轮扫描使用同一份阈值快照，不能边扫边换标准；调用点预算与单文件上限都是硬边界，超限只截断并标记部分覆盖，不允许靠扩容绕过。并发、预算与恢复请自行构造场景核验。

验收：在包目录执行 `go test ./...`，现有用例应全部通过；不得修改测试、跳过用例或按固定输入写死结论。只做本地实现。
