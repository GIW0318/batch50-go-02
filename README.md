漏洞管理平台这周复核一批高危工单时发现评分对不上：同一个向量在两条流水线里一个算出 9.8，另一个给出 9.9；扫描器把 Scope 标成 Changed 的漏洞，影响分明显偏低，值班同学按厂商公告手算又差了一档；环境档只填了部分度量，平台把没填的当成零，整批判级被压到中危；两条同分漏洞在报表里顺序来回跳，复核记录无法复现。请修 `gsb/batch50-go-safety-vuln-02` 的 `cvss_vector_calculator.go`，类型 `CvssVectorCalculator`，包名 `task`，把解析、评分、排序与缓存收成一套可复算的口径。

关键签名保持：

```go
NewCvssVectorCalculator(cfg Config) *CvssVectorCalculator
Parse(vector string) (Metrics, error)
BaseScore(m Metrics) (float64, error)
TemporalScore(m Metrics) (float64, error)
EnvironmentalScore(m Metrics, env Env) (float64, error)
Severity(score float64) string
Normalize(vector string) (string, error)
Explain(m Metrics) ([]Factor, error)
RegisterProfile(name string, env Env) error
Compare(a, b string) (int, error)
Cached() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 向量为空或全空白报 `ErrEmptyVector`；前缀必须是 `CVSS:3.1`，写成 `CVSS:3.0` 或缺少前缀报 `ErrBadPrefix`；分段缺少冒号、键或值为空报 `ErrMalformedVector`。
2. 未知度量名报 `ErrUnknownMetric`，同名度量出现两次报 `ErrDuplicateMetric`；基础八项 AV、AC、PR、UI、S、C、I、A 缺任意一项报 `ErrMissingMetric`，错误要指出缺的是哪一项。
3. 每个度量只接受规范取值，基础项出现 X 或其他越界值报 `ErrBadMetricValue`；时序项与环境项允许 X 表示未指明，但已经给出的值仍要逐项校验。
4. 基础分按 AV、AC、PR、UI 的利用性权重与 C、I、A 的影响子分计算，影响为零时直接返回 0，封顶 10；取整先乘十再向上取一位小数，恰好落在整十分位上的分数保持原值而不是再跳一档。
5. 时序分以一位小数的基础分乘以 E、RL、RC 三个因子，再按同一口径取整封顶；未给出的时序项按 1.0 参与，缺省不得把整条分数拉成零。
6. 环境档只修正已经给出的度量，未给出的攻击面沿用基础值；CIA 要求项缺失时按 1.0 处理而不是按 0；Scope 为 Changed 时影响子分改用另一套权重，不能沿用 Unchanged 的系数。
7. `Severity` 按 0.0、0.1 至 3.9、4.0 至 6.9、7.0 至 8.9、9.0 至 10.0 五档返回 `none`、`low`、`medium`、`high`、`critical`，负数或超过 10 返回 `unknown`。
8. `Normalize` 统一大写、按 AV、AC、PR、UI、S、C、I、A、E、RL、RC、环境项的顺序重排，去掉值为 X 的未指明项，输出可直接做等值比较的字符串；`Explain` 按同一顺序给出每项的取值与权重。
9. 同分向量的排序按规范化向量字典序升序裁决，`Compare` 返回负一、零、一；入参不合法时返回解析阶段的错误，不得静默当成相等。
10. 评分档案要有名字，空白名字报 `ErrBlankProfile`，重名报 `ErrProfileExists`，数量超过配置上限报 `ErrProfileLimit`；引用未登记档案报 `ErrProfileUnknown`，档案只补缺失项，显式给出的度量优先。
11. 向量缓存条数受 `Config.MaxCachedVectors` 限制，重复解析同一向量不增长，超出时按最近最少使用淘汰；`Snapshot` 覆盖配置、档案与缓存，`Restore` 整份替换，损坏数据报 `ErrBadSnapshot` 且不动当前状态。

硬约束：并发解析、规范化和档案登记对缓存与档案表的写入必须串行，缓存计数不能越界；档案数与缓存条数两类上限同时生效；快照恢复全成或全不成。验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定向量写死；并发与恢复场景自行验证，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-safety-vuln-02`，源码文件是 `cvss_vector_calculator.go`，测试位于 `tests/test_cvss_vector_calculator_test.go`，包名均为 `task`。只使用标准库。
