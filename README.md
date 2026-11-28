# batch50-go-data-crawl-02

两条产品线合并后，采集队列里同一篇文章被反复抓取：编辑看到的链接只是大小写、默认端口和多出来的 `./` 不同，指纹却各算各的；市场同事往投放链接里加了跟踪参数，同一落地页又被当成新页面排了一遍；几个老站点搬迁后留下的跳转别名没有合并，抓取预算全耗在环形跳转上。运维还发现某个域名一次性塞进两万条待抓链接，把整张队列表拖慢。问题集中在 URL 归一与去重这一层，落点是 `gsb/batch50-go-data-crawl-02` 的 `url_canonical_deduper.go`，类型名 `UrlCanonicalDeduper`，包名 `task`，只允许使用标准库。

需要用到的接口：

```go
NewUrlCanonicalDeduper(cfg Config) *UrlCanonicalDeduper
Canonical(raw string) (Canonical, error)
Fingerprint(raw string) (string, error)
Add(raw string, priority int) (bool, error)
Alias(from, to string) error
Resolve(raw string) (string, error)
Next(budget int) []string
SetRules(r Rules) error
SetHostQuota(host string, n int) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 空串或全空白返回 `ErrEmptyURL`；方案不是 http、https 返回 `ErrUnsupportedScheme`；没有主机名返回 `ErrMissingHost`。
2. 归一化时方案与主机转小写、去掉主机尾部点、丢弃用户信息，http 省略 80 端口、https 省略 443 端口，路径为空补成 `/`。
3. 路径按点段折叠，`..` 不得越过根；百分号编码只解码未保留字符，保留字符的转义保持大写形式。
4. 查询参数按键、值排序后重新拼接，命中 `Rules.TrackingParams` 的参数整条剔除；片段默认丢弃，`KeepFragment` 打开时保留。
5. `Fingerprint` 对归一化文本做稳定摘要，等价 URL 必须得到同一个指纹，不同归一化文本不得碰撞到同一指纹。
6. `Add` 按指纹去重：同指纹只保留优先级最高的一条，优先级提升返回 `true`，重复且不更高时返回 `false` 且不改动队列顺序与计数。
7. 每主机待抓条数与全局队列长度都是硬顶，超限分别返回 `ErrHostQuota`、`ErrQueueFull`，被拒的请求不得写入任何计数。
8. `Alias` 以归一化文本登记别名，成环返回 `ErrAliasCycle`；`Resolve` 沿别名链解析到终点，没有别名时返回自身的归一化文本；链长超过 `Rules.MaxAliasDepth` 时按原样返回，不返回中间节点。
9. `Next` 按优先级降序出队，同优先级按指纹字典序，返回归一化文本；已经出队的 URL 再次入队按幂等忽略，但它的别名仍可被解析。
10. `SetRules` 校验跟踪参数非空且全小写、别名深度为正，非法返回 `ErrInvalidRules`；`SetHostQuota` 只接受正整数，否则返回 `ErrInvalidQuota`，已有排队条目不受影响。
11. 写入、出队与别名解析共用同一把锁，同指纹并发入队只允许一次成功；`Stats` 的待抓、已出队、去重、别名计数必须与队列一致；`Snapshot` 与 `Restore` 整份保存与整份替换，快照损坏返回 `ErrBadSnapshot` 且不破坏当前队列。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定链接写死结果；并发入队、别名解析与恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-crawl-02`，包名 `task`，实现文件 `url_canonical_deduper.go`，测试文件位于 `tests/test_url_canonical_deduper_test.go`。
