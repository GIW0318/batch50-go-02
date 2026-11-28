周三下午的扩容窗口里，一组带显卡容忍的推理负载被调度到了普通节点上，另一组本该被驱离的维护节点又继续接新负载；同一批提交的工作负载里有三个因为最后一个容量不够而失败，前面两个的预留却已经扣掉，节点在后面半小时一直显示资源已满，实际什么也没跑起来。请在模块 `gsb/batch50-go-infra-cloud2-02` 的 `taint_toleration_placer.go` 中完善 `TaintTolerationPlacer`（包名 `task`，测试经 `gsb/batch50-go-infra-cloud2-02` 导入），把污点过滤、容量预留与打分选点收成一套可用状态。

关键签名：

```go
NewTaintTolerationPlacer(limits PlacerLimits) *TaintTolerationPlacer
AddNode(node Node) error
AddWorkload(workload Workload) error
Feasible(workloadID string) ([]string, error)
Score(workloadID, nodeName string) (int, error)
Place(workloadID string) (string, error)
PlaceBatch(workloadIDs []string) (map[string]string, error)
Release(workloadID string) error
SetPreference(key string, weight int) error
NodeUsage(nodeName string) (Usage, error)
Placed() map[string]string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddNode` 拒绝空白名称、非正容量与重复节点，分别返回 `ErrBlankName`、`ErrInvalidAmount` 与 `ErrDuplicateObject`；节点数超过 `MaxNodes` 返回 `ErrPlacerCapacity`，被拒绝的登记不得占用名额。
2. `AddWorkload` 拒绝空白标识、非正请求量与重复登记；工作负载数超过 `MaxWorkloads` 同样返回 `ErrPlacerCapacity`。
3. 节点污点必须被负载的容忍项按 `Key` 与 `Effect` 同时匹配才可忽略，未匹配的 `NoSchedule` 污点使节点直接不可选。
4. 未匹配的 `NoExecute` 污点同样使节点不可选；容忍项只比对键与效果，不比对污点值。带时限的污点只影响 `NoExecute` 的驱离判定，`NoSchedule` 过滤不看时限。
5. `Feasible` 返回当前既满足容忍又满足剩余容量的节点名，按名称升序；负载未登记时返回 `ErrUnknownWorkload`。
6. `Score` 以剩余容量占容量上限的百分比为底分，节点标签命中负载偏好时按 `SetPreference` 设置的权重加分；节点不存在返回 `ErrUnknownNode`。
7. 打分相同时按节点名升序决定先后，`Place` 取排序后的第一个并扣减预留；没有可行节点返回 `ErrNoFeasibleNode`。
8. `PlaceBatch` 为一组负载整批占位，整批要么全部成功要么全部回滚；同一节点上多个待放置负载共享该节点剩余容量时按提交顺序原子占用，中途失败不得留下部分预留。
9. `Release` 释放该负载占用的容量并把它从放置表移除，未放置或未登记的负载返回 `ErrUnknownWorkload`；释放后节点可以再次入选，但已有的打分结果不要求立即重算。
10. `SetPreference` 拒绝空白键与非正权重；`NodeUsage` 返回容量、已预留与剩余三项；`Placed` 返回放置表的副本。
11. `Snapshot` 覆盖节点、负载、偏好权重与预留；`Restore` 整份替换并把预留恢复到快照时刻，损坏快照返回 `ErrBadSnapshot`。

原子与容量约束：单次 `Place` 与整批 `PlaceBatch` 的容量判定和预留扣减必须落在同一个临界区，并发放置不得超卖同一份剩余容量；节点数、负载数与单节点预留都是硬边界，超限按错误处理，不能截断或覆盖已有状态。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定节点名写死结果。并发放置与重启恢复请自行构造场景核验，只做本地实现。
