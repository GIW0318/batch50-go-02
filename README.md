周一上线后，客服台收到一批怪工单：有用户在手机上只点了一次刷新就整族掉线，有人只是网络抖动重试了一下，账号却被判成令牌重用并强制下线；同一账号在两台设备上几乎同时刷新时，日志里只留一条成功记录，其余请求到底是失败还是命中缓存说不清楚，事后也查不出是哪个代号的令牌被重放。

安全组要求把刷新令牌的家族台账收成一个可判定的状态机，把签发、轮换、重用检测、整族吊销、过期回收和快照恢复放在同一处，落点是 `gsb/batch50-go-safety-auth2-01` 的 `refresh_family_ledger.go`，类型 `RefreshFamilyLedger`，包名 `task`。

关键签名：

```go
NewRefreshFamilyLedger(cfg FamilyConfig) *RefreshFamilyLedger
SetNow(now time.Time)
Issue(subject string) (Token, error)
Rotate(family, token string) (Token, error)
RevokeFamily(family string) int
DetectReuse(family, token string) bool
GC(now time.Time) int
Stats(family string) FamilyStat
ActiveFamilyCount(subject string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

`FamilyConfig` 携带 `MaxFamiliesPerSubject`、`MaxLiveTokensPerFamily`、`GraceWindow`、`TokenTTL`；`Token` 携带 `Family`、`Value`、`Subject`、`Generation`、`IssuedAt`、`ExpiresAt`；`FamilyStat` 携带 `Family`、`Subject`、`Generation`、`Live`、`Issued`、`Revoked`、`Reused`。

处理口径：

1. `Issue` 对空白主体返回 `ErrBlankSubject`；同一主体的在册家族数达到 `MaxFamiliesPerSubject` 时必须返回 `ErrFamilyLimit`，既不能新建家族，也不能挤掉已有家族。
2. `Issue` 新建的家族代数从 1 开始，令牌值非空且在该家族内唯一，`ExpiresAt` 等于当前时刻加 `TokenTTL`；此时 `Stats` 的 `Generation`、`Live`、`Issued` 都应为 1。
3. `Rotate` 遇到不存在的家族或不存在的令牌返回 `ErrTokenUnknown`；家族已吊销返回 `ErrFamilyRevoked`；令牌超过 `TokenTTL` 返回 `ErrTokenExpired`，三种情形不得互相顶替。
4. `Rotate` 成功后代数加一，旧代立刻退役但仍留在家族里，`Live` 保持 1、`Issued` 加一，新令牌值不得与旧值相同。
5. 已退役的令牌在 `GraceWindow` 之外再次提交时返回 `ErrReuseDetected`，并把整族标记为泄露：`Revoked` 与 `Reused` 同时为真，`DetectReuse` 对该令牌返回真，当前代的令牌也一并失效。
6. `RevokeFamily` 返回该族被作废的令牌条数，包含已退役但仍在账上的代号；对同一家族重复吊销返回 0 且状态不变。`DetectReuse` 对已退役且被提交过的令牌、以及整族被吊销的令牌返回真，对未使用的令牌和未知输入返回假。
7. `GC` 只回收最新令牌也已超过 `TokenTTL` 的家族，返回回收数量；被回收的家族按完全未知处理，未到期的家族一条都不能少。
8. `Stats` 返回 `Family`、`Subject`、`Generation`、`Live`、`Issued`、`Revoked`、`Reused`，未知家族返回零值而不是错误；`ActiveFamilyCount` 只统计未吊销的家族。
9. `Snapshot` 必须覆盖家族、每代令牌、退役标记、重用标记、吊销标记与当前代数；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不得破坏已有状态；恢复后的下一次轮换必须接着原代数递增，不能重发旧令牌值。
10. 主体与家族的对应关系要按家族逐个记账，不同主体的家族互不影响：吊销或回收某一族，不得让另一族的令牌失效、代数回退。
11. 宽限窗口内的第二次提交要返回首次轮换发出的同一枚令牌，并且不得把家族标记为泄露。
12. 同一代的并发轮换只允许一个请求真正推进代数，其余请求不推进代数、也不写重用墓碑；只有窗口之外的提交才触发整族吊销。

硬约束：容量检查与写入必须在同一个临界区内完成，同一主体的并发签发不得超出家族上限，并发轮换不得把代数推进两代，任何时刻读到的主账都不能处于半写状态。每主体家族数、每族保留代数、宽限时长和令牌有效期都是硬顶，超出时拒绝而不是截断或淘汰已有条目。快照与恢复必须全成或全不成。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发签发、窗口边界和重启恢复请自行构造场景核验，只做本地实现。
