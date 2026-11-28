客服系统把对话记录导出给外包标注团队后，质检组发现同一份文本里同一个手机号被替换成两个不同的占位标记，标注同学当成两个人分别标注；另一份文本里邮箱与证件号的区间部分重叠，只有一段被改写，另一半原样留在导出文件里；最严重的一份对外公告里，公司客服邮箱被替换成标记，合作方无法核对联系渠道。落点是模块 `gsb/batch50-go-safety-other2-03` 的 `pii_redaction_pipeline.go`，包名 `task`，类型 `PiiRedactionPipeline`，需要把敏感片段检测、重叠归并与稳定替换做成一条可重复执行的流水线。

接口保持：

```go
NewPiiRedactionPipeline(limits PipelineLimits) *PiiRedactionPipeline
RegisterDetector(spec DetectorSpec) error
Detectors() []DetectorSpec
Detect(text string) ([]Span, error)
Merge(spans []Span) []Span
Token(tenant, value string) (string, error)
Redact(tenant, text string) (RedactionResult, error)
Allow(tenant, value string) error
Allowed(tenant, value string) bool
AllowList(tenant string) []string
Markers(tenant string) []Marker
ResetTenant(tenant string) error
Stats() PipelineStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的判断：

一、检测器名字为空白返回 `ErrBlankDetector`，同名重复登记返回 `ErrDuplicateDetector`，类型不是 `email`、`phone`、`idcard` 返回 `ErrUnknownKind`，优先级小于一返回 `ErrBadPriority`，拒绝时不得留下半个检测器。

二、`Detectors` 按优先级降序返回，优先级相同按名字升序；检测器名字区分大小写，但比较必须稳定，不依赖 map 遍历。

三、`Detect` 认三类片段：邮箱取本地部分加域名后缀，手机号取十一位且以 1 开头的连续数字，证件号取十七位数字加一位数字或大写 X；片段按起点升序、起点相同按终点降序返回。

四、文本长度超过 `MaxTextLen` 返回 `ErrTextTooLong`；命中的片段数超过 `MaxSpansPerText` 返回 `ErrTooManySpans`，此时不返回部分结果。

五、`Merge` 先按起点升序、终点降序排序，再消解重叠：两个区间完全相同时只保留一个；部分重叠时保留起点更早的区间，起点相同再比长度，被更长的区间完全覆盖的短区间丢弃。

六、`Allow` 把值登记进该租户的允许清单，命中允许值的片段整体跳过替换；允许值内部即使还能命中其他检测器，也不再拆分改写。

七、`Token` 在同一租户内对同一个原文值返回同一个标记，换租户必须得到不同标记；标记不得等于原文的任何子串；单租户标记数超过 `MaxMarkersPerTenant` 返回 `ErrMarkerLimit`。

八、`Redact` 用标记替换命中片段，返回改写后的文本、片段、标记与替换条数；同一原文值在后续位置再次出现时复用已有标记，不得新建第二个。

九、`Redact` 对同一文本重复处理必须幂等：已经替换过的文本再处理不再产生片段，输出逐字节不变；空白租户返回 `ErrBlankTenant`。

十、`ResetTenant` 清空该租户的允许清单与标记表，其他租户的数据不受影响；`AllowList` 按字典序返回副本，调用方改动返回切片不影响内部状态。

十一、`Snapshot` 覆盖检测器、允许清单与标记表；`Restore` 整份替换，坏数据返回 `ErrBadSnapshot` 且不破坏当前状态，恢复后已有标记继续复用。

硬约束：同一租户的标记分配必须串行，并发对同一个值取标记只能产生一个标记，任何调用方拿到的都是同一个；文本长度、片段数与单租户标记数都是硬顶，超限直接拒绝而不是截断输出；同一份文本在任意时刻重复处理结果一致，不依赖调用顺序。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全过；不得修改测试、跳过用例或按固定标识写死结果；并发取标记与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

在模块目录执行：

```
go test ./... -count=1
```

模块路径 `gsb/batch50-go-safety-other2-03`，包名 `task`，实现文件 `pii_redaction_pipeline.go`，测试位于 `tests/test_pii_redaction_pipeline_test.go`。
