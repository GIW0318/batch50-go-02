公会战结束后的十分钟里，仓库连续出现异常：两名玩家同时点同一件稀有材料，双方界面都提示提取成功，仓库却只少了一件；失败一方的每日配额仍被扣掉；官员补放行一条前一天的申请时，申请人已经退会，材料没有回到原标签页，审计里还多出一条重复记录。请在模块 `gsb/batch50-go-game-dev2-04` 的 `guild_bank_ledger.go` 中完善 `GuildBankLedger`（包名 `task`），把阶级权限、每日配额、审批放行与账本恢复收成一套一致的逻辑。

关键签名：

```go
NewGuildBankLedger(cfg BankConfig) *GuildBankLedger
SetNow(now time.Time)
SetMemberRank(guild, member, rank string) error
SetRankLimit(guild, rank string, tab int, daily int) error
Deposit(guild, member string, item Item) error
Withdraw(guild, member string, req Request) (Receipt, error)
Approve(guild, officer, reqID string) error
Reject(guild, officer, reqID, reason string) error
Leave(guild, member string) error
Quota(guild, member string) QuotaState
Tabs(guild string) []Tab
Pending(guild string) []Request
Audit(guild string, n int) []Entry
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 公会标识、成员标识为空白分别返回 `ErrInvalidGuild`、`ErrInvalidMember`；物品标识空白或数量非正返回 `ErrInvalidItem`，被拒绝的存入不占用标签页容量。
2. 阶级限额按标签页登记，标签页序号越界或超过标签页上限返回 `ErrTabLimit`；成员只能操作本阶级已登记的标签页，越权返回 `ErrTabDenied`。
3. 未登记阶级的成员不能提取，返回 `ErrInvalidRank`；提取数量非正或超过单次上限返回 `ErrQtyLimit`。
4. 存入按物品所在标签页合并同类堆叠，目标标签页不存在时按序号创建，超过标签页容量返回 `ErrTabFull`；每次存入、提取、放行、驳回都追加一条带单调序号的审计。
5. 每日配额按账号与自然日累计，额度为该阶级所有可操作标签页配额之和；提取前先校验剩余额度，不足返回 `ErrQuotaExceeded`，失败请求不扣额度也不改物品。
6. 稀有物品提取需要二次确认：首次调用只生成待审批票据并返回未放行回执，物品与额度都不变；待审批条目有上限，超限返回 `ErrPendingLimit`。
7. 放行只能由官员执行，非官员返回 `ErrNotOfficer`；票据不存在返回 `ErrRequestNotFound`；放行成功后扣物品、扣当日额度并记审计。
8. 并发提取同一件物品只允许一个成功，失败方返回 `ErrItemUnavailable`，且不扣每日配额、不生成撤回记录。
9. 跨日重置按服务端时间：日期变化后已用额度清零，重置时刻为次日零点；昨日提交但未审批的请求按提交日配额结算，不占用新一天额度。
10. 官员放行后申请者已退会时，物品回到原标签页且不重复记审计；退会成员的待审批票据作废，驳回同样不扣额度。
11. 配额查询给出账号、日期、已用、上限、剩余与重置时刻；标签页查询按序号升序返回容量、已用与物品清单，待审批查询按提交时刻排序。
12. 审计按时间顺序返回最近若干条，数量非正时返回全部（受条数上限约束）；快照覆盖阶级、标签页、配额、待审批与审计，恢复整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与原子约束：同一公会仓库的提取、放行与配额扣减必须在同一临界区完成，配额检查、物品扣减与审计追加不可分离；快照恢复全成或全不成。容量约束覆盖标签页容量、待审批条目与审计条数，不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有用例应全部通过；不得修改用例、跳过或按固定输入写死结果。并发、跨日与恢复场景请自行构造核验，只做本地实现。
