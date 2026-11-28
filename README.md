RPA 补采集流程换到新的执行引擎后，断点续跑把已经写入目标系统的步骤又执行了一遍，台账里出现两次相同的外部效果；中止时补偿把纯计算步骤也推给下游，补偿接口报错后整条流程卡在中间状态，客服只能手工回填。定位到模块 `gsb/batch50-go-data-crawl2-04` 的 `rpa_step_checkpoint.go`，类型 `RpaStepCheckpoint`，包名 `task`，请把步骤检查点、幂等重放、续跑游标与逆序补偿收成一份可恢复的流程台账。

关键签名：

```go
NewRpaStepCheckpoint() *RpaStepCheckpoint
StartFlow(flowID string, steps []StepSpec) error
Begin(flowID, step, inputDigest string) (StepView, error)
Complete(flowID, step string) error
Fail(flowID, step, reason string) error
Resume(flowID string) (ResumeReport, error)
Compensate(flowID string) ([]string, error)
Inspect(flowID string) ([]StepView, error)
StepStatus(flowID, step string) (StepView, error)
Cursor(flowID string) (int, error)
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 流程标识为空白、步骤列表为空、步骤名为空白分别返回 ErrInvalidFlow、ErrInvalidStep；步骤重名返回 ErrDuplicateStep，同一流程重复登记返回 ErrFlowExists，单流程步骤数超过 256 返回 ErrStepLimit。
2. 每个步骤可带幂等效果键，同一流程内非空效果键不得重复；Begin 记录输入摘要与尝试次数，运行中步骤再次 Begin 返回 ErrStepRunning。
3. 未 Begin 就 Complete 返回 ErrStepNotRunning；完成后状态为 done，游标推进到第一个尚未完成的步骤。
4. Fail 把运行中的步骤置为 failed，保留尝试次数与输入摘要；失败步骤可以再次 Begin 重试，重试后尝试次数累加。
5. Resume 从游标续跑：已完成步骤跳过并保留审计，返回本次应执行的步骤序列与跳过序列；全部完成后执行序列为空，游标等于步骤总数。
6. Inspect 按声明顺序返回全部步骤的状态、效果键、输入摘要与尝试次数；StepStatus 与 Cursor 对未知流程或步骤返回 ErrUnknownFlow、ErrUnknownStep。
7. 同一效果键只产生一次外部效果，重复完成同一步骤必须报错，不得追加第二条效果记录。
8. 中止后 Compensate 按完成顺序逆序补偿并返回步骤名；补偿本身幂等，再次调用返回空序列，不重复下发。
9. 补偿只覆盖带外部效果的步骤，纯计算步骤不参与补偿下发。
10. 步骤已经完成但检查点未落盘时重启，按效果键判定该步已生效并跳过，不得再次写外部系统。
11. 同一流程并发两次续跑只允许一个执行者，另一个返回 ErrAlreadyRunning，Release 释放执行权后才允许再次续跑。
12. Snapshot 覆盖步骤声明、状态、尝试次数、输入摘要、游标、完成序号与效果台账；Restore 整份替换，损坏内容返回 ErrBadSnapshot 且不破坏当前台账。

并发与原子：Begin、Complete、Fail 与补偿的状态迁移要在同一临界区完成，同一流程的完成序号严格递增不跳号；快照只能看到完整旧态或完整新态，重启恢复后游标、状态与效果台账必须一致。

幂等与顺序：效果键去重先于写台账，补偿按完成顺序的逆序执行，重复请求不得改变已生效步骤的序号。

验收时在包目录执行 `go test ./...`，15 条用例全部通过；不得修改测试、跳过用例或按固定步骤名写死结果。并发续跑与重启恢复请自行构造场景核验，只做本地实现。
