# batch50-go-data-crawl-03

接单中心把订单导出从一次性查询改成游标分页后，夜班同事发现两件事：同一个任务重跑时，第二页起的数据被算了两遍，报表口径忽高忽低；另一个任务中途被人从旧标签页点了一次继续，页序被拉回到第三页，后面几页反而再也没采到。还有一次数据源刚刷新快照，采集器直接把整份任务从头重来，几万条记录白跑一遍。问题集中在分页游标与跨页去重这一层，落点是 `gsb/batch50-go-data-crawl-03` 的 `pagination_cursor_guard.go`，类型名 `PaginationCursorGuard`，包名 `task`，只允许使用标准库。

需要用到的接口：

```go
NewPaginationCursorGuard() *PaginationCursorGuard
Open(dataset string, opts Options) (Cursor, error)
Next(cursor string) (Page, error)
Accept(page Page) (Added, error)
Validate(cursor string) error
Resume(cursor string) error
SetPageSize(n int) error
SetMaxPages(n int) error
Complete() bool
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. `Open` 里数据集空白返回 `ErrBlankDataset`，页大小非正返回 `ErrInvalidPageSize`，版本非正返回 `ErrInvalidVersion`，页数上限非正返回 `ErrInvalidPageLimit`，任何一项不合法都不得建立任务。
2. `Open` 返回的游标要绑定数据集、版本号和快照号，起始页序为零；同一数据集再次打开即换代，旧游标按快照过期或版本不符分别拒绝，不能继续发页。
3. 当前数据集之外的游标一律返回 `ErrForeignDataset`，从未签发过的游标返回 `ErrUnknownCursor`，两种情况都不能改动任何计数。
4. `Next` 按已确认页顺延签发页，页号与游标绑定；已有未确认页时重复调用返回同一页；签发会超过页数上限时返回 `ErrPageLimit`。
5. `Accept` 只接受与当前待确认页完全一致的一页，伪造页号返回 `ErrPageMismatch`，页序跳号返回 `ErrPageSkip`；游标回退与游标重复要返回不同错误码，不能合并成一种非法游标。
6. 重复 `Accept` 同一页按幂等处理，返回新增为零、重复数等于该页条目数的结果，页序、条目计数与完成判定都不改变。
7. 条目主键为空白时整页拒绝并返回 `ErrBlankItemKey`，不能出现写了一半的页。
8. 条目总数受 `MaxItems` 硬顶约束，超限返回 `ErrItemLimit`，已确认页与去重表保持原样。
9. 翻页过程中条目前移造成的跨页重复只计一次，保留首次出现位置，并且不影响已确认页的完成判定。
10. 完成判定要求至少确认过一页，且最后一页的原始条目数小于页大小；整页条目全部重复时仍按满页处理，不能提前收工。
11. `SetPageSize` 与 `SetMaxPages` 只接受正整数，否则返回对应的非法参数错误，已签发的页不受影响；`Resume` 在快照换代后从最后已确认页继续，不要求重新校验更早的页。
12. `Next`、`Accept` 与 `Resume` 共用同一把锁，容量检查与写入处在同一临界区；`Snapshot` 与 `Restore` 整份保存与整份替换，快照损坏返回 `ErrBadSnapshot` 且不破坏当前任务。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定数据集写死结果；并发确认、快照换代与恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-crawl-03`，包名 `task`，实现文件 `pagination_cursor_guard.go`，测试文件位于 `tests/test_pagination_cursor_guard_test.go`。
