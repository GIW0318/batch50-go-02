抓取前沿改造上线后，热门站点被并发打满，冷门站点的任务在队列里排了两天还没出队；采集失败的任务不停重试，把刚恢复的站点又压垮，运维在同一站点看到在飞任务数远超配置，成功回调丢失后站点闸门再也没释放。落点在模块 `gsb/batch50-go-data-crawl2-02` 的 `crawl_frontier_scheduler.go`，类型 `CrawlFrontierScheduler`，包名 `task`，请把入队、出队、站点闸门、失败降级与恢复收成同一套可核对的调度台账。

关键签名：

```go
NewCrawlFrontierScheduler(limits FrontierLimits) *CrawlFrontierScheduler
Push(task CrawlTask) error
Next() (CrawlTask, bool)
Done(id string) error
Fail(id string) error
HostGate(host string) (int, int)
SetPriority(id string, priority int) error
Stats() FrontierStats
Tick() int
Task(id string) (TaskView, bool)
QueueLen() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 任务标识、站点、地址任一为空白，或优先级不在 1 到 9 之间，Push 分别返回 ErrInvalidTask 与 ErrInvalidPriority；标识重复返回 ErrDuplicateTask，被拒绝的任务不得占用队列名额。
2. 每个站点有独立并发上限，HostGate 返回该站点在飞数与上限；到顶后的任务留在队列里等待，不得强行出队。
3. Next 取有效优先级最高的任务，有效优先级相同按入队先后出队；没有可出队任务时返回 false 与空任务，不得返回零散错误。
4. 出队与完成必须成对：Next 成功后任务计入在飞，Done 释放站点名额并累计完成数；对未在飞或未知标识调用 Done 返回 ErrUnknownTask。
5. 失败一次把有效优先级降一级，最低降到 1，并进入延迟队列；延迟中的任务不可出队，Tick 推进一次后才重新具备出队资格。
6. 同一任务失败次数达到 MaxAttempts 后淘汰，计入失败统计，后续 Tick 不再让它恢复。
7. 连续成功会让被降级的任务缓慢回升，重试降级保留原始优先级，回升最多回到原级，不得超过。
8. 任务等待超过 StarvationTicks 后抬升一级有效优先级，防止低优先级任务长期排队；抬升后的任务与其他任务同级时仍按入队先后比较。
9. 队列总量达到 MaxQueue 时新任务返回 ErrQueueFull，已在队列里的任务不受影响，不因拒收而被丢弃或改优先级。
10. 站点闸门释放时，同站点等待中的高优先级任务先于其他站点获得出队机会，站点之间不得互相顶替名额。
11. SetPriority 只作用于仍在排队且未延迟的任务，未知标识返回 ErrUnknownTask，越界优先级返回 ErrInvalidPriority。
12. Snapshot 覆盖队列顺序、在飞任务、尝试次数、延迟状态、站点上限与时钟；Restore 整份替换，损坏内容返回 ErrBadSnapshot 且不破坏当前调度状态；Stats 如实给出排队、在飞、延迟、完成与失败数量。

并发与原子：多个抓取协程同时 Push、Next、Done 时，名额判定、出队与在飞登记必须在一个临界区完成，不能出现同一任务被两个协程同时取走；快照只能看到完整旧态或完整新态。

容量约束：队列总量、站点并发、失败次数都按配置硬顶，超限拒绝而不是覆盖旧任务或无限追加。

验收时在包目录执行 `go test ./...`，15 条用例全部通过；不得修改测试、跳过用例或按固定标识写死结果。并发与重启恢复请自行构造场景核验，只做本地实现。
