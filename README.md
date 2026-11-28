赛季末冲分时段，客服收到玩家申诉：自己在对局里掉线被判定弃赛，连续两场后冷却时间从五分钟直接跳到一小时，另一名只是同队开黑的玩家也跟着被禁；还有人打完一场正常对局后发现冷却没有按场次抵扣，反而从头开始计时。请在模块 `gsb/batch50-go-game-other-04` 的 `abandon_penalty_ledger.go` 中把 `AbandonPenaltyLedger` 的弃赛记账、阶梯冷却与队伍连带理顺，包名 `task`，测试经 `gsb/batch50-go-game-other-04` 导入。

关键签名：

```go
NewAbandonPenaltyLedger(cfg LedgerConfig) *AbandonPenaltyLedger
RecordAbandon(matchID, player string, at int64) (Penalty, error)
RecordComplete(matchID, player string, at int64) (Penalty, error)
Current(player string, at int64) (Penalty, error)
Decay(player string, at int64) int
SetLadder(tiers []Tier) error
SetParty(matchID string, players []string, captain string) error
PartyPenalty(matchID string) []Penalty
Forgive(player, reason string) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

行为要求：

1. `RecordAbandon` 拒绝空白对局号、空白玩家与负数时刻，分别返回 `ErrInvalidInput` 与 `ErrInvalidTime`；被拒上报不留记录，也不占记录额度。
2. 弃赛按最近窗口内的次数升档，档位上限为阶梯长度；窗口外的旧弃赛不参与本次计数，档位不因窗口滑动而回落；`Penalty` 给出窗口内次数、档位、冷却秒数与截止时刻。
3. 冷却截止只增不减：同一玩家再次弃赛时，新截止取原截止与当前时刻加新档冷却中的较大者，不能把已有冷却改短。
4. `RecordComplete` 按场次抵扣一档，只降档不退还已消耗的冷却时间；没有生效惩罚时返回 `ErrNoActivePenalty`。
5. `Current` 给出当前档位、剩余冷却与截止时刻，冷却走完则档位归零；未知玩家返回 `ErrPlayerNotFound`。
6. `Decay` 返回当前有效档位，冷却未走完按原档，走完归零，未知玩家返回零。
7. `SetLadder` 校验阶梯：空阶梯、次数非递增、冷却非递增或非正都返回 `ErrLadderInvalid`；档位数超过 `MaxTiers` 返回 `ErrLadderLimit`，被拒阶梯不生效。
8. 自定义阶梯后新弃赛按新阶梯计算，不追溯改写已经生效的截止时刻。
9. 队伍连带只处罚实际弃赛者与队长，队长只追加标记，不改变其他队员的档位；`PartyPenalty` 按对局返回弃赛者与队长条目，其他队员不出现。
10. `Forgive` 清空该玩家的生效档位与冷却并记录原因，原因为空白返回 `ErrInvalidReason`，无生效惩罚返回 `ErrNoActivePenalty`，未知玩家返回 `ErrPlayerNotFound`。
11. 同一对局同一玩家重复上报按对局号与玩家号幂等，只计一次不重复升档；窗口长度、档位数与单玩家记录数都是硬上限；`Snapshot` 保存窗口内弃赛时刻与当前档位，`Restore` 损坏载荷返回 `ErrBadSnapshot`。

硬约束：同一玩家的记账、抵扣与宽恕共用同一个临界区，并发上报不得重复升档或把冷却改短；重复上报按对局号与玩家号幂等；窗口长度、阶梯档位与单玩家记录数是硬上限；快照恢复要么全成要么全不成，恢复后已消耗的冷却不得被重置。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；并发上报与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
