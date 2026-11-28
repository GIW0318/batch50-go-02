周五下午，容器平台把一批用户命名空间迁到新节点后，两个租户的进程同时报出无法设置属主：宿主侧给甲分配的从属区间被乙的映射覆盖了一截；另一个命名空间第一次写映射成功，运维想补一段时整份映射被锁死；还有一台机器上释放过的命名空间被重新建起，旧进程仍能按老映射解析出宿主账号。请在模块 `gsb/batch50-go-safety-sys2-02` 的 `uidmap_range_allocator.go` 中完善 `UidmapRangeAllocator`（包名 `task`，测试经 `gsb/batch50-go-safety-sys2-02` 导入实现），把从属区间分配、映射写入与释放回收收成一套可恢复的账本。

关键签名：

```go
NewUidmapRangeAllocator(limits Limits) *UidmapRangeAllocator
CreateNamespace(ns, owner string) error
Reserve(owner string, length int) (Range, error)
Release(ns string) int
MapUID(ns string, host, inner Range) error
MapGID(ns string, host, inner Range, setgroups bool) error
Freeze(ns string) error
Resolve(ns string, inner uint32) (uint32, bool)
Usage(owner string) Usage
Namespace(ns string) (NamespaceInfo, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 属主为空白、请求长度非正必须在分配前拒绝，不得占用配额，也不得在账面留下空洞。
2. 宿主从属区间从 100000 起按首次适配分配，长度按请求值保留；已分配区间之间不允许重叠，紧贴已占用区间边界的空闲段仍算合法候选。
3. 单属主累计从属区间不得超过 `MaxTotalPerOwner`；超限请求不得改写已有分配，也不得挤占其他属主的空间。
4. 命名空间标识为空白、重复创建或超过 `MaxNamespaces` 必须分别拒绝；创建后要记录属主、初始状态与空的映射表。
5. `MapUID` 与 `MapGID` 只接受该命名空间属主已预留的宿主区间；宿主区间未预留或越界返回未预留错误，内层区间长度为零或与宿主长度不一致返回区间错误。
6. 映射段一经写入即固定，不能修改或删除；同一段重复写入按已冻结拒绝。`Freeze` 之后的命名空间拒绝一切后续映射写入。
7. 内层区间之间不得重叠，仅端点相等不算重叠；重叠请求必须整段拒绝，不能截断成可用部分。
8. 单个命名空间的映射段数受 `MaxSegmentsPerNS` 限制，UID 段与 GID 段分别计数；组映射写入时禁用组列表要记录在命名空间上，并且此后该命名空间的组写入一律拒绝。
9. `Resolve` 按内层标识返回宿主标识，未命中的内层标识返回未找到；`Usage` 汇总某属主的预留总量、映射段数与存活命名空间数，未知属主返回全零。
10. `Release` 按命名空间整体回收并返回回收的映射段数，重复释放按幂等处理返回零；释放后其宿主区间可以重新分配，但旧命名空间的映射不得再解析出任何宿主标识。
11. `Snapshot` 必须覆盖预留区间、命名空间、映射段、冻结状态与禁用组标志；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前有效状态。

并发与容量约束：同一属主的预留、配额判定与区间落位必须在一个临界区内完成，不能先检查后分配；映射写入与段数计数同样不可分割；快照恢复必须全成或全不成，容量上限不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定区间写死结果。并发预留与重启恢复请自行构造场景核验，只做本地实现。
