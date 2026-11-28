# batch50-go-data-crawl-01

站点采集组在周三凌晨替换了门户的 robots 文件，抓取队列随后出现两种相反的投诉：一部分频道页被判成禁止访问，另一部分本该拦下的商品筛选页却被反复抓取；同一批用户代理在测试机上拿到的抓取间隔是 3 秒，在采集机上却是 0，对方站点直接把我们的爬虫限流。夜间巡检还发现，有个站点把文件写坏以后，采集器没有停手，仍按上一版规则继续跑，值班同学在日志里也查不出被拦的原因。问题集中在 robots 解析与许可判定这一层，落点是 `gsb/batch50-go-data-crawl-01` 的 `robots_policy_planner.go`，类型名 `RobotsPolicyPlanner`，包名 `task`，只允许使用标准库。

需要用到的接口：

```go
NewRobotsPolicyPlanner(cfg Config) *RobotsPolicyPlanner
Load(host, body string) error
SelectHost(host string) error
Group(agent string) (Group, error)
Allows(agent, path string) (bool, error)
CrawlDelay(agent string) (time.Duration, error)
Sitemaps() []string
Explain(agent, path string) (Rule, error)
SetDefaultDelay(d time.Duration) error
SetBudget(b Budget) error
Expire(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 主机名为空白时 `Load` 直接拒绝并返回 `ErrBlankHost`，已有策略不受影响；同一主机重复加载以最后一次为准，整份替换，不做增量合并。
2. 文件以 `User-agent` 起组，连续的 `User-agent` 行并入同一组；`Allow`、`Disallow`、`Crawl-delay` 归入当前组，`Sitemap` 是站点级条目；`#` 之后为注释，空行跳过，指令名大小写不敏感。
3. 规则行出现在任何 `User-agent` 之前、`Crawl-delay` 不是非负数值（按秒计），都属于解析失败：`Load` 返回 `ErrParseFailed`，该主机转为全拒绝并保留原因，不得回退到上一次的规则。
4. 组数、规则总数、单条模式长度分别受 `Budget` 硬顶约束，超限返回 `ErrGroupLimit`、`ErrRuleLimit`、`ErrRuleTooLong`；这类拒绝是原子的，原有策略必须原样保留。
5. `Load` 成功后该主机成为当前判定对象，也可用 `SelectHost` 显式切换；切换不存在或已过期的主机返回 `ErrHostNotFound`。
6. `Group` 把用户代理收敛到产品记号，在已加载分组里按记号前缀取最具体的一个；没有具体分组命中时回落到 `*` 分组；两者都不存在时报 `ErrHostNotFound`。
7. `Allows` 在命中分组内取最长匹配模式判定，`*` 匹配任意长度的路径片段；同一路径没有任何规则命中时按放行处理；普通拒绝返回 `false` 与空错误，只有整份策略不可用时才返回 `ErrPolicyDenied`。
8. `Explain` 回填命中的分组、模式、放行结论与原因，供值班同学核对。
9. `CrawlDelay` 只取命中分组自己的延迟；该分组没写延迟时用 `SetDefaultDelay` 设定的值；`SetDefaultDelay` 拒绝负值并返回 `ErrInvalidDelay`。
10. `SetBudget` 的任一项非正时返回 `ErrInvalidBudget`，已加载策略不受影响；`Sitemaps` 汇总所有已加载主机的站点级条目，去重后按字典序返回。
11. `Expire` 按配置的有效期清掉过期主机并返回清理条数，未过期主机不受影响；主机过期后不能再被选中判定。
12. 所有读写共用同一把锁，`Load` 与 `Expire` 对同一主机要么整份生效要么完全不生效；`Snapshot` 与 `Restore` 必须整份保存和整份替换，快照损坏返回 `ErrBadSnapshot` 且不破坏当前有效策略。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定主机名写死结果；并发加载、过期与恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-crawl-01`，包名 `task`，实现文件 `robots_policy_planner.go`，测试文件位于 `tests/test_robots_policy_planner_test.go`。
