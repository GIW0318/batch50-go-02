开放平台放开自助注册后的第一次月度对账就露了三个口子：同一个应用连点两次提交，后台多出一套客户端标识和密钥，还多占了一格租户配额；有团队把客户端的回调地址清空之后，原来的回调地址居然还能通过校验；另有一台设备的软件标识在两天里注册出上千个客户端，把整个租户的名额吃满。

安全组要求把注册入口的准入审计收口到一处，覆盖授权组合、回调地址、软件声明、配额与吊销，落点是 `gsb/batch50-go-safety-auth2-02` 的 `client_registration_auditor.go`，类型 `ClientRegistrationAuditor`，包名 `task`。

关键签名：

```go
NewClientRegistrationAuditor(policy RegistrationPolicy) *ClientRegistrationAuditor
SetNow(now time.Time)
Register(req RegisterRequest) (Client, error)
Update(clientID string, req UpdateRequest) (Client, error)
ValidateRedirect(clientID, uri string) error
BindSoftware(clientID, softwareID, statement string) error
Quota(tenant string) QuotaState
Revoke(clientID string) error
Lookup(clientID string) (Client, bool)
ClientCount(tenant string) int
CheckGrantMatrix(grantType, responseType string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

`RegistrationPolicy` 携带 `MaxClientsPerTenant`、`MaxRedirectURIsPerClient`、`MaxRegistrationsPerSoftware`；`RegisterRequest` 携带 `Tenant`、`Name`、`GrantType`、`ResponseType`、`RedirectURIs`、`SoftwareID`、`SoftwareStatement`、`IdempotencyKey`、`Public`；`UpdateRequest` 携带 `Name`、`GrantType`、`ResponseType`、`RedirectURIs`；`Client` 携带 `ID`、`Secret`、`Tenant`、`Name`、`GrantType`、`ResponseType`、`RedirectURIs`、`SoftwareID`、`State`、`Version`、`CreatedAt`；`QuotaState` 携带 `Tenant`、`Clients`、`Limit`、`Remaining`。

处理口径：

1. 租户或名称为空白时分别返回 `ErrBlankTenant` 与 `ErrBlankClientName`；被拒的请求不得留下半条记录，也不得占掉配额。新建客户端的 `State` 为 `ClientActive`，`Version` 从 1 开始。
2. 授权类型与响应类型按固定矩阵判定：`authorization_code` 配 `code`，`implicit` 配 `token` 或 `id_token`，`client_credentials` 与 `refresh_token` 只接受空响应类型，其余组合一律 `ErrGrantMatrix`；公共客户端不得使用 `client_credentials`。`CheckGrantMatrix`、`Register`、`Update` 共用这套判定。
3. 回调地址逐条校验：必须是带主机名的绝对地址，只允许 `https`；主机为 `127.0.0.1`、`::1` 或 `localhost` 时允许 `http`；带片段、带用户名口令、主机含通配符一律 `ErrRedirectURI`；协议既不是 `https` 也不是回环 `http` 时报 `ErrRedirectHTTPS`。单客户端回调地址条数另有硬顶，超过 `MaxRedirectURIsPerClient` 报 `ErrRedirectLimit`，整条注册拒绝。
4. 租户客户端总量受 `MaxClientsPerTenant` 硬顶，超限报 `ErrTenantQuota`；`Quota` 返回 `Tenant`、`Clients`、`Limit`、`Remaining`，吊销后名额释放，没有客户端的租户也要返回上限与剩余。
5. `Update` 先整份校验再替换元数据，成功时 `Version` 加一；任何一项不通过都要整条回滚，旧名称、旧回调地址、旧版本必须保持可解析。
6. `ValidateRedirect` 的判定顺序固定：客户端不存在报 `ErrClientNotFound`，已吊销报 `ErrClientRevoked`，地址语法有问题报 `ErrRedirectURI` 或 `ErrRedirectHTTPS`，语法合法但不在登记列表里报 `ErrRedirectUnknown`。
7. 软件声明必须是 `iss=<软件标识>;exp=<秒级时间戳>` 形式，解析失败报 `ErrBadStatement`，发行方与传入的软件标识不一致报 `ErrSoftwareMismatch`；同一软件标识的设备注册数受 `MaxRegistrationsPerSoftware` 硬顶，超限报 `ErrSoftwareLimit`；重复绑定同一软件标识按幂等成功处理。
8. `Revoke` 对不存在的客户端报 `ErrClientNotFound`，对已吊销的客户端按幂等成功；吊销后 `ValidateRedirect` 与 `Update` 都按 `ErrClientRevoked` 拒绝，`ClientCount` 与租户配额不再计入该客户端。
9. `Snapshot` 要覆盖客户端、租户配额占用、软件绑定与版本；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏已有状态；恢复后配额判定与回调校验照旧生效。
10. 同一个幂等键的重放必须返回首次签发的客户端标识与凭据，且不得重复占用租户配额。
11. 更新时把回调地址清空要按无效拒绝，旧的回调地址仍保持可解析。
12. 软件声明的发行方与软件标识归属不一致时必须拒绝注册，不得把这次注册降级成公共客户端。

硬约束：租户配额、回调条数、每软件设备数的检查必须和写入在同一个临界区内完成，并发注册不得超卖，也不得出现占了名额却没有客户端记录的情况；同一幂等键的并发重放只能落地一条记录。三类上限都是硬顶，超出时整条拒绝，不能截断回调列表或挤掉已有客户端。快照与恢复必须全成或全不成。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发注册、幂等重放和重启恢复请自行构造场景核验，只做本地实现。
