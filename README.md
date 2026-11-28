周五下午，客服转来一条授权故障：用户在浏览器回退后把同一个授权码又提交了一次，接入层没有明确拒绝，反而沿着第一次的响应继续下发；同一天运维把回调地址从测试域切到正式域，旧地址发起的兑换既没有说清原因，也没有把码留住，用户换回正确地址重试时只看到码不存在。请在模块 `gsb/batch50-go-safety-auth-01` 的 `pkce_code_vault.go` 中把 `PkceCodeVault` 的签发、兑换与作废台账理顺，包名 `task`，测试经 `gsb/batch50-go-safety-auth-01` 导入。

关键签名：

```go
NewPkceCodeVault(cfg VaultConfig) *PkceCodeVault
SetNow(now time.Time)
RegisterClient(clientID, subject string) error
Issue(clientID, redirectURI, challenge, method string) (Code, error)
Redeem(codeID, clientID, verifier, redirectURI string) (Grant, error)
Lookup(codeID string) (Code, bool)
RevokeCode(codeID string) error
RevokeBySubject(subject string) int
Expire(now time.Time) int
PendingCount(clientID string) int
Stats(clientID string) (ClientStats, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. 客户端号与主体必须同时非空才能登记；空白客户端返回 `ErrInvalidClient`，空白主体返回 `ErrInvalidSubject`，被拒绝的登记不得占用任何配额。
2. 只有已登记的客户端能签发授权码，未登记返回 `ErrInvalidClient`；回调地址或挑战值为空白分别返回 `ErrInvalidRedirect`、`ErrInvalidChallenge`。
3. 校验方法只认 `S256` 与 `plain`，其他取值返回 `ErrUnsupportedMethod`；签发的码要原样带回客户端、主体、回调地址、挑战值和方法，过期时刻等于签发时刻加配置的存活期，当前时刻统一由 `SetNow` 注入。
4. 每客户端未兑换码数量受配置硬顶约束，超出返回 `ErrClientQuota`，不得挤掉已有码；`PendingCount` 给出当前未兑换数量。
5. `S256` 兑换要求 verifier 与签发时的挑战值按同一规则比对，`plain` 逐字节相等，仅大小写不同也算不匹配并返回 `ErrVerifierMismatch`，两种方法不能互换。
6. 兑换失败必须能区分：码不存在返回 `ErrCodeNotFound`，超过存活期返回 `ErrCodeExpired`，已被兑换返回 `ErrCodeRedeemed`，客户端不符返回 `ErrClientMismatch`。
7. 已兑换的码在存活期内再次提交，必须返回已兑换而不是不存在；兑换状态要保留到过期清理，不能兑完即删。
8. 回调地址与签发时不一致时先拒绝并返回 `ErrInvalidRedirect`，本次兑换不消耗该码，之后带正确回调地址仍能兑换成功。
9. 同一授权码的并发兑换只能有一个调用成功，其余调用按已兑换处理；失败方不得写入兑换记录，也不得减少客户端的未兑换计数。
10. `RevokeBySubject` 作废该主体名下全部未兑换码并返回条数，之后查询与兑换都视为不存在；`Expire` 删除已过期的未兑换码并返回删除数量。
11. `Snapshot` 覆盖客户端登记、每个码的绑定数据、兑换状态与过期时刻；`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot` 且不得破坏当前可用状态，恢复后未兑换码仍可按原 verifier 兑换。

硬约束：签发、兑换、作废与过期清理共用同一临界区，并发兑换不得出现双胜；快照必须原子读取，恢复要么全成要么全不成；未兑换数量与单码存活期都是硬上限，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发兑换与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
