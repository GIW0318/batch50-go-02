周三上午，支付网关和数据库两边同时报警，值班同学把两份事件表拼在一起后发现顺序完全对不上：网关机器快七分钟，数据库机器慢两分钟，同一条故障在两张表里重复出现，中间空了四十分钟也没人标出来。请在模块 `gsb/batch50-go-infra-sre2-03` 的 `incident_timeline_builder.go` 中把 `IncidentTimelineBuilder` 的多源接入、时钟偏移校正、稳定排序与缺口标记理清，包名 `task`，测试经 `gsb/batch50-go-infra-sre2-03` 导入。

关键签名：

```go
NewIncidentTimelineBuilder(cfg TimelineConfig) *IncidentTimelineBuilder
AddSource(s Source) error
RecordAnchor(a Anchor) (time.Duration, error)
RetractAnchor(anchorID string) error
Ingest(e Event) error
Build(batchID string) (Timeline, error)
Export(batchID string, limit int) ([]TimelineEntry, error)
Offset(sourceID string) (time.Duration, error)
Trusted(sourceID string) bool
Count(batchID string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddSource` 要求来源编号非空，空白返回 `ErrSourceRequired`；重复登记返回 `ErrSourceExists`；来源总数受 `MaxSources` 硬顶，超出返回 `ErrSourceLimit`，被拒绝的来源不得占用编号。
2. `RecordAnchor` 要求锚点编号与来源编号非空，否则返回 `ErrAnchorRequired`；来源未登记返回 `ErrSourceUnknown`；偏移量等于锚点观测时间减去真实时间并原样返回，同一来源后登记的锚点覆盖旧值并递增版本。
3. `RetractAnchor` 撤回指定锚点，编号不存在返回 `ErrAnchorNotFound`；撤回后该来源的偏移估计回退到上一版锚点结果，不得直接归零，也不得丢掉其余来源的锚点。
4. `Ingest` 要求事件编号、批次编号与来源编号都非空，否则返回 `ErrEventRequired`；来源未登记返回 `ErrSourceUnknown`；同一事件编号重复上报幂等只保留一条；事件总数受 `MaxEvents` 硬顶，超出返回 `ErrEventLimit`。
5. `Build` 对可信来源把观测时间减去偏移量得到校正时间；没有可用锚点的来源列入时间不可信清单，其事件按原始观测时间参与排序，不能被丢弃。
6. 两个来源时间相同的事件按来源优先级排序，优先级相同再按事件标识升序，排序结果不得依赖 map 遍历顺序。
7. 同一条事件在多个来源重复出现时按事件编号合并一次，合并后的事件只保留首个来源与首个观测时间，计数不重复。
8. 相邻事件校正后间隔超过 `GapThreshold` 时插入显式缺口标记并累计 `GapCount`，不得压缩时间轴；缺口标记不吞掉两侧事件，导出时仍保留原始观测时间。
9. 同一批次重复构建必须幂等，两次结果的事件顺序、缺口数量与不可信来源清单完全一致。
10. `Export` 的单次条数受 `MaxExport` 硬顶，limit 小于等于零或超过上限都返回 `ErrExportLimit`；合法导出按构建顺序截取，条目同时带校正时间与原始观测时间。
11. `Snapshot` 覆盖来源、锚点版本、事件、批次与偏移；`Restore` 整份替换，损坏载荷返回 `ErrBadSnapshot` 且不破坏现有时间轴，恢复后同一批次仍能构建出原结果。

硬约束：并发上报事件必须串行判定容量与重复键，`Build` 读取时只能看到完整的旧快照或新快照，不能读到半批事件；快照恢复要么全成要么全不成；事件数、来源数与单次导出条数都是硬上限，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发上报与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

在包目录执行：

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-infra-sre2-03`，源码文件为 `incident_timeline_builder.go`，包名为 `task`。
