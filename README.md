上周把服务单元加固模板推广到三个集群，回滚时发现同一份模板在不同节点编译出的画像不一致：有的单元把只读路径放成了可写，有的单元因为一条不认识的指令整份编译失败导致服务起不来，还有的单元同时声明只读和可写，最终以可写生效。审计要求合并模板时只能收紧不能放宽，并且每个最终取值都能追溯来源。请在模块 `gsb/batch50-go-safety-sys-05` 的 `unit_sandbox_compiler.go` 中完善 `UnitSandboxCompiler`，包名 `task`，测试经 `gsb/batch50-go-safety-sys-05` 导入。

关键签名：

```go
NewUnitSandboxCompiler(cfg CompilerConfig) *UnitSandboxCompiler
LoadUnit(name string, directives []Directive) error
Merge(overrides []Directive) error
Compile(name string) (Profile, error)
Explain(name, directive string) (Origin, error)
SetBaseline(profile Profile) error
Diff(name string, other Profile) ([]Change, error)
Warnings(name string) []Warning
Units() []string
Drop(name string) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `LoadUnit` 要求单元名非空，空名返回 `ErrBadUnitName`；同名单元重复载入返回 `ErrDuplicateUnit`，单元总数受 `MaxUnits` 硬顶限制。
2. 单条指令的键不能为空，出现空键返回 `ErrBadDirective`；单单元指令数超过 `MaxDirectives` 或路径数超过 `MaxPaths` 时整份拒绝，不能截断。
3. `Merge` 只作用于最近一次载入的单元，没有载入任何单元时返回 `ErrNoUnit`；合并后的指令按出现顺序参与编译。
4. 同名指令按后出现者覆盖，但只允许收紧：可写改只读、关闭特权、追加只读路径这类覆盖生效；放宽请求被拒绝时保留基线值，但同一单元的其它收紧项仍要生效。
5. 无法识别的指令名只降级为告警，不得让整份画像编译失败，告警要记录指令名与原因。
6. 路径类指令要归一化并去重，重复项只保留一份；同一路径同时出现在只读与可写时以只读为准。
7. `Compile` 对未载入的单元返回 `ErrUnknownUnit`，成功时给出单元名、设置表、只读路径与可写路径；设置表的键按字典序稳定。
8. `Explain` 返回某个最终生效指令的来源单元与规范化取值，指令不存在时返回 `ErrNoDirective`。
9. `SetBaseline` 只接受名称非空的画像，空名或空设置表返回 `ErrBadProfile`；基线只参与比较，不写回任何单元。
10. `Diff` 以编译后的画像为 `From`、传入画像为 `To` 逐键比较，产出 `Change` 列表并按键名升序；取值一致的键不进入结果。
11. `Drop` 移除指定单元，未知单元返回 `ErrUnknownUnit`，其余单元与基线不受影响；`Units` 返回有序单元名。
12. `Snapshot` 覆盖单元、指令、告警与基线；`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

并发与原子约束：`Merge`、`Compile` 与 `Snapshot` 会并发发生，`Compile` 只能看到整份合并前或整份合并后的指令集，不能读到写了一半的单元；同一单元的写入与上限检查在同一个临界区完成。合并只允许收紧的方向不能再被后续覆盖翻转，冲突裁决结果要稳定可复现。容量约束覆盖单元数、单单元指令数与路径数，超限拒绝而不是丢弃尾部。快照恢复必须全成或全不成。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定指令写死结果。并发合并、放宽拒绝与重启恢复请自行构造场景核验，只做本地实现。
