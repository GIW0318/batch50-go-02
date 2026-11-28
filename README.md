周五上午，内容审核组收到外部合作方的告警：一份带水印的导出报表被贴到了公开论坛，水印里没有可识别的批次，溯源只能靠人工比对时间。同一周还发生了两件怪事：同一个导出批次因为重试点了两次签发，生成了两套完全不同的令牌，比对表和实际导出文件对不上号；另一个批次在吊销过程中被运营重新签发，结果一半令牌已经作废、一半还是活的，谁也不知道这份文件到底还算不算泄露源。落点是模块 `gsb/batch50-go-safety-other2-02` 的 `canary_token_ledger.go`，包名 `task`，类型 `CanaryTokenLedger`，需要把按接收方签发、样本命中溯源与批量吊销做成一本可恢复的台账。

接口保持：

```go
NewCanaryTokenLedger(limits LedgerLimits) *CanaryTokenLedger
SetNow(now time.Time)
IssueBatch(batchID, recipient string, count int) ([]string, error)
Tokens(batchID string) []string
TokenRecordOf(token string) (TokenRecord, bool)
Attribute(token string) (Attribution, bool)
Detect(sample string) (Detection, error)
RevokeBatch(batchID string) error
RevokeToken(token string) error
BatchState(batchID string) string
RecipientBatches(recipient string) []string
Extend(token string, until time.Time) error
Stats() LedgerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的判断：

一、批次号、接收方为空白分别返回 `ErrBlankBatch`、`ErrBlankRecipient`；签发数量小于一返回 `ErrBadCount`，超过 `TokensPerBatch` 返回 `ErrBatchCapacity`。

二、令牌是长度不少于 32 位的小写十六进制串，同一批次内互不相同，不同批次之间也不得重复；令牌不可预测，不得用批次号加序号拼出来。

三、同一批次以相同数量重复签发按幂等处理，返回第一次生成的那组令牌，不新增令牌也不改变顺序；数量不同返回 `ErrBatchReused`。

四、同一接收方的批次数受 `BatchesPerRecipient` 硬顶限制，超限返回 `ErrRecipientLimit`；`RecipientBatches` 按批次号升序返回。

五、`Detect` 在样本里扫描候选令牌并回填批次、接收方与状态；样本长度超过 `MaxSampleBytes` 返回 `ErrSampleTooLong`；未登记但形态像令牌的串只计入未知数，不计命中。

六、同一个样本里命中同一批次的多个令牌时，批次归属只报告一次，命中明细仍逐条列出。

七、吊销后的令牌在样本里仍能被检测到，结果标记为已吊销并保留批次归属；吊销不得延长有效期。

八、过期令牌仍能被检测到，但结果标记为过期，不计入未知；过期判定以签发时刻加 `TokenTTLHours` 为准。

九、`RevokeBatch` 把整批令牌一起置为吊销并返回成功，重复调用按幂等返回成功；吊销进行中的批次不接受新的签发请求，直接返回错误，不得写出半批令牌。

十、`Extend` 只允许把有效期往后推，缩短或不变的返回 `ErrBadExtension`；已吊销令牌返回 `ErrTokenRevoked`；未登记令牌返回 `ErrTokenNotFound`。

十一、`Snapshot` 覆盖批次、令牌、接收方清单与命中统计；`Restore` 整份替换，坏数据返回 `ErrBadSnapshot` 且不破坏当前状态，恢复后已吊销令牌不能重新签发，历史归属保持不变。

硬约束：同一批次的签发、吊销与延期必须在锁内串行裁决，并发重复签发只能产生一组令牌，任何调用方拿到的都是同一组；批量吊销按整批原子提交，外部看不到一半吊销一半有效的状态；每批令牌数与每接收方批次数是硬顶，超限直接拒绝而不是静默截断。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全过；不得修改测试、跳过用例或按固定标识写死结果；并发签发与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

在模块目录执行：

```
go test ./... -count=1
```

模块路径 `gsb/batch50-go-safety-other2-02`，包名 `task`，实现文件 `canary_token_ledger.go`，测试位于 `tests/test_canary_token_ledger_test.go`。
