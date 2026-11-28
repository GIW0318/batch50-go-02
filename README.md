一批虚拟机在跨宿主迁移时被调度器拒绝，日志显示目标主机缺少 avx2，但运维核对后发现三台主机的特性清单里都写了 avx2；另一处问题是某台主机上显式禁用的特性在重算基线之后又被带了回来，靠它下游特性启动的虚拟机因此在这台主机上直接崩溃。运维还想知道主机清单变更前后究竟删掉了哪些特性，却只能从调度日志里逐条猜。调度侧已经确认问题出在基线汇总环节，落点在 gsb/batch50-go-sys-virt2-03 的 cpu_feature_baseline.go，类型名 CpuFeatureBaseline，包名 task。现有入口：

NewCpuFeatureBaseline(nodes []FeatureNode) *CpuFeatureBaseline；AddHost(id string, features []string) error；HostCount() int；Intersect() ([]string, error)；Closure(features []string) ([]string, error)；Disable(feature string) error；Baseline() []string；Diff(previous []string) FeatureDiff；Narrow(features []string) error；Snapshot() ([]byte, error)；Restore(data []byte) error。

FeatureNode 声明特性名与直接依赖，FeatureDiff 带 Added 与 Removed 两个字段。要修的行为：

1. AddHost 记录主机特性，重复添加同一主机按覆盖处理，主机数不增长。
2. Intersect 对所有主机求交集再补齐依赖闭包，结果按名字升序返回，重复调用顺序稳定。
3. 依赖逐层展开，Closure 对已经闭包的输入再调用一次结果不变，未声明的特性名返回 ErrUnknownFeature。
4. Disable 的特性不得出现在基线里，依赖它的特性一并移除；未声明的特性同样返回 ErrUnknownFeature。
5. 基线只可收窄，Narrow 传入超出当前基线的特性返回 ErrBaselineWiden，收窄之后不得再被后续求交放大。
6. 第二次求交只能比第一次更小，不能把已经去掉的特性带回来；Diff 以传入的旧基线为参照，新增必须为空。
7. 依赖闭包补齐时若引入被禁用特性的下游，必须回退到上一个可行基线，不能带病上线，回退是整份基线回退而不是只去掉一个特性。
8. 主机集合为空时返回空基线而不是全集，主机特性互不相交时同样返回空列表。
9. 同一特性在单台主机上重复声明只计一次，不影响交集结果。
10. HostCount 反映当前主机数；Snapshot 与 Restore 覆盖主机清单、禁用集合与当前基线，恢复后计数与基线回到快照时刻。
11. 快照数据无法解析时 Restore 返回 ErrBadSnapshot，当前基线不受影响。

硬约束：求交、闭包与禁用三者的结果必须可重复，同样的输入多次调用得到同一份排序结果；并发添加主机与读取基线时，读方只能看到完整的旧视图或完整的新视图；禁用集合是硬边界，任何路径都不得把禁用特性或其下游写回基线；禁用集合与主机清单在快照恢复后必须逐项对上。

验收：go test ./... 的 15 条用例全部通过；测试不得修改、跳过或按固定输入写死；并发添加主机与快照恢复自行验证；只做本地实现。

## 运行方式

```
cd batch50-go-sys-virt2-03
go build ./...
go vet ./...
go test ./... -count=1
```

模块路径为 `gsb/batch50-go-sys-virt2-03`，包名 `task`，实现文件 `cpu_feature_baseline.go`，测试文件 `tests/test_cpu_feature_baseline_test.go`。
