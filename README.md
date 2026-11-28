# batch50-go-data-crawl-05

RPA 流程在新版页面上线后大面积失败：明明肉眼能看到的提交按钮，机器人一直报找不到元素；表单里两个输入框样式相同，定位条件一放宽就把密码框当成用户名填了进去；页面刷新一次后，之前拿到的元素句柄还能通过校验，点下去却落在已经卸载的节点上；还有几个流程在同一轮等待里反复全树扫描，把单次执行预算耗尽。问题集中在元素定位的回退链与句柄代际这一层，落点是 `gsb/batch50-go-data-crawl-05` 的 `locator_fallback_chain.go`，类型名 `LocatorFallbackChain`，包名 `task`，只允许使用标准库。

需要用到的接口：

```go
NewLocatorFallbackChain(b Budget) *LocatorFallbackChain
LoadTree(root Node) error
AddStrategy(name string, sel Selector, priority int) error
Resolve(scope string) (Handle, error)
ResolveAll(scope string) ([]Handle, error)
Validate(handle Handle) error
Refresh(handle Handle) (Handle, error)
SetUnique(required bool) error
SetBudget(b Budget) error
Explain(scope string) (Trace, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. `LoadTree` 收到空树返回 `ErrEmptyTree`，节点标识空白返回 `ErrInvalidNode`，同一棵树里标识重复返回 `ErrDuplicateNode`，层级超过 `MaxDepth` 返回 `ErrTreeTooDeep`，失败时保留上一棵树。
2. `AddStrategy` 的策略名为空白返回 `ErrBlankStrategy`，重名返回 `ErrStrategyExists`，选择器类型只接受标识、标签、文本、属性四种，其余返回 `ErrUnsupportedSelector`，策略数超过 `MaxStrategies` 返回 `ErrStrategyLimit`。
3. `Resolve` 按优先级从高到低依次尝试，第一条命中的策略生效并把策略名写进句柄；全部落空返回 `ErrNoElement`，且不签发句柄。
4. 唯一性开启时某条策略命中多个元素返回 `ErrNotUnique`，不得继续降级到后续策略；唯一性关闭时取文档序第一个，但解释里仍要列出全部候选数。
5. `ResolveAll` 不参与唯一性裁决，按文档序返回全部候选句柄；没有候选时返回空结果与 `ErrNoElement`。
6. 句柄带作用域、策略名与代际；`Validate` 只认本链签发且处于当前代际的句柄，代际过期返回 `ErrStaleHandle`，从未签发过返回 `ErrUnknownHandle`。
7. 再次 `LoadTree` 后旧句柄一律判失效；重新定位必须回到原策略起点重新扫描，不能复用上一棵树里缓存的节点。
8. `Refresh` 以句柄里的原策略与作用域重新定位并提升一代，返回新句柄，旧句柄随即失效，新句柄的节点必须来自当前树。
9. 等待轮次与重试次数分开计数；同一策略在同一等待轮次内重复解析要命中缓存，不重复消耗节点预算，也不重复递增重试次数。
10. `Budget` 的节点数、候选数、深度与策略数都必须是正整数，非法值返回 `ErrInvalidBudget`；单次解析扫描节点数超过 `MaxNodes` 返回 `ErrNodeBudget`，候选数超过 `MaxCandidates` 时按上限截断，截断后再做唯一性裁决。
11. `LoadTree`、`Resolve` 与 `Refresh` 共用同一把锁，树替换与句柄签发处于同一临界区；`Snapshot` 与 `Restore` 整份保存与整份替换，损坏快照返回 `ErrBadSnapshot` 且不破坏当前树与策略表。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定节点标识写死结果；唯一性裁决、句柄代际与恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-crawl-05`，包名 `task`，实现文件 `locator_fallback_chain.go`，测试文件位于 `tests/test_locator_fallback_chain_test.go`。
