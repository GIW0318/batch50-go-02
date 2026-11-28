半个月一次的依赖治理评审前夜，安全团队在内网镜像的依赖清单里抓到几个眼熟的包名：一个把 requests 写成了 reqeusts，另一个在公司内部 SDK 名字中间多插了一个 s，颜色标记和正品几乎一样；值班同学改完报表重新跑了一遍，发现同一份被两个项目共用的依赖被记了两遍，两次运行给出的候选顺序也对不上号，追查时只能人工再核一遍。请在模块 `gsb/batch50-go-safety-vuln2-01` 的 `package_typosquat_auditor.go` 中完成 `PackageTyposquatAuditor`（包名 `task`，测试经该模块路径导入实现），把受保护包名、归一化、相似度分档与候选排序收成一条可复现的仿冒检测流程。

关键签名：

```go
NewPackageTyposquatAuditor(cfg AuditConfig) *PackageTyposquatAuditor
AddProtected(ecosystem, name string) error
Allowlist(ecosystem, name string) error
IsAllowlisted(ecosystem, name string) bool
ProtectedCount(ecosystem string) int
Normalize(name string) string
Distance(left, right string) int
Similarity(left, right string) float64
Score(candidate, protected string) (Score, error)
Audit(deps []Dependency) []Finding
Truncated(ecosystem string) bool
SortFindings(findings []Finding) []Finding
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddProtected` 的生态标识或包名为空白时分别返回 `ErrBlankEcosystem`、`ErrBlankName`，且不得占用受保护名额；同一生态下重复登记同名包返回 `ErrDuplicateProtected`；单生态受保护包数受 `MaxProtectedPerEcosystem` 硬顶约束，超限返回 `ErrProtectedLimit`，`ProtectedCount` 如实返回当前条数，已有名单和计数不因被拒请求改变。
2. `Normalize` 先裁掉首尾空白，统一转小写，把连字符、下划线、点号折叠成同一个分隔符，并删除零宽与不可见字符，同形字按等价表映射回 ASCII；结果不就地修改调用方传入的字符串。
3. `Distance` 按插入、删除、替换与相邻换位各计一次；大小写与分隔符的差异先被归一化消掉，不重复计入距离。
4. `Score` 对任一入参为空白返回 `ErrBlankName`；归一后完全相同的候选返回距离零、相似度一、`TierCritical`；相似度按一减去距离除以两者归一长度中的较大值折算；同形字归一后与受保护名完全相同的候选，即使作用域前缀不同也按最高档告警，不因作用域不同降档。
5. 相似度达到 `SimilarityThreshold` 才算命中，未达阈值直接丢弃；命中按相似度划分为 critical、high、medium、low 四档，阈值以下不产生任何条目。
6. `Audit` 按生态把每条依赖与受保护名单逐一比对，命中即产出 `Finding`，带上候选名、受保护名、距离、相似度与档位。
7. 同一条依赖出现在多份清单里只产出一条 `Finding`，`Manifests` 汇总全部来源、去重后按字典序排列。
8. 单生态候选数达到 `MaxCandidatesPerEcosystem` 后停止新增，已产出的条目保持完整，`Truncated` 对该生态返回真。
9. `SortFindings` 先按距离升序，再按受保护包名、候选包名排序，距离相同时按候选包名字典序稳定排列；同一批输入重复调用得到逐条一致的结果，排序不得依赖 map 遍历顺序。
10. 白名单里的包在打分之前就被剔除，既不进入候选，也不占用候选上限；被白名单挡下的包不应在报表里留下任何命中；`Allowlist` 对没有受保护名单的生态返回 `ErrUnknownEcosystem`。
11. `Snapshot` 必须覆盖受保护名单、白名单、候选上限与已产出计数；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏现有状态，恢复后再次审计的结论与恢复前一致。

硬约束：审计与登记并发进行时，单次审计只能看到登记完成前后的完整名单，产出的条目不能一半来自旧名单、一半来自新名单；受保护数与单轮候选数都是硬上限，不允许靠追加 map 绕过；同一批输入重复审计必须逐条幂等，不接受顺序抖动。并发、上限与恢复请自行构造场景核验。

验收：在包目录执行 `go test ./...`，现有用例应全部通过；不得修改测试、跳过用例或按固定输入写死结论。只做本地实现。
