共享缓存切换到多租户模式后，客服系统先报了一个怪现象：财务租户做月末清退，清理跑完之后，另一个租户的商品详情缓存也一起没了，命中率掉到零；同一天，一个租户用 `user:1` 这个逻辑键读到了另一个租户刚写进去的会话数据；还有一次发布回滚把版本号更小的旧值写了回去，覆盖了更新过的配置，直到重启才被发现。落点是模块 `gsb/batch50-go-safety-other2-05` 的 `tenant_cache_isolation_guard.go`，包名 `task`，类型 `TenantCacheIsolationGuard`，需要把键命名空间、越界读取拒绝与租户清退收紧。

接口保持：

```go
NewTenantCacheIsolationGuard(limits CacheLimits) *TenantCacheIsolationGuard
PhysicalKey(tenant, key string) (string, error)
Put(tenant, key string, value []byte, version uint64) error
Get(tenant, key string) ([]byte, bool)
GetPhysical(tenant, physical string) ([]byte, bool, error)
Delete(tenant, key string) error
Evict(tenant string) error
TenantState(tenant string) string
Keys(tenant string) []string
Version(tenant, key string) (uint64, bool)
Len(tenant string) int
Bytes(tenant string) int
Stats() CacheStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的判断：

一、`PhysicalKey`、`Put`、`Get` 的前置校验：租户为空白返回 `ErrBlankTenant`，键为空白返回 `ErrBlankKey`；逻辑键里出现命名空间分隔符 `:` 返回 `ErrBadKey`；值长度超过 `MaxValueBytes` 返回 `ErrOversizeValue`。

二、物理键由租户与逻辑键一起决定，两个租户使用相同逻辑键必须得到不同的物理键；清退其中一个租户不得影响另一个租户的条目。

三、`GetPhysical` 校验物理键归属，跨租户返回 `ErrCrossTenant` 且不返回任何值；归属正确的按普通读取处理。

四、版本单调：新版本覆盖旧版本；版本号较小的写入返回 `ErrVersionRegressed` 且不改写已有条目；版本号相同时按写入序号裁决，序号大的生效，不得静默覆盖。

五、容量硬顶：单租户条目数超过 `MaxEntriesPerTenant` 返回 `ErrEntryLimit`，单租户总字节超过 `MaxBytesPerTenant` 返回 `ErrByteLimit`，租户数超过 `MaxTenants` 返回 `ErrTenantLimit`，被拒绝的写入不改变任何计数。

六、`Evict` 按租户前缀批量失效并阻止新写入，重复清退按幂等返回成功；清退后状态为 `evicted`，`Get` 一律未命中。

七、清退过程中已经开始的读请求按清退前的快照返回，不因条目被中途删除而变成未命中。

八、`Get` 返回值副本，调用方改动返回切片不影响内部状态；`Keys` 按字典序升序返回。

九、`Delete` 幂等，删除后 `Len` 与 `Bytes` 同步下降，未登记的键删除直接返回成功。

十、`Snapshot` 覆盖租户状态、条目、版本与写入序号；`Restore` 整份替换，坏数据返回 `ErrBadSnapshot` 且不破坏当前状态，恢复后版本号继续单调。

十一、`Stats` 给出租户数、条目数、字节数、命中次数、未命中次数与清退次数，计数只增不减。

硬约束：同一租户同一键的并发写必须串行裁决，任一时刻读方只能看到完整的旧值或完整的新值，旧版本不得覆盖新版本；条目数、字节数、租户数都是硬顶，超限直接拒绝而不是悄悄淘汰；快照要么全量旧状态、要么全量新状态，恢复期间对外仍只看到一份完整命名空间。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全过；不得修改测试、跳过用例或按固定标识写死结果；并发写与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

在模块目录执行：

```
go test ./... -count=1
```

模块路径 `gsb/batch50-go-safety-other2-05`，包名 `task`，实现文件 `tenant_cache_isolation_guard.go`，测试位于 `tests/test_tenant_cache_isolation_guard_test.go`。
