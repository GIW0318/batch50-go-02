角色换装后肩膀处裂开一道缝，战斗关卡导入的网格上同一位置反复出现亮边，蒙皮权重被错配到相邻顶点；美术把两套贴图并进一张图集，焊接后接缝处的纹理互相串色。问题落在导入网格的顶点合并环节，落点 `gsb/batch50-go-game-render2-03` 的 `mesh_vertex_welder.go`，类型名 `MeshVertexWelder`，包名 `task`。

关键签名：

```go
NewMeshVertexWelder(cfg WelderConfig) (*MeshVertexWelder, error)
Load(spec MeshSpec) error
SetEpsilon(position, normal, uv float64) error
Weld() (WeldStats, error)
Remap(index int) (int, error)
Compact() (int, error)
DropDegenerate() (int, error)
MaterialGroups() ([]MaterialGroup, error)
Stats() (WeldStats, error)
Vertices() ([]Vertex, error)
Faces() ([]Face, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

需要落实的行为：

1. 顶点数受配置上限硬顶，`Load` 超限返回 `ErrVertexLimit`；面引用了不存在的顶点返回 `ErrFaceIndex`，两次失败都不能改动已经装好的网格。
2. `SetEpsilon` 的位置、法线、UV 三个容差都不接受负值，返回 `ErrInvalidEpsilon`；容差只影响之后的比较，不回头改写已合并的顶点。
3. `Weld` 把位置按容差量化到桶内比较，法线、UV、顶点色在各自容差内算等价，四项都等价才允许合并成同一个顶点。
4. 位置在容差内但 UV 分属不同包装岛的顶点必须保持分离，不能因为位置撞桶就把两个岛并到一起。
5. 量化桶跨越负坐标边界时不得把相邻格错误合并，边界两侧的顶点各归各桶。
6. `Remap` 给出输入顶点对应的存活编号，同一组的顶点映射到同一编号，越界返回 `ErrIndexOutOfRange`。
7. 重复 `Weld` 幂等，第二次合并数为零，顶点数与面数都不再变化。
8. `Compact` 回收没有被任何面引用的顶点并密排编号，面索引随之改写，返回留下的顶点数。
9. `DropDegenerate` 按原面顺序剔除退化面并返回剔除条数，剔除后剩下的面仍按原次序排列。
10. 剔除退化面后材质分组编号重排，但每组内部的相对顺序保持不变。
11. 需要使用的量化桶数超过配置上限时，`Weld` 返回 `ErrBucketLimit` 且不修改原网格；`Stats` 给出输入顶点数、输出顶点数、合并数、面数与分组数。
12. 快照覆盖当前网格、焊接结果与重映射关系，`Restore` 整份替换，恢复后 `Remap` 与 `Vertices` 和快照时一致；负载损坏返回 `ErrBadSnapshot`，且不能破坏当前可用网格。

硬约束：顶点数与量化桶数都是硬边界，超限只能报错并保持原网格，不允许静默截断或丢弃顶点；焊接是幂等的，同一网格重复焊接得到同一份顶点表与面表，索引重映射稳定，不依赖映射遍历顺序。快照与恢复要么整体生效要么完全不生效，恢复期间读方不得看到只换了一半索引的网格。

验收时在本包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定顶点编号写死结果；负坐标接缝、跨包装岛与重复焊接请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render2-03`，包名 `task`，实现文件 `mesh_vertex_welder.go`。在包目录执行：

```bash
go test ./...
```
