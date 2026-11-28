上周镜像仓库做了一次存储回收，第二天六个服务在节点上拉取镜像失败：回收走到了共享基础层，那份层其实还被一个没有打标签的清单引用着，标签虽然被删了，清单本身还没过保留期。同一天另一个构建任务在推送中途被回收，正在上传的层被当成无引用清掉，重试只能从头再传一遍。更麻烦的是清扫任务被重启截断，续跑时把已经删掉的层又算了一遍释放字节，账单和实际占用对不上。落点在 `gsb/batch50-go-infra-cloud-03` 的 `image_layer_gc.go`，类型 `ImageLayerGc`，包名 `task`，由它维护清单、配置、层之间的引用关系并给出可续跑的回收结果。

入口如下，签名与包内一致：

```go
NewImageLayerGc(limits Limits) *ImageLayerGc
SetClock(now time.Time)
PutBlob(digest string, size int64) error
PutManifest(digest string, refs []string, layers []string) error
Tag(repo, tag, digest string) error
Untag(repo, tag string) error
RefCount(blob string) int
Mark() (MarkSet, error)
Sweep(now time.Time, budget int64) (Report, error)
Acquire(blob string, ttl time.Duration) (Lease, error)
Release(lease string) error
SetRetention(r Retention) error
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 摘要统一为六十四位小写十六进制，长度不符或含非十六进制字符一律报 `ErrInvalidDigest`；内容大小不能为负；同一摘要重复写入报 `ErrBlobExists`，已记录的引用与大小不被覆盖。
2. 清单只接受合法摘要，引用的配置与层逐个校验，超过单清单层数上限报 `ErrLayerLimit`；同一清单摘要重复写入报 `ErrManifestExists`，原有引用关系保持不变。
3. 标签只能指向已经存在的清单，未知清单报 `ErrManifestMissing`；标签总数达到上限后再打新标签报 `ErrTagLimit`，删掉一个标签后才能腾出名额；撤销不存在的标签报 `ErrTagMissing`。
4. 引用计数按引用该内容的清单条数统计，同一份层被多份清单共享时按清单逐条累计，未知内容返回零。
5. 标记阶段从仍被标签引用的清单出发求可达闭包，配置与层都算可达；结果按摘要升序给出根清单、可达内容、悬挂清单与缺失内容。
6. 没有任何标签指向的清单归入悬挂清单；仍被悬挂清单引用但无标签可达的层按不可达处理，可以进入回收，不能因为还被悬挂清单写着就永远留下。
7. 缺失层与清单之间的循环引用分别归因，不能与悬挂混成一类，也不能在环上死循环。
8. 清扫只删除引用计数为零、超出保留期、且没有有效租约的内容；按字节预算分批删除，单批释放字节不得超过预算，预算为负报 `ErrBudgetNegative`。
9. 在途租约未过期时对应内容不得删除，即使引用计数为零也要留着；租约到期后的下一轮清扫才允许回收，租约本身不得延长内容的保留期。
10. 清扫被中断后重跑要按已删摘要幂等跳过，同一份内容的释放字节只计一次，续跑结果与一次跑完一致。
11. 保留期不得为负，否则报 `ErrBadRetention`；保留期从内容写入时刻起算，写入后立即清扫不得把刚推上来的层删掉。
12. 打标签、写清单与读引用计数并发时必须原子可见，不得出现半份引用关系；`Snapshot` 覆盖内容、清单、标签、租约与保留期，`Restore` 整份替换，损坏快照报 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：引用计数增减与清单写入必须在同一临界区完成，并发打标签不得丢计数；清单数、标签数、单清单层数和内容条数都是硬边界，超线即拒绝而不是静默淘汰；清扫按预算分批且可续跑，同一摘要不得被重复计入释放字节。

验收时在包目录执行 `go test ./...`，现有 15 条测试应全部通过；不得修改测试、跳过用例或按固定摘要写死结果。并发写入与中断续跑请自行构造场景核验，只做本地实现。
