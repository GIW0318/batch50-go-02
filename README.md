监控平台给 CoAP 网关加了一条告警：某个地址用几十字节的 GET 把几 KB 的传感器快照拉了几千次，出口带宽被打满，按单源请求数算却没超；另一批请求发往组播地址，网关照样回了整份资源，响应比请求大出几十倍；还有人把一份大资源切成很多块来取，逐块算都合规，合起来却把预算吃穿。事后排查还发现，地址被网络地址转换重绑定之后，旧令牌还能继续用，源地址校验形同虚设，重启后配额与令牌状态也全部归零。

改动落在模块 `gsb/batch50-go-safety-netfix-02` 的 `coap_amplification_guard.go`，类型 `CoapAmplificationGuard`，包名 `task`，只用标准库。关键签名：

```go
NewCoapAmplificationGuard(cfg Config) *CoapAmplificationGuard
Config.Validate() error
SetNow(now time.Time)
VerifySource(addr, token string) error
Handle(req Request) (Response, error)
Observe(resource, addr string) error
SetQuota(addr string, q Quota) error
Quota(addr string) (Quota, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
Stats() Stats
```

处理口径：

一、配置必须自洽：密钥空白，令牌有效期、配额窗口、单窗请求上限、最大响应字节、最小响应字节、块预算、源条目上限、配额条目上限、单源订阅上限任一非正，校验按 ErrInvalidConfig 拒绝。

二、令牌按源地址与时间窗计算：取「密钥:源地址:窗口序号」的 SHA-256 十六进制小写前十六位，窗口序号为当前时刻除以令牌有效期取整；地址空白返回 ErrBadRequest，令牌为空或与期望不符返回 ErrBadToken。

三、同源重复验证只计一次，验证成功后该源在令牌有效期内视为已验证；时间窗推进后旧令牌失效，后续请求返回 ErrTokenExpired，必须重新验证。

四、Handle 先校验请求本身：请求号、源地址、资源路径任一空白，请求字节非正、响应字节为负或分块数小于一，均返回 ErrBadRequest，且不消耗配额。

五、未验证的源不得进入处理流程，返回 ErrSourceUnverified；源地址变化后原令牌不能沿用，必须按新地址重新验证。

六、响应总量按单块字节乘分块数计算，再与请求字节相比得出放大比；总量超过单请求块预算直接抑制，超过单响应字节上限也抑制，放大比超过上限同样抑制。

七、被抑制的请求返回最小响应：结论码 2.03，负载为最小响应字节，并附带原因码 amplification_ratio、response_too_large 或 block_budget；正常响应结论码 2.05，负载为响应总量。

八、组播请求不得返回大响应，只允许抑制或最小响应，原因码 multicast_suppressed，且不计入按源配额。

九、按源配额同时约束窗口内请求数与响应字节总量：未单独设置的源只用配置的默认请求上限，超限返回 ErrQuotaExceeded 并计入拒绝计数，被拒绝的请求不推进窗口计数。

十、SetQuota 的地址空白返回 ErrBadRequest，请求数或字节上限非正返回 ErrBadQuota，条目数超过上限返回 ErrQuotaLimit；Quota 返回已设置的副本，未设置时返回零值与假。

十一、Observe 登记观察订阅：资源或地址空白返回 ErrBadRequest，单源订阅数超过上限返回 ErrObserveLimit，重复订阅同一资源按幂等成功处理。

十二、快照覆盖已验证源、令牌窗口、配额、观察订阅与计数；恢复后配额与源验证继续生效；损坏数据返回 ErrBadSnapshot，且不得破坏当前状态。

硬约束：同一源的配额计数、窗口推进与令牌窗口判定必须在一个临界区完成，并发请求不得超卖配额，也不得丢计数；令牌与窗口一律按调用方给出的时钟计算，不依赖真实时间；单源配额、令牌有效期、源条目、配额条目与观察订阅数都是硬上限，不能靠追加记录绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全部通过；不得修改用例、跳过或按固定输入写死结果；并发与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
