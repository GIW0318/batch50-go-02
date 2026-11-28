凌晨两点，某集群的控制器重启后，两个订阅同一批自定义资源的组件一个拿到了重复事件、一个整段丢事件；重启前已经确认过的书签在重启后又能把旧版本的事件重放一遍。运维把事件窗口压小之后，落后的那个订阅者干脆停在原地不再推进，界面上所有对象都显示成未知状态。请在模块 `gsb/batch50-go-infra-cloud2-01` 的 `watch_revision_cache.go` 中完善 `WatchRevisionCache`（包名 `task`，测试经 `gsb/batch50-go-infra-cloud2-01` 导入），把这个缓存的对象表、版本流水与订阅游标收成一套可对账的实现。

关键签名：

```go
NewWatchRevisionCache(limits RetentionLimits) *WatchRevisionCache
Put(key string, value []byte) (int64, error)
Delete(key string) (int64, error)
Apply(mutations []Mutation) (int64, error)
Get(key string) ([]byte, int64, bool)
List() []ObjectMeta
Revision() int64
Since(cursor int64) (WatchBatch, error)
Watch(from int64, limit int) (WatchBatch, error)
Compact(upTo int64) (int, error)
Bookmark() int64
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Put` 每次成功写入分配一个单调递增版本；`Apply` 让一批变更共用同一个版本；键为空白返回 `ErrBlankKey`，空批次返回 `ErrEmptyBatch`，被拒绝的调用不得推进版本。
2. `Delete` 对存在的对象产生删除事件，对不存在的键幂等成功，两种情况都占用一个新的版本号。
3. `Get` 返回对象值与其最后变更版本，对象不存在或已删除时第三项为假；`List` 只列出存活对象及其版本。
4. `Since(cursor)` 返回严格晚于游标的事件，按版本升序排列；游标超过当前版本时返回 `ErrRevisionAhead`。
5. `Watch(from, limit)` 在 `Since` 语义上按 `limit` 截断单批条数，`limit` 小于等于零时按窗口容量兜底；`Bookmark` 字段取本批最后一条事件的版本，空批与 `from` 相同。
6. 同一版本内的多个对象变更按对象键升序下发，消费者按同一版本收到的连续记录顺序稳定。
7. `Compact(upTo)` 只回收指定版本及更早的事件并返回回收条数，`upTo` 超过当前版本时按当前版本处理；压缩不得删除任何存活对象。
8. 事件窗口被裁剪之后，游标早于保留边界的订阅者会收到重同步标记与全量基线；游标恰好等于压缩边界时仍然走增量，不触发重同步。
9. 对象被删除后又在后续版本重建时，删除事件先于重建事件下发，消费者不会把重建值当成删除前的旧值。
10. 存活对象数超过 `MaxObjects` 时返回 `ErrObjectCapacity` 并且不覆盖已有对象；历史条数受 `MaxHistory` 约束，超出的旧事件按版本淘汰。
11. `Bookmark()` 只在事件窗口连续无缺口时推进到当前版本，存在裁剪缺口时停在最后一个连续位置，调用方据此判断是否需要重同步。
12. `Snapshot` 覆盖对象表、当前版本、保留边界与事件窗口；`Restore` 整份替换并拒绝损坏或版本更低的快照，错误码为 `ErrStaleSnapshot`，失败时保持当前状态不变，恢复后版本号不得回退。

并发与容量约束：同一对象的并发写入要串行分配版本，同一批次要么整批可见要么整批不可见，`List` 与 `Since` 在并发写入下不得返回半批数据；对象数与历史条数都是硬上限，靠追加 map 或无限增长的切片绕过上限一律视为未达标。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定键值写死结果。并发写入与重启恢复请自行构造场景核验，只做本地实现。
