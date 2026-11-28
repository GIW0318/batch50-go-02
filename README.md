打包机切到块压缩格式后，部分 UI 图集在真机上出现斜向条纹，小尺寸 mip 的尾部还会读到上一张图的残留；显存预核算与实际占用对不上，数组层的第二层偶尔覆盖到第一层的末尾；换用非 2 的幂尺寸的贴图后，最后一级 mip 干脆没有生成，采样直接落到最粗一级。问题落在块压缩纹理的子资源布局与显存核算上，落点 `gsb/batch50-go-game-render-03` 的 `block_texture_layout.go`，类型名 `BlockTextureLayout`，包名 `task`。

关键签名：

```go
NewBlockTextureLayout(cfg LayoutConfig) *BlockTextureLayout
SetFormat(format string) error
SetDimensions(w, h, depth int) error
SetMaxMips(n int) error
SetBudget(b int64) error
Format() string
FormatInfo() (Format, error)
Dimensions() (int, int, int)
MipCount() int
LayerCount() int
Subresource(mip, layer int) (Layout, error)
Offset(mip, layer int) (int64, error)
RowPitch(mip int) (int, error)
TotalSize() (int64, error)
Validate() error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 格式只认 bc1、bc3、bc7 与 astc4x4x4，其他名字返回 `ErrUnknownFormat`；`Format` 与 `FormatInfo` 给出块尺寸与每块字节数。
2. 宽、高、层数都必须为正，任一非正返回 `ErrInvalidDimensions`；单维超过 16384 返回 `ErrDimensionsTooLarge`，设置失败时不得改写已有尺寸与已算出的布局。
3. `MipCount` 按最长边逐级减半直到一，非 2 的幂尺寸向下取整，最后一级为一而不是零。
4. `SetMaxMips` 只接受正数，越小越先截断；链长不超过自然层数，也不会因为上限变大而补层。
5. `Subresource` 与 `Offset` 的 mip 必须在 0 到层数减一之间，层号必须小于 `LayerCount`，越界返回 `ErrSubresourceRange`。
6. 行距按块行字节数向上对齐到 256 字节且不小于一个块行，块行不足一行按一行计算；`RowPitch` 对越界 mip 返回 `ErrSubresourceRange`。
7. 每个 mip 的块网格由尺寸与块大小向上取整得到；三维格式的深度同样按块深度对齐，slice pitch 与行距一起参与偏移计算，块网格不得出现零块。
8. 偏移按 mip 递增、同 mip 内按层递增，mip 0 层 0 的偏移为零，任何子资源不得与前一个重叠。
9. 有效像素只由尺寸决定，mip 尾部的对齐填充不产生像素，但必须计入总大小与预算。
10. `TotalSize` 汇总全部 mip 与层，未配置格式或尺寸时返回 `ErrNotConfigured` 而不是零。
11. `Validate` 在缺配置时返回 `ErrNotConfigured`，超预算返回 `ErrOverBudget`；`SetBudget` 只接受正数，其他返回 `ErrInvalidBudget`。
12. `Snapshot` 覆盖格式、尺寸、层数、mip 上限与预算；`Restore` 后各 mip 的行距、偏移与总大小和快照时一致，恢复不改变已经算出的块网格，损坏负载返回 `ErrBadSnapshot`，且不得破坏当前状态。

并发、容量与恢复约束：布局会被资源线程与渲染线程同时读取，读方不得看到只更新了一半的格式或尺寸，也不能出现新旧尺寸混用的偏移；尺寸上限、mip 上限与字节预算都是硬顶，超限只能报错，不能截断后继续；快照整体替换，失败不留半份状态。

验收时在本包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定尺寸写死结果。非 2 的幂尺寸、三维深度、预算核算与并发读取请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render-03`，包名 `task`，实现文件 `block_texture_layout.go`。在包目录执行：

```bash
go test ./...
```
