月末清理测试集群时，运维把一批团队命名空间标记为删除，其中三个卡在终止中整整一天：控制台显示还有终结器，清单里却一个都看不到；另一个父命名空间在子命名空间仍在的情况下先消失了，留下的子对象再没有人回收。值班同学改用强制清理收尾，结果跳过等待直接删掉了父级，子对象变成孤儿；重试时又在删除标记之后补挂终结器，接口返回成功但状态没有任何变化。请在模块 `gsb/batch50-go-infra-cloud2-04` 的 `namespace_finalizer_queue.go` 中完善 `NamespaceFinalizerQueue`（包名 `task`，测试经 `gsb/batch50-go-infra-cloud2-04` 导入），把删除标记、终结器队列与级联清空收成一套可核对的实现。

关键签名：

```go
NewNamespaceFinalizerQueue(limits QueueLimits) *NamespaceFinalizerQueue
Register(name string) error
MarkDeleted(name string) (bool, error)
AddFinalizer(name, finalizer string) error
RemoveFinalizer(name, finalizer string) error
AttachChild(parent, child string) error
Pending() []string
BlockReason(name string) (string, error)
Drain(name string) (int, error)
Force(name string) (int, error)
Status(name string) (NamespaceState, error)
Children(name string) ([]string, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Register` 拒绝空白名与重名，分别返回 `ErrBlankName` 与 `ErrDuplicateName`；命名空间数超过 `MaxNamespaces` 返回 `ErrNamespaceLimit`，被拒绝的登记不得占用名额。
2. `MarkDeleted` 首次调用返回真并把阶段推进到 `Terminating`，重复调用返回假且不改变阶段；命名空间未登记返回 `ErrNamespaceNotFound`，重复删除必须幂等。
3. 对象只有在所有终结器移除且子对象清空之后才真正删除，`Status` 的阶段在 `Active`、`Terminating`、`Gone` 之间单向推进。
4. `AddFinalizer` 只能加在已登记且尚未标记删除的命名空间上，重名终结器返回 `ErrDuplicateName`，单命名空间终结器数超过 `MaxFinalizers` 返回 `ErrFinalizerLimit`。
5. 删除标记之后新增终结器要拒绝并返回 `ErrNamespaceGone`，拒绝本身不改变阶段与清单，也不得静默接受。
6. `RemoveFinalizer` 移除指定终结器，终结器不存在返回 `ErrUnknownFinalizer`；移除最后一个终结器且没有子对象时阶段转为 `Gone`。
7. `AttachChild` 要求父子都已登记，把命名空间挂成自己的子对象返回 `ErrSelfChild`，子对象数超过 `MaxChildren` 返回 `ErrChildLimit`；`Children` 按名称升序返回。
8. 父命名空间在子对象仍存在时保持 `Terminating`，不得提前转入 `Gone`，级联处理按子先父后的顺序推进。
9. `Pending` 按名称升序返回处于 `Terminating` 的命名空间；`BlockReason` 按剩余终结器与子对象给出 `finalizer:<名称>` 或 `children:<名称>`，没有阻塞项时返回空串。
10. `Drain` 移除该命名空间上的全部终结器并返回移除条数；`Force` 跳过等待但仍要求子对象先清空，子对象仍在时返回 `ErrHasChildren` 且不做任何改动。
11. `Snapshot` 覆盖命名空间阶段、终结器清单与父子关系；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且保持当前状态。

并发与容量约束：同一命名空间的删除标记、终结器增删与清空必须串行判定，并发新增与移除终结器不能丢掉其中一次；命名空间数、终结器数与子对象数都是硬上限，超限按错误处理而不是截断。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定名称写死结果。并发删除与重启恢复请自行构造场景核验，只做本地实现。
