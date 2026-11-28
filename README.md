HDR 片源接入后，UI 叠层的白点发灰，同一段夜景在 SDR 与 HDR 两条输出链上亮部差出两档；美术在线性空间调好的渐变，经一次色域转换后中间调整体偏移，预乘 alpha 的粒子边缘还多出一圈暗边；切换白点后同一张贴图在编辑器和真机上颜色对不上。问题落在颜色空间的传递函数与色域换算上，落点 `gsb/batch50-go-game-render-05` 的 `color_space_converter.go`，类型名 `ColorSpaceConverter`，包名 `task`。

关键签名：

```go
NewColorSpaceConverter(cfg ConverterConfig) *ColorSpaceConverter
SetTransfer(name string) error
Transfer() string
Decode(v [3]float64) ([3]float64, error)
Encode(v [3]float64) ([3]float64, error)
SetGamut(from, to string) error
Gamut() (string, string)
Convert(v [3]float64) ([3]float64, error)
Premultiply(rgba [4]float64) [4]float64
Unpremultiply(rgba [4]float64) [4]float64
SetWhitePoint(name string) error
WhitePoint() string
CacheSize() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 传递函数只认 srgb、linear、pq 与 hlg，其他名字返回 `ErrUnknownTransfer` 并保留原设置；`Transfer` 返回当前名字，初始为 srgb。
2. 色域只认 srgb、rec2020 与 p3，未知名字返回 `ErrUnknownGamut` 并保留原设置；`Gamut` 返回当前的一对名字。
3. 通道出现 NaN 或无穷时，`Decode`、`Encode` 与 `Convert` 都要返回 `ErrNonFinite`，不能把脏值写进结果。
4. 解码把编码值换到线性空间，编码是解码的逆运算，三个分量各自独立计算、互不影响；sRGB 中段 0.5 解码到 0.2140 附近，往返误差不超过 1e-9；sRGB 低亮度段用线性斜率而不是纯幂函数。
5. PQ 与 HLG 按各自的传递曲线解码与编码，往返都要回到原值；超过一的编码值按扩展范围保留，不做截断。
6. `Convert` 的顺序固定为：先解码到线性、再乘色域矩阵、最后编码到目标空间；色域矩阵只作用于线性值，编码放在矩阵之后，顺序颠倒会产生可检测的偏差。
7. 同源同目标色域时矩阵为单位阵，`Convert` 等价于解码后再编码，数值原样回到输入。
8. 预乘把 RGB 乘 alpha，反预乘把 RGB 除以 alpha，两者互逆，alpha 本身在两种运算里都不被改写；alpha 超出零到一按边界钳制。
9. alpha 为零时反预乘按零向量处理，不得出现除零或 NaN。
10. 白点只认 d65 与 d50，未知名字返回 `ErrUnknownWhitePoint`；切换白点后对线性值做色适应，再编码回目标空间。
11. 转换表缓存按配置上限记账，超出后淘汰最旧条目，`CacheSize` 不得超过上限，也不得把不同传递函数的结果混在一起。
12. `Snapshot` 覆盖传递函数、色域、白点与缓存上限；`Restore` 后转换结果与快照时一致，损坏负载返回 `ErrBadSnapshot`，且不得破坏当前状态。

并发、容量与恢复约束：多条渲染线程会同时转换，缓存读写不得返回半份结果，也不得因为淘汰把正在使用的结果抹掉；传递函数与色域一旦切换，后续调用只能看到新配置，不能混用旧矩阵；缓存条数是硬顶，快照整体替换，失败不留半份状态。

验收时在本包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定通道值写死结果。低亮度段、零 alpha、矩阵顺序、缓存淘汰与快照恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render-05`，包名 `task`，实现文件 `color_space_converter.go`。在包目录执行：

```bash
go test ./...
```
