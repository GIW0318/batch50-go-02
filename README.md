灰度发布当天，配置中心用 JSON 补丁批量修改租户开关：一条补丁里前几条已经写进文档，后面的 test 操作才发现期望值不对，可文档已经被改了一半；另一条补丁把数组下标写成 01，结果落到了错误的租户；还有运维把父节点 move 到自己的子节点里，服务端直接陷入自引用。请在模块 `gsb/batch50-go-app-server-04` 的 `json_patch_applier.go` 中完善 `JsonPatchApplier`，包名 `task`，把补丁解析、指针解析、原子应用与规模上限收成一套可复现的规则。

关键签名：

```go
NewJsonPatchApplier(l Limits) *JsonPatchApplier
Parse(doc []byte) (Document, error)
ParsePatch(raw []byte) ([]Op, error)
ParseOne(raw []byte) (Op, error)
Apply(doc Document, ops []Op) (Document, error)
ApplyOne(doc Document, op Op) (Document, error)
Resolve(doc Document, pointer string) (Value, error)
Validate(ops []Op) error
Diff(a, b Document) ([]Op, error)
SetLimits(l Limits) error
CountNodes(doc Document) (int, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 解析文档时遇到截断、尾随内容或非法编码返回 `ErrBadDocument`，不做部分解析，也不返回半份文档；同一份输入重复解析必须得到相同结果。
2. `ParsePatch` 要求顶层是数组、每条是对象且操作名属于 add、remove、replace、move、copy、test，路径必须以斜杠开头，否则返回 `ErrBadPatch`；`ParseOne` 对单条执行同样的校验。
3. `Resolve` 的指针以斜杠分段，`~1` 还原为斜杠、`~0` 还原为波浪号；空指针返回整份文档，每段先反转义再取值。
4. 数组下标只接受规范十进制，带前导零或负号返回 `ErrBadPointer`，`-` 只允许作为 add 的追加位置；成员不存在返回 `ErrPathNotFound`，下标越界返回 `ErrIndexOutOfRange`。
5. 整份补丁原子生效：任一条失败时前面已执行的修改全部丢弃，调用方拿到的文档与入参一致；test 不匹配返回 `ErrTestFailed`。
6. add 对不存在的成员是新增、对数组末尾是追加；add 到已存在成员按替换处理，不报冲突；replace 要求目标已存在，remove 缺失成员返回 `ErrPathNotFound`。
7. test 按结构相等比较，对象成员集合与数组元素顺序都要一致，数字按数值相等而不是字面量相同，1 与 1.0 视为相同。
8. move 先解析源再解析目标，源不存在返回 `ErrPathNotFound`；目标落在源子树内返回 `ErrBadMove`；数组内从高位移到低位时下标按删除前坐标解释，不做二次偏移。
9. copy 复制子树而不是引用，之后对副本的修改不得影响源，副本被删除也不影响源的节点计数；move 成功后源位置不再保留该子树。
10. `Validate` 在应用前拒绝未知操作、缺少 from 的 move 与不是斜杠开头的路径；`SetLimits` 拒绝负数上限并返回 `ErrBadLimit`。
11. 补丁条数、单条路径深度与文档节点数是硬顶，超限整份拒绝而不是截断执行；节点统计包含容器本身。
12. `Diff` 生成的补丁必须能把前者变成后者；`Snapshot` 保存上限配置，`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与容量约束：补丁应用必须基于不可变输入产出新文档，同一实例并发应用不得互相看到中间状态；条数、深度与节点数三项上限都是硬顶，超限补丁不能写进任何节点。

验收口径：在包目录执行 `go test ./...`，15 条测试应全部通过；不得修改测试、跳过用例或按固定路径写死结果。原子回滚与规模上限请自行构造场景核验，只做本地实现。