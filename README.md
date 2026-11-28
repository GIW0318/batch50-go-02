周五晚高峰，一张排位对局卡在禁选阶段：两名玩家几乎同时提交禁用，界面一边提示轮到二号位，一边把三号位的提交判成失败，随后两人都停在等待；另一张对局的玩家断线重连后倒计时被重置，回来后还没出手就被系统代禁，客服记录里被代禁的英雄也和玩家的常用列表对不上。请在模块 `gsb/batch50-go-game-other-01` 的 `draft_phase_arbiter.go` 中把 `DraftPhaseArbiter` 的轮次推进、超时兜底与重连续接理顺，包名 `task`，测试经 `gsb/batch50-go-game-other-01` 导入。

关键签名：

```go
NewDraftPhaseArbiter(cfg DraftConfig) *DraftPhaseArbiter
DefinePool(pool []string) error
Start(matchID string, seats int) (Phase, error)
Ban(matchID, seat, id string) error
Pick(matchID, seat, id string) (Phase, error)
Preselect(matchID, seat, id string) error
Timeout(matchID string) (Phase, error)
State(matchID string) (Phase, error)
Resume(matchID string, at int64) (Phase, error)
SetClock(now func() int64) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. `DefinePool` 拒绝空池、空白标识、重复标识和超过 `MaxPool` 的池，拒绝后池保持原样。
2. 未定义池时 `Start` 返回 `ErrPoolUndefined`；座位数必须在一到 `MaxSeats` 之间，否则返回 `ErrSeatsOutOfRange`；同一对局号重复开局返回 `ErrMatchExists`。
3. 开局返回第一轮禁用的行动座位与剩余毫秒，轮次从一计；禁选轮在前、挑选轮在后，座位按蛇形往返推进。
4. `Ban` 只接受当前行动座位；座位不符返回 `ErrNotYourTurn`，英雄不在池中返回 `ErrNotInPool`，已被禁或已选返回 `ErrHeroUsed`。
5. 同一座位同一轮重复提交按幂等处理，`Ban` 返回成功且不重复记录，`Pick` 原样返回当前阶段，不消耗轮次也不推进座位。
6. `Pick` 只在挑选阶段有效，禁选阶段调用返回 `ErrWrongStep`；成功后把英雄记入已选清单并推进座位。
7. `Preselect` 只登记该座位的预选，不推进轮次；预选不在池中或已被占用时返回错误，但不影响后续行动。
8. 超时由服务端代选并只推进一步：禁选阶段取字典序最小的可用项，挑选阶段优先取该座位预选，预选不可用时按同一规则回落。
9. `State` 返回阶段副本，未知对局返回 `ErrMatchNotFound`；整局结束后 `Done` 为真且行动座位为空。
10. `Resume` 按剩余时间续接，断线期间不消耗也不补发超时，续接后的截止时刻等于传入时刻加剩余毫秒。
11. 同一轮两个座位同时提交时只接受当前行动座位，另一座位保持等待并返回 `ErrNotYourTurn`，不得两个都生效。
12. `Snapshot` 覆盖轮次、已用池、每座剩余时间与预选；`Restore` 损坏载荷返回 `ErrBadSnapshot` 且不破坏当前对局，恢复后可继续推进。

硬约束：同一对局的提交、超时与重连共用同一临界区，同一轮只能推进一次；快照读取与恢复要么全成要么全不成；座位数、对局数、池大小与回合数都是硬上限，不能靠追加绕过。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发提交、超时与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
