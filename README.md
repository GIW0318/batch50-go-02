大促前夜，镜像仓库把基础镜像换成新基线，节点上重启业务容器后出现一圈反常现象：新镜像里已经删除的旧配置文件在容器里仍然生效，某个日志目录明明在新镜像里清空了，旧版本的轮转文件又冒了出来；反过来，值班同事在容器里删掉的临时文件，重启之后原地复活，同一目录下别的文件也跟着一起消失。更麻烦的是同一条路径在两份镜像里一个是目录一个是文件，容器启动直接报错，运维只能整批回退。请在模块 `gsb/batch50-go-sys-virt-01` 的 `layer_union_resolver.go` 中完善 `LayerUnionResolver`，包名 `task`，测试经 `gsb/batch50-go-sys-virt-01` 导入，把只读下层与可写上层的合并视图、遮蔽标记与整体快照收成一套可解释的实现。

关键签名：

```go
NewLayerUnionResolver(limits Limits) *LayerUnionResolver
AddLayer(id string, entries []Entry) error
SetUpper(id string) error
Lookup(path string) (Entry, bool, error)
List(dir string) ([]Entry, error)
Whiteout(path string) error
SetOpaque(dir string) error
Create(path string, e Entry) error
Rename(oldPath, newPath string) error
Explain(path string) (Trace, error)
Layers() []LayerInfo
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddLayer` 拒绝空白层标识与重复标识；同一标识第二次加入返回 `ErrLayerExists`，既有层的内容与顺序不变。
2. 层数、单层条目数、路径深度都是硬上限，超限分别返回 `ErrLayerLimit`、`ErrEntryLimit`、`ErrPathTooDeep`，整层拒绝，不能先收下一部分。
3. 条目类型只认 `file` 与 `dir`，未知类型返回 `ErrInvalidKind`；路径必须是已清理的绝对路径，相对路径、含 `..` 或全空白一律返回 `ErrInvalidPath`。
4. `SetUpper` 只能指向已存在的层，不存在返回 `ErrLayerNotFound`；未设定可写上层时写入类操作返回 `ErrNoUpper`；`Layers` 按加入顺序报告标识、条目数与是否为上层。
5. `Lookup` 按层序取最上层同名条目，同一路径在多层出现时下层记录只作为被遮蔽记录存在；查询不存在的路径返回未命中且错误为空。
6. `List` 只列直接子项，合并各层可见条目并按路径升序稳定输出，与层加入先后无关；对文件调用返回 `ErrTypeConflict`，对不存在的目录返回 `ErrNotVisible`。
7. `Whiteout` 要求目标当前在合并视图中可见，否则返回 `ErrNotVisible`；标记写入后目标不再可见，重复遮蔽按幂等成功处理。
8. `SetOpaque` 只接受合并视图中的目录，标记后该目录下层的同名内容不再出现在合并视图里；对文件或不存在路径调用分别按类型冲突与不可见拒绝。
9. `Create` 把条目写入可写上层；父目录不存在或不是目录返回 `ErrNotVisible`，同路径种类不同返回 `ErrTypeConflict`，同种类覆盖后 `Lookup` 必须读到新的大小。
10. `Rename` 在可写层内改名，源不可见返回 `ErrNotVisible`；目标已存在时按覆盖处理并留下遮蔽标记，改名后目标路径的大小与种类保持不变。
11. `Explain` 给出目标是否可见、胜出层、种类、被遮蔽的下层列表以及是否带遮蔽或 opaque 标记；不存在路径返回不可见而不报错。
12. `Snapshot` 覆盖层清单、顺序、可写层、遮蔽与 opaque 标记，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前视图。

硬约束：

- 并发与原子性：`Lookup`、`List`、`Explain` 与 `AddLayer`、`Create`、`Whiteout`、`Rename` 会并发发生，读方只能看到完整的旧视图或完整的新视图；上限校验与写入必须在同一个临界区完成，超限不能留下半个层或半个条目。
- 快照与恢复：`Snapshot` 必须能描述当前全部标记，`Restore` 全成或全不成，坏数据不得污染既有层表。
- 容量上限：层数、单层条目数与路径深度都是硬顶，不能靠无限追加绕过。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定路径写死结果。并发合并与重启恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-sys-virt-01`，包名 `task`，实现文件 `layer_union_resolver.go`。在包目录执行：

```bash
go test ./...
```
