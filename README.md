换季材质更新后角色披风的金属度整片发灰，法线在胸口出现一层台阶；打包工具把同一张遮罩塞进三个目标的通道，预算显示翻了三倍，最后一批贴图因为超预算整批被打回，已经上线的那一版反而被改坏。问题在贴图通道合并这一层，落点 `gsb/batch50-go-game-render2-04` 的 `texture_channel_packer.go`，类型名 `TextureChannelPacker`，包名 `task`。

关键签名：

```go
NewTextureChannelPacker(cfg PackerConfig) (*TextureChannelPacker, error)
Register(spec TargetSpec) error
AddSource(spec SourceSpec) error
AddOverride(targetID string, slot Channel, sourceID string) error
Plan(targetID string) (PackPlan, error)
Validate(targetID string) error
Commit(targetID string, expectedVersion int) (int, error)
Budget(targetID string) (ByteBudget, error)
Swizzle(targetID string) ([]SlotBinding, error)
Version(targetID string) (int, error)
Targets() []string
Sources() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

需要落实的行为：

1. 目标与来源登记都要先校验：标识空白返回 `ErrEmptyID`，同标识重复分别返回 `ErrDuplicateTarget`、`ErrDuplicateSource`，数量超过配置上限返回 `ErrTargetLimit`、`ErrSourceLimit`。
2. 目标格式决定可用槽位，RGBA8 与 RGBA4444 各有四个槽，RGB565 只有三个；把来源写进目标格式不存在的槽，校验时返回 `ErrSlotUnavailable`。
3. `Plan` 按来源优先级从高到低占位，同一槽位被高优先级占用后低优先级让位，让位次数累计到冲突数。
4. `AddOverride` 显式指定某个槽位取哪个来源，优先于默认排序；登记覆盖时只校验参数形态，来源是否存在留到校验阶段判。
5. `Validate` 检查计划里引用的来源是否登记，缺失返回 `ErrUnknownSource`；总字节数超过配置预算返回 `ErrOverBudget`，任一目标超预算则整批都不生效。
6. `Commit` 先比较期望版本号，不符返回 `ErrVersionConflict`，校验失败也原样返回错误；只有全部通过才整体生效，并把版本号加一后返回。
7. 已提交的计划不能就地改写，覆盖登记只在规划阶段影响布局，重新提交必须基于新版本号。
8. `Budget` 给出字节数、来源数、槽位数与冲突数，字节数按目标宽高与来源每像素字节数换算。
9. `Swizzle` 返回当前生效的槽位映射，按槽位顺序排列，未提交时为空。
10. RGB565 目标的绿色通道只有 6 位，来源 8 位通道的量化误差要单独核算，不能按 8 位直接算进预算。
11. 来源 alpha 在目标没有 alpha 通道、且该来源声明为不透明时可以直接丢弃，并且不计入冲突。
12. 同一个来源通道被多个目标引用时，读取预算只计一次，不按引用次数重复累加。

硬约束：规划与提交分离，`Commit` 要么整份生效要么完全不生效，失败时版本号与生效映射都保持原值；同一输入重复 `Plan` 得到逐槽位相同的布局，绑定按槽位顺序而不是映射遍历顺序生成。字节预算与目标数、来源数都是硬边界，超限只能报错，不允许截断通道。

验收时在本包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定标识写死结果；量化误差、透明通道丢弃与跨目标复用请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render2-04`，包名 `task`，实现文件 `texture_channel_packer.go`。在包目录执行：

```bash
go test ./...
```
