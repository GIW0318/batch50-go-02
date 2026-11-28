冬季雪地地图上，远处雪坡每隔十几米出现一条硬直边，雪块拼接处露白缝；换成分块烘焙后接缝位置跟着分块原点移动，同一块瓦片重烘一次颜色就变了，美术怀疑随机种子没有对齐。落点在 `gsb/batch50-go-game-render2-05` 的 `tileable_noise_baker.go`，类型名 `TileableNoiseBaker`，包名 `task`。

关键签名：

```go
NewTileableNoiseBaker(params NoiseParams) (*TileableNoiseBaker, error)
SetSeed(seed uint64) error
SetFrequency(f float64) error
AddOctave(spec OctaveSpec) error
Octaves() []OctaveSpec
Bake() (Tile, error)
BakeRect(x, y, w, h int) (Tile, error)
Sample(x, y int) (uint8, error)
Border() ([]uint8, error)
Budget() (BakeBudget, error)
Params() (NoiseParams, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

需要落实的行为：

1. 构造参数先校验：宽或高非正返回 `ErrInvalidSize`，倍频数为负返回 `ErrInvalidOctaves`，采样预算非正返回 `ErrInvalidBudget`，校验失败不返回可用对象。
2. `SetFrequency` 只接受正数，返回 `ErrInvalidFrequency`；`AddOctave` 的频率与振幅都必须为正，振幅不合法返回 `ErrInvalidAmplitude`。
3. 倍频层数受配置里的上限硬顶，超限返回 `ErrOctaveLimit`，已登记的层一律不动。
4. 格点值只由种子与整数坐标决定，同一参数重复 `Bake` 得到逐字节相同的瓦片，换种子后整片像素必须变化。
5. 采样坐标按瓦片宽高取模，左右与上下环绕后接缝两侧连续；瓦片宽高不是二的幂时，同样按模环绕保持无缝。
6. 多倍频按频率从高到低叠加，各层振幅按配置的衰减系数递减，层序不依赖映射遍历顺序。
7. 总采样次数受预算硬顶，超限时截断最低频的那几层，保留哪几层由频率降序决定；`Budget` 给出上限、实际采样数与截断层数。
8. `BakeRect` 只烘一块区域，结果与整图烘焙的对应区域逐像素相同，分块烘完再拼接与一次整图烘焙一致。
9. `Sample` 读取已烘焙瓦片的像素，未烘焙时返回 `ErrNotBaked`；负坐标格点与正坐标走同一套环绕规则，不得另开一套哈希。
10. `Border` 返回一像素宽的环形边缘供图集扩边使用，长度按宽高算出为两倍宽加两倍高减四，环首元素等于瓦片左上角像素。
11. `Snapshot` 覆盖种子、尺寸、频率、倍频层、持久度与采样预算，`Restore` 整份替换，恢复后 `Params` 与 `Octaves` 和快照时一致；负载损坏返回 `ErrBadSnapshot`，且不能破坏当前可用参数。

硬约束：采样预算与倍频层数都是硬边界，超限只允许截断最低频层并如实记账，不允许悄悄突破预算；烘焙必须确定性，同一参数在任意调用顺序下都得到逐字节相同的瓦片，不依赖全局可变状态。快照与恢复要么整体生效要么完全不生效，恢复期间读方不得看到只换了一半的参数集。

验收时在本包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定像素写死结果；非二的幂尺寸、负坐标与预算截断请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render2-05`，包名 `task`，实现文件 `tileable_noise_baker.go`。在包目录执行：

```bash
go test ./...
```
