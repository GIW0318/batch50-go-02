订单中心切到事务发件箱后，履约对账在凌晨发现两类事故：同一笔出库被下游消费了两次，另一批记录却一条都没发出去。排查发现中继进程按批取数时把已确认的记录又取了一遍；确认消息乱序到达时水位停在缺口前面不动，后面的确认全部白做；重启后游标又从零开始，历史记录被重新发布，下游的去重表直接被打爆。落点是模块 `gsb/batch50-go-app-server2-04` 的 `outbox_relay_ledger.go`，类型 `OutboxRelayLedger`，包名 `task`，测试经 `gsb/batch50-go-app-server2-04` 导入；要把聚合内序号、全局位置、中继批次与确认水位收成一本服务端台账。

关键签名：

```go
NewOutboxRelayLedger(limits OutboxLimits) *OutboxRelayLedger
Append(aggregate string, payload []byte, now time.Time) (OutboxRecord, error)
Relay(max int) ([]OutboxRecord, error)
Ack(aggregate string, seq int64) error
Pending(aggregate string) int
NextSeq(aggregate string) int64
Watermark() int64
AckedThrough(aggregate string) int64
Records() []OutboxRecord
Cleanup(through int64) (int, error)
Stats() RelayStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Append` 对空白聚合与空载荷分别返回 `ErrBlankAggregate` 与 `ErrEmptyPayload`；成功时聚合内 `Seq` 从 1 严格递增，`Position` 全局递增，`CreatedAt` 取传入时刻，`Stats` 汇总保留条数、未确认条数、水位与载荷字节总量。
2. 同一聚合的并发 `Append` 序号必须唯一且不跳号，`NextSeq` 返回下一个可用序号。
3. 保留记录条数超过 `MaxRecords` 返回 `ErrRecordLimit`，被拒记录不得写入。
4. 载荷字节总量超过 `MaxBytes` 返回 `ErrBytesLimit`，被拒记录不得占用字节额度。
5. 单聚合积压超过 `MaxPendingPerAggregate` 返回 `ErrBacklogLimit`，其他聚合的写入不受影响。
6. `Relay` 按全局 `Position` 升序返回未确认记录，最多 `max` 条；`max` 小于等于 0 报 `ErrInvalidLimit`；已确认记录不得再次出现。
7. `Ack` 对未知聚合或未知序号返回 `ErrUnknownRecord`；重复确认同一条记录按幂等成功处理，不得推进水位。
8. 水位只推进连续前缀，缺口之后的确认暂存而不生效，`Watermark` 停在缺口前，`AckedThrough` 也只反映该聚合已连续确认到的序号。
9. 某个聚合的中间序号长期未确认时，后续聚合仍可继续中继，不能被单个聚合的缺口整体阻塞。
10. `Cleanup` 只删除已确认且不高于水位的记录并返回删除数量；记录清理与重放游标重叠时以水位为准，不得重新发布已确认记录。
11. 快照要覆盖记录、每聚合序号与水位，恢复后 `Append` 继续递增而不重号；损坏快照返回 `ErrBadSnapshot` 且不破坏当前台账。
12. 同一聚合的记录必须按 `Seq` 升序投递；重复中继只能产生一次有效确认，至少一次投递不能变成重复入账。

硬约束有三类：一是并发与原子性，序号分配、位置递增、确认写入与水位推进必须在同一个临界区完成，并发 `Relay` 与 `Ack` 下不能出现重号、漏确认或水位回退；二是容量上限，记录条数、载荷字节与单聚合积压都按配置硬顶，超限返回错误而不是静默丢弃或覆盖；三是快照恢复，水位、每聚合序号与记录内容要整份写盘并原样重建，恢复后既不能重发已确认记录，也不能丢掉未确认记录。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发中继、乱序确认与重启续传请自行构造场景核验，只做本地实现，交付源码与运行结果。
