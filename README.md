边缘接入层切换到新网关后，回源日志里同时出现两种地址：一部分连接的真实客户端地址被改写成了负载均衡器地址，另一部分请求的源地址莫名变成内网地址；同一条连接上先后出现文本版和二进制版代理头，二进制头声明的地址族与后续流量对不上，扩展字段长度还能把整条连接撑爆。安全组复核时发现，来自未登记网段的伪造代理头也把连接元数据改掉了，审计里却没有任何拒绝记录。

落点是 gsb/batch50-go-safety-net2-03 的 proxy_header_fence.go，类型 ProxyHeaderFence，包名 task，测试经 gsb/batch50-go-safety-net2-03 导入。

关键签名：

```go
NewProxyHeaderFence(cfg FenceConfig) *ProxyHeaderFence
SetTrusted(cidrs []netip.Prefix) error
ParseV1(line []byte) (Addr, error)
ParseV2(pkt []byte) (Addr, error)
Accept(remote netip.Addr, raw []byte) (Conn, error)
Trusted(remote netip.Addr) bool
TLVs() []TLV
Stats() FenceStats
Reset() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. SetTrusted 只接受有效前缀列表，空列表返回 ErrNoTrustedCIDR，非法前缀返回 ErrInvalidCIDR；每次调用整表替换而不是追加。
2. Trusted 按前缀成员判断，未登记网段一律返回假，IPv4 与 IPv6 分别匹配，地址为零值时直接返回假。
3. ParseV1 解析文本版的 TCP4 与 TCP6 源目地址与端口，行尾必须是 CRLF，地址与端口出现在正确位置。
4. 文本版协议字不认识时返回 ErrUnsupportedFamily；字段数量不足、端口越界或地址非法返回 ErrMalformedHeader。
5. ParseV2 校验 12 字节签名、版本命令字节与长度字段，长度与实际载荷不一致返回 ErrMalformedHeader。
6. 二进制版按地址族与传输协议组合解析 IPv4 与 IPv6 的流式和数据报地址，端口按大端读取。
7. 二进制头声明未知地址族时按无地址处理，不猜测成 IPv4 解析。
8. 扩展字段逐条解析，单条长度与总条数都受上限约束，超过返回 ErrTLVLimit，已解析的字段不残留。
9. 校验和失败时丢弃整个头但连接继续，后续字节按原样交付。
10. Accept 只对受信来源解析头；未受信来源伪造的文本头既不改变连接源地址，也不触发解析错误，按普通载荷透传。
11. 同一连接重复出现的头只认第一个，后续头按普通载荷处理；每条连接的头字节预算独立计算，超限返回 ErrHeaderTooLong。
12. 快照覆盖受信前缀、统计、扩展字段与已见头集合；Restore 整份替换，损坏载荷返回 ErrBadSnapshot 且保留原状态。

并发与原子约束：SetTrusted、Accept、ParseV1、ParseV2、Snapshot 与 Restore 在同一把锁下串行；同一连接的首次头判定与统计累加是一个临界区，并发连接之间互不串扰，任何一条连接被拒绝都不影响其它连接。

容量与顺序约束：头字节预算、扩展字段条数与单条长度按配置硬顶；文本版与二进制版不得在同一连接上叠加，先到的那一版生效，后到的按普通载荷交付。

验收：在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发、重启恢复与边界场景请自行构造核验，只做本地实现。
