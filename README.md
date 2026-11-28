内容分发网关上线后，客户端联调反馈同一份文档有时返回 JSON 有时返回 XML，质量值明明写了 0.9 的格式反而没有被选中；多语言站点上法语用户拿到了空白语言的占位页，严格模式还把本可降级的请求直接打回 406。请在模块 `gsb/batch50-go-app-server-02` 的 `content_negotiation_arbiter.go` 中完善 `ContentNegotiationArbiter`，包名 `task`，把 Accept、Accept-Language、Accept-Charset 三族请求头的裁决收成一套可复现的仲裁逻辑。

关键签名：

```go
NewContentNegotiationArbiter(cfg ArbiterConfig) *ContentNegotiationArbiter
AddOffer(o Offer) error
RemoveOffer(id string) error
Offer(id string) (Offer, bool)
Offers() []Offer
Negotiate(h Headers) (Choice, error)
Acceptable(h Headers, id string) bool
SetDefault(id string) error
SetStrict(on bool) error
Explain(h Headers) []Rank
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 注册表示时标识与媒体类型都不能为空白，质量值必须落在零到一之间，否则分别返回 `ErrBlankOffer` 与 `ErrInvalidQuality`；重复标识返回 `ErrOfferExists`，超出注册上限返回 `ErrOfferLimit`，被拒的注册不能占用名额。
2. 按标识查询已注册表示，未知标识返回 false；`Offers` 按注册顺序返回副本，调用方改写切片不得影响内部表。
3. 协商按质量值从高到低选择，媒体类型、语言、字符集三族的质量值共同决定排序；媒体范围不带质量值时按 1 处理，缺失的请求头按全通配处理；`Choice` 要带上命中的媒体类型、语言、字符集和最终质量。
4. 质量值相同时先比媒体范围的具体度，完整类型高于类型通配、类型通配高于全通配，具体度更高的表示胜出。
5. 显式 `q=0` 表示客户端拒绝该范围，其效力高于同族通配符的接受，即使通配符的质量值更高也不能选中被排除的表示。
6. 语言按前缀逐级回退，只从请求标签向更短前缀下降，先匹配完整标签再逐级缩短，不跨语系猜测，也不回退到内容为空的标签。
7. 字符集缺省按 UTF-8 处理，注册时缺失字符集也归一为 UTF-8；显式 `q=0` 的字符集必须拒绝，即使它是唯一可用的字符集。
8. 没有任何可接受表示时，严格模式返回 `ErrNotAcceptable` 并累计拒绝计数；宽松模式退回默认表示，结果标记降级且不返回错误，成功协商与降级各自计数。
9. `Acceptable` 只判定单个已注册表示在给定请求头下是否可接受，不改变协商与拒绝计数；未知标识一律返回 false。
10. `Explain` 按质量值、具体度、客户端出现顺序给出排序明细，同一质量与具体度时以客户端令牌出现顺序为准，服务端注册顺序不影响结果。
11. 协商只读一致性快照：新增表示与协商并发时不能看到半注册状态；`Snapshot` 覆盖注册表、默认表示与严格开关，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与容量约束：注册表读写必须串行化，并发协商与注册不得出现计数丢失；注册上限是硬顶，超限请求不能先写入再回滚，默认表示必须始终指向已注册的标识。

验收口径：在包目录执行 `go test ./...`，15 条测试应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发注册与协商请自行构造场景核验，只做本地实现。