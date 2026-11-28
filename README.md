新版接入网关切到 HTTP/3 后，运营侧收到两类互相矛盾的工单：一部分请求的 content-type 被换成了上一次连接里的旧值，另一部分请求直接断开；抓包与审计记录显示动态表在容量协商之后仍有旧条目残留，被逐出的条目依然被在途头部块引用，阻塞流数量涨过对端声明的上限也没有及时断开连接。更麻烦的是同一段确认被重复投递时引用计数被多释放，后续正常插入全部失败，只能整个会话重连。

落点是 gsb/batch50-go-safety-net2-02 的 qpack_table_arbiter.go，类型 QpackTableArbiter，包名 task，测试经 gsb/batch50-go-safety-net2-02 导入。

关键签名：

```go
NewQpackTableArbiter(cfg ArbiterConfig) *QpackTableArbiter
SetCapacity(peer int) error
Insert(name, value string) (Ref, error)
Lookup(ref Ref) (string, error)
Resolve(ref Ref) (Entry, error)
BeginBlock(stream int) error
EndBlock(stream int) error
AckSection(stream int) error
Blocked(stream int) bool
Capacity() int
Len() int
Stats() TableStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 初始容量取配置值，条目从空表开始；初始容量为负数时，第一次容量更新或插入返回 ErrInvalidCapacity。
2. 容量更新只允许出现在头部块开头：BeginBlock 之后、该块尚未插入条目时接受，块外或块内已有条目后调用返回 ErrCapacityNotAtBlockStart。
3. 同一头部块里先扩容再缩容时只按最后一次容量生效，中间插入的条目不残留，也不出现在快照里。
4. Insert 按名称长度、值长度加 32 字节固定开销计费；单条超过当前容量返回 ErrEntryTooLarge，表内容与统计都不变。
5. 超出字节容量时从最老条目开始逐出，直到装得下为止；被逐出的条目不得再被新块引用。
6. 查询被逐出条目返回 ErrEntryEvicted，查询从未存在的引用返回 ErrRefNotFound，两种错误不得混用。
7. 被逐出条目仍被在途块引用时判解码错误，不回退到静态表。
8. BeginBlock 对同一流重复调用返回 ErrBlockOpen，流号为负返回 ErrInvalidStream；没有开场就 EndBlock 返回 ErrNoOpenBlock。
9. 段未确认前该流计为阻塞，Blocked 返回真；阻塞流数量超过对端声明上限时 BeginBlock 返回 ErrBlockedStreamLimit，按连接级错误处理。
10. 每收到一次段确认才释放在途引用；重复的段确认不重复释放引用计数。
11. 每连接动态表条目数按配置硬顶，达到上限后继续插入返回 ErrEntryLimit，不靠逐出绕过。
12. 快照覆盖容量、条目、在途引用与阻塞流集合；Restore 整份替换，损坏载荷返回 ErrBadSnapshot 且保留原状态。

并发与原子约束：SetCapacity、Insert、Lookup、BeginBlock、EndBlock、AckSection、Snapshot 与 Restore 在同一把锁下串行；容量检查、逐出与记账是一个临界区，并发插入不得超卖字节容量，也不得丢失条目或引用计数。

容量与顺序约束：字节容量、条目数与阻塞流数按配置硬顶；逐出顺序固定为最老优先，重复的段确认按幂等忽略，阻塞流释放后才允许新流进入。

验收：在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发、重启恢复与边界场景请自行构造核验，只做本地实现。
