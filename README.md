角色换装上线后，远处角色的描边颜色整体偏暗，法线也被压成同一个方向；美术在编辑器里调好的材质常量，到真机上差了一截，同一份缓冲在顶点阶段和片元阶段取到的值还不一样；改了一版常量布局之后，旧字段的残留字节被当成新字段读出来。问题落在常量缓冲的打包与布局上，落点 `gsb/batch50-go-game-render-02` 的 `uniform_buffer_packer.go`，类型名 `UniformBufferPacker`，包名 `task`。

关键签名：

```go
NewUniformBufferPacker(cfg PackerConfig) *UniformBufferPacker
Declare(name, typ string, count int) error
OffsetOf(name string) (int, error)
Size() int
Pack(values map[string]any) ([]byte, error)
SetStage(stage string) error
Stage() string
BindGroup(group int) error
Group() int
Reset() error
Members() []Member
MissingMembers() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 成员名空白、类型未知、数组长度不在 1 到 64 之间，声明都要在写入前拒绝，分别返回 `ErrBlankMemberName`、`ErrUnknownType`、`ErrInvalidCount`，已成功的布局不能被动到。
2. 同一阶段重复声明同名同形状返回 `ErrDuplicateMember`；同名但类型或长度不同返回 `ErrStageConflict`，原声明保持；同名同形状允许在顶点与片元阶段共享。
3. 着色阶段只接受 vertex、fragment 与 compute，其他名字返回 `ErrInvalidStage`；初始阶段为 vertex，切换后 `Stage` 如实返回。
4. 标量与向量按 std140 对齐：float、int 四字节对齐，vec2 八字节，vec4 与矩阵十六字节；`OffsetOf` 返回绝对偏移，未声明成员返回 `ErrUnknownMember`。
5. `Size` 返回按十六字节向上取整的总长度，无成员时为 0；声明总长度超过配置上限返回 `ErrBufferFull`，并保持原布局不变，被拒绝后 `Size` 与既有偏移仍是上一次成功的结果。
6. `Pack` 用小端编码，float、int、vec2、vec4、mat4 与 float 数组都要写到正确偏移，返回长度等于 `Size`。
7. 值类型不符、数组长度不足、传入未声明的名字都要拒绝，分别返回 `ErrTypeMismatch` 与 `ErrUnknownMember`，且不得部分写入。
8. 矩阵按列存储，mat4 占六十四字节，mat3 按三列各补一个零分量、共四十八字节；vec3 数组每个元素占十六字节，末元素之后的填充不计入下一个成员的偏移。
9. `Pack` 遇到未提供的成员按零填充，并通过 `MissingMembers` 标记未设置，不得沿用上一帧的旧字节。
10. `BindGroup` 拒绝负数，`Group` 返回当前组号；`Reset` 清空全部声明与未设置标记，阶段回到 vertex，组号回到 0。
11. `Snapshot` 覆盖成员表、阶段、组号与布局；`Restore` 后偏移、长度与打包结果和快照时一致，损坏负载返回 `ErrBadSnapshot`，且不得破坏当前有效状态。

并发与容量约束：`Pack` 会被渲染线程的多条提交路径同时调用，声明与打包之间不得读到半份成员表，同一份输入必须得到逐字节一致的结果；总长度上限是硬顶，超限声明整体拒绝，不能截断后继续。恢复约束：快照整体替换，失败不留半份状态。

验收时在本包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定值写死结果。并发打包与快照恢复请自行构造场景核验，只做本地实现。

## 运行

模块路径 `gsb/batch50-go-game-render-02`，包名 `task`，实现文件 `uniform_buffer_packer.go`。在包目录执行：

```bash
go test ./...
```
