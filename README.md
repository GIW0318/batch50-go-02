周一一早，园区物联网平台的值班同学同时收到三张互相矛盾的工单：同一批温控设备，有的订阅被网关整片拒收，有的却拿到了不该有的写权限；运维在控制台给采集进程补了一条 `plant/+/temp` 的授权后，`plant/room-a/temp` 能订到，`plant/room-a/humidity` 也被一起放行；更严重的是，一个只登记了普通主题授权的中转进程读到了 `$SYS` 下的 broker 状态，安全组要求当天给出结论。请在模块 `gsb/batch50-go-safety-net-01` 的 `topic_acl_matcher.go` 中完善 `TopicAclMatcher`（包名 `task`，测试经 `gsb/batch50-go-safety-net-01` 导入实现），把主题过滤器、访问模式、订阅配额与整份快照收进同一份授权台账。

关键签名：

```go
NewTopicAclMatcher(cfg AclConfig) *TopicAclMatcher
Grant(principal, filter string, access Access) error
Revoke(principal, filter string) error
Authorize(principal, topic string, access Access) (Decision, error)
Match(filter, topic string) (bool, error)
Grants(principal string) []Grant
SetQuota(principal string, maxSubs int) error
Quota(principal string) (int, bool)
Principals() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 主体空白返回 `ErrBlankPrincipal`，过滤器空白返回 `ErrBlankFilter`，访问模式只接受 `AccessRead` 与 `AccessWrite`，其它值返回 `ErrBadAccess`；被拒请求不得留下授权，也不得占用配额。
2. 过滤器长度超过 `AclConfig.MaxFilterLen` 返回 `ErrFilterTooLong`；`+` 必须独占一层，与其它字符粘在同一层时整条过滤器非法，返回 `ErrBadFilter`。
3. `#` 只允许作为过滤器最后一层单独出现；出现在中间或与其它字符混层时整条过滤器非法，既不参与匹配也不占配额。
4. 空层级与结尾斜杠都算真实层级，`a//b` 与 `a/b/` 各自的层数固定，匹配不得退化成字符串前缀比较。
5. 主题侧出现 `+` 或 `#` 一律拒绝，返回 `ErrTopicWildcard`；空主题返回 `ErrBlankTopic`，超长主题返回 `ErrTopicTooLong`。
6. 授权按主体、过滤器、访问模式三元组记账，重复授予返回 `ErrGrantExists` 且不重复计数；撤销不存在的授权返回 `ErrGrantNotFound`。
7. `Authorize` 只放行访问模式一致的授权，读授权不覆盖写；未命中时返回 `Allowed` 为 false、`Reason` 非空，且不返回错误。
8. `Match` 中 `+` 恰好吃掉一层，`#` 吃掉剩余所有层（剩余零层也算命中）；过滤器非法时返回错误而不是 false。
9. `$SYS` 前缀只对显式授予该前缀的主体开放，普通通配授权不得跨过这道隔离；主题匹配区分大小写，大小写不同视为不同主题。
10. `Grants` 返回按过滤器升序排列的副本并带单调递增的 `Seq`，调用方改写返回值不得影响内部状态；`SetQuota` 配额必须为正，超配返回 `ErrQuotaExceeded`，撤销后名额可复用，`Quota` 对未设置的主体返回默认值与 false。
11. 同一主体的并发授予要在一个临界区里完成重复判定与配额判定，恰好放行配额内的请求，其余返回 `ErrQuotaExceeded`，不能超卖；`Snapshot` 覆盖授权、配额、序号与配置上限，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前状态。

并发与容量是本单的重点：授权表、配额计数与快照恢复共享同一把锁，任何失败分支都不改变可见状态；过滤器长度、主题长度与每主体订阅数都是硬上限，不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果，并发与重启恢复请自行构造场景核验，只做本地实现。
