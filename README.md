开放世界场景从编辑器切到实机后，射线拾取开始出错：准星指着远处一块岩石，返回的却是身后二十米的岩壁；关卡编辑里删掉的三角形偶尔还出现在查询结果中，越障检测因此把角色卡在半空；同一场景在两台机器上构建出的节点顺序也对不上，联机复现时表现不一致。问题集中在场景 BVH 的构建与查询这一层，落点 `gsb/batch50-go-game-render-01` 的 `bvh_build_scheduler.go`，类型名 `BvhBuildScheduler`，包名 `task`。

关键签名：

```go
NewBvhBuildScheduler(cfg SchedulerConfig) *BvhBuildScheduler
AddTriangle(id string, v0, v1, v2 Vec3) error
UpdateTriangle(id string, v0, v1, v2 Vec3) error
SetLeafSize(n int) error
Build() (Stats, error)
QueryRay(origin, dir Vec3, maxT float64) []Hit
QueryBox(box AABB) []string
Invalidate(id string) error
Refit(ids []string) error
Stats() Stats
NodeOrder() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 标识空白、坐标含非有限值、同标识重复加入，都要在写入前拒绝，分别返回 `ErrBlankTriangleID`、`ErrInvalidGeometry`、`ErrDuplicateTriangle`；三角形总数受配置硬顶限制，超限返回 `ErrTriangleLimit`，已有集合不得改动。
2. 场景为空时 `Build` 返回 `ErrEmptyScene`，失败后节点数与统计保持为零；叶子上限只接受 1 到 64，越界返回 `ErrInvalidLeafSize`，合法值要体现在构建结果的容量字段上。
3. 构建成功的统计要如实给出三角形数、节点数、叶子数、最大深度、单叶最大三角形数与叶子容量，单叶三角形数不得超过设定上限。
4. `QueryRay` 只返回距离不超过 `maxT` 的命中，按距离升序排列，同距离按标识升序；`maxT` 非正时直接返回空。
5. `QueryBox` 返回与盒子相交的三角形标识，按字典序升序且不重复；盒子完全错开时返回空而不是错误。
6. `Invalidate` 把三角形标记为失效但不从结构中删除，之后的射线与盒子查询都不再返回它；同一标识重复失效按幂等处理，未知标识返回 `ErrUnknownTriangle`。
7. `UpdateTriangle` 只改几何不改标识，未知标识返回 `ErrUnknownTriangle`；改完要经 `Refit` 才让新位置生效，旧位置不能再命中。
8. `Refit` 接收标识列表，只更新这些三角形沿途的包围盒；未知标识返回 `ErrUnknownTriangle`，空列表按无操作成功返回。
9. 节点预算很紧时构建不得失败，而是提高叶子容量把三角形装进更少的叶子；结果的节点数不得超过预算，查询仍要能找到全部有效三角形。
10. 同一批三角形无论按什么顺序加入，节点顺序与查询结果必须一致，不允许依赖 map 的遍历顺序。
11. 加入、失效、重建与查询会被加载线程和渲染线程同时调用；并发加入时不能丢三角形，也不能出现半更新的统计。
12. `Snapshot` 覆盖三角形集合、失效标记、树形与节点顺序；`Restore` 整份替换，恢复后节点顺序与查询结果和快照时一致，损坏负载返回 `ErrBadSnapshot`，且不得破坏当前有效状态。

并发与容量约束：加入、失效、重建与查询共用同一份状态，容量判定与写入必须在一个临界区完成，不允许统计与集合对不上；三角形总数、叶子上限与节点预算是硬边界，超限只能报错或抬高叶子容量，不能静默截断。恢复约束：快照要么整体生效要么完全不生效，恢复期间读方不得看到只有一半三角形的树。

验收时在本包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发加入、预算收紧与快照恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render-01`，包名 `task`，实现文件 `bvh_build_scheduler.go`。在包目录执行：

```bash
go test ./...
```
