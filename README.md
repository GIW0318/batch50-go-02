周一上午，电商详情页的缓存服务在网关侧收到三种互相矛盾的反馈：同一件商品刚更新价格，部分边缘节点还在返回旧价；另一些节点明明已经过期却直接回源，把源站打满；配置了 must-revalidate 的库存接口在源站短暂返回 500 时，仍被兜底成旧库存。请在模块 `gsb/batch50-go-app-server-03` 的 `cache_freshness_planner.go` 中完善 `CacheFreshnessPlanner`，包名 `task`，把新鲜期、再验证与兜底窗口按同一套时点规则裁决清楚。

关键签名：

```go
NewCacheFreshnessPlanner(opt PlannerOptions) *CacheFreshnessPlanner
Store(key string, e Entry) error
Entry(key string) (Entry, bool)
Lookup(key string, at time.Time) (Verdict, error)
Revalidate(key string, at time.Time, notModified bool) (Verdict, error)
SetVary(key string, names []string) error
Vary(key string) []string
Key(req Request) (string, error)
Purge(key string) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 键为空白返回 `ErrInvalidKey`；声明 no-store 的条目返回 `ErrNoStore`，不落盘且后续查询按不存在处理；既无 max-age 又无 s-maxage 的条目返回 `ErrBadEntry`。
2. 共享角色拒绝 private 条目并返回 `ErrPrivateShared`，单用户角色允许同一 private 条目复用；重复写入同一键返回 `ErrKeyExists`，原有正文与标签不能被替换。
3. 查询不存在的键返回 `ErrKeyNotFound`，结果动作为 `ActionMiss`；命中时按动作区分 `ActionFresh`、`ActionRevalidate`、`ActionStale`、`ActionOrigin` 与 `ActionWait`。
4. 年龄取上游声明年龄与本地驻留时长的较大者，新鲜余额等于生命周期减去年龄，最低截断为零；判定为新鲜时动作是 `ActionFresh`，来源标为 `SourceCache`，查询本身不得改写条目内容或计数。
5. 生命周期按角色取用：共享角色优先使用 s-maxage，没有时退回 max-age；单用户角色只使用 max-age。
6. 已过期且带 must-revalidate 的条目必须返回 `ActionRevalidate`，即使错误兜底窗口还没结束也不能直接给出旧内容。
7. 过期但落在 stale-while-revalidate 窗口内的条目返回 `ActionStale` 并标记降级；stale-if-error 是独立窗口，只在源站出错时启用，且不得越过 must-revalidate 的限制。
8. 再验证返回未修改时只刷新元数据，保留正文与实体标签，来源标为 `SourceRevalidated`，本地驻留年龄继续累加而不是清零，并累计再验证次数。
9. 再验证返回已修改时旧条目立即失效，动作是 `ActionOrigin`，来源标为 `SourceOrigin`，调用方必须重新写入新表示后才能再次命中。
10. `SetVary` 的名称列表不能为空，否则返回 `ErrBadVary`；缓存键由方法、路径与 Vary 列出的请求头值组成，头名按规范化集合处理，客户端头的书写顺序与大小写不影响归属。
11. 同一键并发查询且条目已过期时只允许一个调用方拿到 `ActionOrigin` 去回源，其余调用方拿到 `ActionWait`，不得出现多个填充者同时开工。
12. `Purge` 移除条目并累计清除次数，重复清除返回 `ErrKeyNotFound`；`Snapshot` 覆盖条目、Vary 表与计数，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不破坏现有条目，恢复后清除与回源计数继续累计而不是回退到快照前的旧值。

并发与容量约束：条目表、Vary 表与回源占位必须在同一临界区内更新，回源资格只能发一张；条目数量、Vary 名称数量都是硬顶，超限请求不得先写入再回滚。

验收口径：在包目录执行 `go test ./...`，15 条测试应全部通过；不得修改测试、跳过用例或按固定键名写死结果。并发回源与时点边界请自行构造场景核验，只做本地实现。