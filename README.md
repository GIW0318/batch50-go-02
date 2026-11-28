品牌侧收到外部报告，说一个营销子域被指向了陌生服务，页面内容已经被人替换；安全组回查区域记录，发现 CNAME 指向的托管服务早已下线，而清单里没有任何告警。继续排查又看到更麻烦的情况：同一个悬空目标被三条子域共享，报告里只出现一条却说不清来源；一条 CNAME 链在解析上限处被截断，系统直接判成可接管；委派出去的子区域其实已经登记，只是还没有地址记录，也被算成接管风险；值班同学临时抑制的条目第二天从报表里消失，复测无法解释。请修 `gsb/batch50-go-safety-vuln-05` 的 `subdomain_takeover_auditor.go`，类型 `SubdomainTakeoverAuditor`，包名 `task`，把区域记录解析、服务指纹归属与悬空判定收成一套可复核的证据链。

关键签名保持：

```go
NewSubdomainTakeoverAuditor(b Budget) *SubdomainTakeoverAuditor
LoadZone(zone string, records []Record) error
Resolve(name string) (Chain, error)
SetProvider(provider string, suffixes []string, markers []string) error
Audit(name string) (Finding, error)
Scan() (Report, error)
Explain(name string) (Trace, error)
SetBudget(b Budget) error
Suppress(name, reason string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 区域名为空白、记录为空直接拒绝；记录类型只收 A、AAAA、CNAME、NS，其它类型报 `ErrBadRecordType`；记录名必须等于区域名或落在区域后缀内，越界报 `ErrBadRecordName`；条数超过 `Budget.MaxRecords` 报 `ErrRecordLimit`。
2. `Resolve` 逐跳跟随 CNAME，返回完整跳列表与终止名；终止名有 A 或 AAAA 记录时为 `resolved`，没有任何记录时为 `missing`；成环报 `ErrCnameLoop`；超过 `Budget.MaxHops` 时判为 `uncertain`，不返回地址结论。
3. `SetProvider` 登记服务后缀与响应对照串，名称或后缀为空报 `ErrBlankProvider`，重名报 `ErrProviderExists`，数量超过 `Budget.MaxProviders` 报 `ErrProviderLimit`；后缀匹配按完整标签边界，不能只做字符串尾匹配。
4. `Audit` 对终止名有地址的记 `safe`；终止名无地址且命中已知服务后缀时记 `dangling`，并带上服务名与目标；无地址又不命中任何后缀时记 `uncertain`，不能凭猜测判接管。
5. NS 委派到未登记区域要单独归因为 `delegated`，CNAME 指向本区域内通配记录也要单独归因，两类都不能混进普通悬空结论。
6. 同一个悬空目标被多条子域共享时，归属结论只产生一条，但每条来源都要能在证据里回溯，不能只留最后一条记录。
7. CNAME 链在跳数上限处被截断时判为 `uncertain` 而不是悬空，且这次截断不消耗服务指纹匹配次数，后续审计仍能正常比对后缀。
8. 委派到已经登记、但区域里没有任何地址记录的子区域按 `uncertain` 处理，不直接判成可接管；只有未登记区域才进入委派归因。
9. 每个区域的解析次数受 `Budget.MaxResolutions` 限制，耗尽后新请求报 `ErrResolutionBudget` 并保持原结论不变；跳数、记录数、服务数三类上限同时生效，不能靠拆分区域绕过。
10. `Suppress` 要求名称已登记、原因非空，重复抑制报 `ErrAlreadySuppressed`；`Scan` 按域名升序稳定输出并给出悬空、安全、不确定计数，被抑制项不进入结论但证据仍保留在结果里。
11. `Snapshot` 覆盖区域记录、服务登记、抑制原因、预算与已用解析次数，`Restore` 整份替换；损坏数据报 `ErrBadSnapshot` 且不得破坏当前区域表，恢复后解析计数与抑制状态延续。

硬约束：区域装载、解析、审计与抑制共享同一份区域表，解析次数递增与结论写入是一个临界区；记录数、跳数、解析次数与服务数四类上限同时生效；快照恢复全成或全不成。验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定域名写死；并发与恢复场景自行验证，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径为 `gsb/batch50-go-safety-vuln-05`，源码文件是 `subdomain_takeover_auditor.go`，测试位于 `tests/test_subdomain_takeover_auditor_test.go`，包名均为 `task`。只使用标准库。
