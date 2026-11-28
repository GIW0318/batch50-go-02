办公网段升级接入交换机后，网关的邻居表频繁抖动：打印机的地址一会儿指向旧链路地址，一会儿指向新地址，跨网段访问时断时续；安全同事确认有主机在短时间内反复发送免费通告抢占同一地址，隔离名单里的条目过了老化时间却自动恢复转发；静态登记的网关绑定也被动态通告覆盖，审计里查不到任何冲突记录。值班同事只能整表清空重建，结果把正常在线的主机一起踢下线。

落点是 gsb/batch50-go-safety-net2-05 的 neighbor_binding_guard.go，类型 NeighborBindingGuard，包名 task，测试经 gsb/batch50-go-safety-net2-05 导入。

关键签名：

```go
NewNeighborBindingGuard(cfg GuardConfig) *NeighborBindingGuard
SetNow(now time.Time)
AddStatic(ip netip.Addr, mac string, iface string) error
Learn(ip netip.Addr, mac, iface string) (State, error)
Lookup(ip netip.Addr) (Binding, bool)
Quarantine(ip netip.Addr) error
Release(ip netip.Addr) error
Probe(ip netip.Addr, reachable bool) error
Age(now time.Time) int
Stats() GuardStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. AddStatic 校验地址、链路地址与接口名，任一非法返回 ErrInvalidBinding；重复登记同一绑定按幂等刷新，不改变冲突计数。
2. 静态绑定压过动态学习；同一地址登记不同静态链路地址返回 ErrStaticConflict，保留原绑定。
3. 静态绑定被动态通告覆盖时保持静态并记一条冲突审计。
4. Learn 新地址进入可达态；同一链路地址重复通告只刷新时间，不增加迁移次数。
5. 同一地址被新链路地址抢占时，按迁移次数与时间窗判定；超过阈值进入隔离态并拒绝转发。
6. 同一链路地址在短窗口内迁回原地址时不计入迁移次数。
7. Lookup 返回绑定与是否命中，未知地址返回假，命中时给出链路地址、接口、状态与迁移次数。
8. Quarantine 显式隔离并计入隔离配额；Release 显式放行后进入待探测态，必须再探测成功才恢复转发。
9. 隔离态条目老化到期后不自动恢复，必须显式放行。
10. Age 按接口区分：可达态过期降为待探测，待探测再过期后删除并返回迁移数量；Probe 成功后回到可达态。
11. 每接口绑定数、每个链路地址可占地址数与隔离条目数都有上限，超限返回 ErrIfaceLimit、ErrMacLimit 或 ErrQuarantineLimit，且不覆盖既有绑定。
12. 快照覆盖绑定、状态、迁移次数、隔离标记与时间戳；Restore 整份替换，损坏载荷返回 ErrBadSnapshot 且保留原状态。

并发与原子约束：AddStatic、Learn、Lookup、Quarantine、Release、Probe、Age、Snapshot 与 Restore 在同一把锁下串行；迁移判定、隔离配额与绑定写入是一个临界区，同一地址的并发通告只能产生一次迁移记账，不得出现两条互相覆盖的记录。

容量与顺序约束：每接口绑定数、每个链路地址可占地址数与隔离条目数按配置硬顶；老化顺序固定为可达转待探测、待探测转删除，隔离条目只能显式放行。

验收：在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发、重启恢复与边界场景请自行构造核验，只做本地实现。
