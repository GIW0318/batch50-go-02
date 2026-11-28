网关路由升级那天，两个服务端团队先后报障：订单服务把详情接口从 `/orders/{orderID}` 改写成 `/orders/{id}` 之后，静态的 `/orders/summary` 反被参数模板抢走，汇总页拿到的订单号变成了 `summary`；另一个团队在模式中间写了尾部通配，编译阶段没有拦住，上线后同一路径在两次查询里命中不同处理器，日志里的模板名对不上，值班同学只能靠猜回滚。落点是模块 `gsb/batch50-go-app-server2-03` 的 `route_table_compiler.go`，类型 `RouteTableCompiler`，包名 `task`，测试经 `gsb/batch50-go-app-server2-03` 导入；要把主机、方法、静态段、参数段与尾部通配收成一张可编译的服务端路由表。

关键签名：

```go
NewRouteTableCompiler(limits RouteLimits) *RouteTableCompiler
Register(spec RouteSpec) error
Remove(host, method, pattern string) error
Compile() (CompileStats, error)
Match(host, method, path string) (RouteMatch, error)
Routes() []RouteSpec
Lookup(host, method, pattern string) (RouteSpec, bool)
Version() int64
Conflicts() []RouteConflict
Stats() CompileStats
Reset() error
```

处理口径：

1. `Register` 对空白主机、空白方法与空白模式分别返回 `ErrBlankHost`、`ErrBlankMethod`、`ErrBlankPattern`；`Remove` 删除不存在的模板返回 `ErrRouteNotFound`，被拒绝的模板不得进入登记表。
2. 模式必须以斜杠开头，否则返回 `ErrInvalidPattern`；同一模式里参数名重复返回 `ErrDuplicateParam`。
3. 同一主机、方法、模式重复登记按幂等处理，保留第一次登记的处理器，`Routes` 不能出现重复项。
4. 模板数超过 `MaxRoutes` 返回 `ErrRouteLimit`，已有模板不得被挤掉。
5. 模式的段数超过 `MaxPatternSegments` 返回 `ErrSegmentLimit`；`Compile` 结果要给出路由总数与静态、参数、通配的分项计数。
6. `Compile` 按具体度排序：静态段优先于参数段，参数段优先于尾部通配；静态段与参数段在同一位置竞争时静态优先，即使参数模板先登记。
7. `Compile` 检测同形冲突，结构相同但参数名不同的两个模板返回 `ErrAmbiguousRoute`，`Conflicts` 要给出主机、方法与两条可定位的模板串。
8. `Compile` 成功时一次性替换旧表并递增版本，查询侧并发读只能看到完整的旧表或完整的新表，不能读到半张表；编译失败必须保留旧表继续服务。
9. `Match` 返回命中的模板、处理器与参数提取结果；尚未成功编译时报 `ErrNotCompiled`，没有匹配时返回 `ErrNoMatch`；`Lookup` 按主机、方法与模板原样查找登记项，未登记时返回不存在。
10. 尾部通配只能出现在最后一段，出现在中间时编译期必须拒绝；通配命中时把剩余路径按斜杠拼接后放进 `path` 参数。
11. 百分号编码后的斜杠不当作路径分隔符参与分段，匹配时先按原始斜杠切段再逐段解码。

硬约束有两类：一是并发与原子性，`Register`、`Remove`、`Compile`、`Match` 与统计查询必须共用同一把读写锁，编译替换和数据读取不能交错，版本号只随成功编译递增；二是容量与结构上限，模板总数、模式段数都有配置硬顶，超限返回错误而不是截断或覆盖。编译失败时登记表可以回滚，已生效的旧表不能丢。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发编译与查询、冲突模板定位请自行构造场景核验，只做本地实现，交付源码与运行结果。
