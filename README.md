采集记录封包上线当晚，提交侧收到序号重复的批次，回滚之后又出现整批记录消失；运营拿同一份记录重封时，批次的条数和序号都变了，下游按批次去重时把新数据当成旧数据丢掉。问题集中在模块 `gsb/batch50-go-data-crawl2-03` 的 `record_batch_sealer.go`，类型 `RecordBatchSealer`，包名 `task`，请把追加、封包、确认、回滚与恢复收成一条可追溯的提交链路。

关键签名：

```go
NewRecordBatchSealer(limits BatchLimits) *RecordBatchSealer
Append(id string, payload []byte) error
Seal() (SealedBatch, error)
Flush() ([]SealedBatch, error)
Pending() int
Ack(seq int64) error
Rollback(seq int64) error
SetLimits(limits BatchLimits) error
Tick() int64
Batch(seq int64) (SealedBatch, bool)
Stats() SealerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 记录标识为空白、载荷为空或零长度时 Append 返回 ErrInvalidRecord；同一待封记录重复标识返回 ErrDuplicateRecord，被拒绝的记录不得占用待封名额。
2. 单条记录占用字节按载荷长度加 32 字节固定开销计算；批次在条数或字节任意一顶到达上限时封包，装不下的记录留到下一批，顺序不打断。
3. 待封记录数超过 MaxPendingRecords 时 Append 返回 ErrPendingLimit，已入队的记录保持原样，不因拒收被挤出。
4. Seal 在没有待封记录时返回 ErrNothingToSeal；封出的批次序号从 1 起单调递增，回滚和重封都不回收序号。
5. 封包后的批次不可再追加，Batch 查询返回封包时的记录序列、字节数与封包时钟；未知序号返回 false。
6. Flush 把全部待封记录按上限连续封包，返回按序号升序的批次列表，结束后待封数为零。
7. Ack 未知序号返回 ErrUnknownBatch，重复确认返回 ErrAlreadyAcked；确认只影响目标批次，不改变其他批次状态。
8. 未确认批次可回滚：记录按原顺序回到待封队首，批次标记为已回滚，再次封包得到新序号且内容与原来一致。
9. SetLimits 的任一上限非正时返回 ErrInvalidLimits；调整后的上限只影响后续封包，不回退已封批次，也不丢弃待封记录。
10. 最长等待时间到达后由 Seal 触发封包；时限触发由外部 Tick 推进，同一 Tick 内多次调用 Seal 只产生一个批次。
11. 单条记录本身超过批次字节上限时独占一批并允许超限，报告里写明原因，不能把它截断或静默丢弃。
12. 回滚已确认批次只在确认窗口内允许，超出窗口返回 ErrRollbackWindowClosed；窗口内回滚同样不释放序号。

并发与原子：多个采集协程同时 Append、Seal、Ack 时，待封计数、封包取记录与序号分配必须在同一个临界区完成，不能出现同一条记录进入两个批次；快照覆盖待封记录、已封批次、确认标记、序号与时钟，只能看到完整旧态或完整新态，Restore 遇到损坏内容返回 ErrBadSnapshot 且不破坏当前批次表。

容量约束：批次条数、批次字节、待封记录数都按配置硬顶，超限返回错误而不是截断、覆盖或静默丢弃。

验收时在包目录执行 `go test ./...`，15 条用例全部通过；不得修改测试、跳过用例或按固定记录写死结果。并发与重启恢复请自行构造场景核验，只做本地实现。
