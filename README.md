站点地图拆分服务上线后，索引里出现重复注册的链接，搜索引擎的抓取预算被同一批页面反复消耗；把同一份采集清单连续拆分两次，产出的文件数量和归属居然对不上，回放时没人能说清哪一版索引对应哪一次采集。问题集中在模块 `gsb/batch50-go-data-crawl2-01` 的 `sitemap_index_splitter.go`，类型 `SitemapIndexSplitter`，包名 `task`，请把清单登记、拆分、索引与校验收成一份可恢复的台账。

关键签名：

```go
NewSitemapIndexSplitter(limits SitemapLimits) *SitemapIndexSplitter
Add(url string, lastModified time.Time, priority float64) error
Remove(url string) error
Plan() (SplitReport, error)
Split() (SplitReport, error)
Validate() error
Index() []string
FileCount() int
Files() []SitemapFile
FileEntries(name string) ([]string, error)
Stamp(name string, at time.Time) error
EntryCount() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. URL 为空白、重复登记、条目数超过 MaxEntries 时分别返回 ErrBlankURL、ErrDuplicateURL、ErrEntryLimit；限制字段非正时 Add 返回 ErrInvalidLimits，并且不得写入任何条目。
2. 单条记录占用字节按 URL 长度加 64 字节固定开销计算；单份数据文件同时受 MaxURLsPerFile 与 MaxBytesPerFile 约束，任意一顶到上限就开新文件，余量留到下一份。
3. Plan 只做试算，返回文件数、索引数、URL 总数、总字节与索引层数，不改动已登记清单；数据文件数超过 MaxFiles 时 Split 返回 ErrFileLimit，且不留下半套文件。
4. Split 落地文件：数据文件从 sitemap-00001.xml 起按序编号，索引文件从 sitemap-index-0001.xml 起按序编号，根索引最后生成；Files 返回全部文件，数据文件在前，索引文件按层序排在后面。
5. 拆分确定：同一清单连续两次 Split，文件数、文件名与每条 URL 的归属完全一致，产出顺序不依赖 map 遍历。
6. 数据文件数超过单份索引容量时按 IndexEntriesPerFile 逐层汇总到一份根索引；报告里的索引层数含根索引，只有一份根索引时记为 1。
7. 索引的最近修改时间取子项最大值；任意子项晚于其父索引时 Validate 返回 ErrIndexModifiedTooNew，并指出问题文件名。
8. 未拆分前调用 Validate 返回 ErrNotSplit；FileEntries 查询不存在的文件返回 ErrUnknownFile；FileCount 与 EntryCount 如实返回当前数量，空白文件名按未知文件处理。
9. Remove 未知 URL 返回 ErrUnknownEntry；删除后剩余条目保持原登记顺序可查，不因删除重排已登记的先后。
10. 单条 URL 自身就超过单文件字节上限时，该条独占一份文件并允许超限，报告中给出原因。
11. 嵌套达到 MaxIndexDepth 时改为扁平输出，不再继续套索引层。
12. 删除条目后空文件回收，但索引序号不重排。

并发与原子：多个采集协程同时调用 Add、Remove、Plan 时要串行判定，登记与拆分不得看到半套文件；快照覆盖登记条目、拆分文件、索引顺序与限制配置，要么全成要么全不成，Restore 遇到损坏内容返回 ErrBadSnapshot 且不破坏现有清单。

容量约束：条目、文件数、单文件条数与字节、索引深度全部按配置硬顶，超限返回错误而不是截断或静默丢弃。

验收时在包目录执行 `go test ./...`，15 条用例全部通过；不得修改测试、跳过用例或按固定 URL 写死结果。并发与重启恢复请自行构造场景核验，只做本地实现。
