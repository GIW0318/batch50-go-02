统一验签闸门上线后的第一个月，值班同学收到三条互相矛盾的反馈：签发方轮换密钥的那一小时里，一批本来合法的令牌被判成未知密钥，业务侧只能让用户重新登录；网关日志里某个签发方的验签调用量一夜涨了三个数量级，事后发现同一个令牌被重复校验了上千次；另有一批签名完全合法的令牌，头部带着尚未支持的临界字段，却被当作普通令牌放进了下游。

资源服务器要求把这套判定收进一个闸门，密钥集、算法与用途绑定、临界头、轮换宽限和验签预算都要在同一处裁决，落点是 `gsb/batch50-go-safety-auth2-03` 的 `jwt_verify_gate.go`，类型 `JwtVerifyGate`，包名 `task`。

令牌是三段式：前两段分别是 header 与 claims 的 base64url 无填充 JSON，第三段是用密钥材料对前两段拼接结果做的 HMAC-SHA256，同样 base64url 无填充。header 必带 `alg`、`kid`、`typ`，可选 `crit`、`cty`；claims 必带 `iss`、`sub`、`aud`、`exp`，可选 `nbf`。

关键签名：

```go
NewJwtVerifyGate(cfg GateConfig) *JwtVerifyGate
SetNow(now time.Time)
AddKey(issuer string, k Key) error
RemoveKey(issuer, kid string) error
Rotate(issuer string, keys []Key) int
Verify(token string) (Claims, error)
VerifyAudience(token, audience string) error
Stats(issuer string) KeyStat
KeyCount(issuer string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

`GateConfig` 携带 `MaxKeysPerIssuer`、`RotationGrace`、`RotationGraceQuota`、`AllowedCritical`、`VerifyBudget`、`CacheTTL`；`Key` 携带 `ID`、`Algorithm`、`Use`、`Material`；`Claims` 携带 `Issuer`、`Subject`、`Audience`、`KeyID`、`Algorithm`、`ExpiresAt`、`Critical`；`KeyStat` 携带 `Issuer`、`Keys`、`Retired`、`Verified`、`Rejected`。

处理口径：

1. `AddKey` 对空白签发方、空白密钥标识、空白材料以及 `HS256`、`HS384`、`RS256`、`ES256` 之外的算法一律返回 `ErrInvalidKey`；同一签发方同一标识已经用另一种算法登记时报 `ErrKeyConflict`，同算法重复登记按幂等替换材料处理。
2. 每个签发方的在册密钥数受 `MaxKeysPerIssuer` 硬顶，超限报 `ErrKeyLimit`；`RemoveKey` 立即摘除密钥，标识不存在或不属于该签发方时报 `ErrUnknownKey`。
3. 段数不对、base64 解不开、JSON 结构不对，一律 `ErrMalformedToken`，不得 panic 或带着半份数据继续；`typ` 不是 `JWT` 或 `cty` 非空时报 `ErrTypeMismatch`。
4. 密钥按 claims 的签发方与 header 的密钥标识联合查找，任一段对不上报 `ErrUnknownKey`。
5. 对称算法族与公钥算法族不得互转，跨族时报 `ErrAlgorithmFamily`；同族但算法不同报 `ErrAlgorithmMismatch`；密钥用途必须是签名用途，否则 `ErrUseMismatch`。
6. 签名比对失败报 `ErrSignatureInvalid`；`exp` 缺失或早于当前时刻报 `ErrTokenExpired`；`nbf` 晚于当前时刻报 `ErrTokenNotYetValid`。
7. `VerifyAudience` 先完成完整验签，再要求给定受众命中令牌 `aud` 中的一项，否则报 `ErrAudienceMismatch`。
8. `Rotate` 用新密钥集替换当前集，被撤下的密钥进入宽限期仍然可以验签，宽限期结束后按未知密钥处理；返回值是轮换后仍在册的密钥条数，包含宽限期内的旧钥。
9. 验签预算按令牌摘要计账：同一枚令牌在 `CacheTTL` 内重复校验直接取缓存结果、不再消耗预算，不同令牌超出预算报 `ErrBudgetExhausted`；`Stats` 的 `Verified` 记成功次数、`Rejected` 记失败次数，`Keys` 只数在册钥、`Retired` 只数宽限期内旧钥。
10. 同一密钥标识在新旧两代密钥上短暂共存时，必须先按算法过滤再按标识选择，旧密钥不得验新算法令牌。
11. 临界头非空但签名合法的令牌要整体拒绝，不得忽略未知头。
12. 验签失败的令牌不得写入成功缓存，也不得消耗轮换宽限配额。

硬约束：密钥集的读取、轮换与摘除必须互斥，任何一次验签要么看到完整的旧集、要么看到完整的新集；同一枚令牌的并发校验只允许消耗一次预算，其余请求取同一份结果。密钥数、临界头白名单条数、宽限配额与验签预算都是硬顶，超出时拒绝而不是降级放行。快照要覆盖密钥、宽限状态、预算计数与统计，恢复必须全成或全不成。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定令牌写死结果。并发验签、轮换宽限和重启恢复请自行构造场景核验，只做本地实现。
