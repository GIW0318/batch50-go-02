某密钥托管服务用门限份额封存根密钥，演练时发现把同一份份额复制两份就凑过了门限；另一个小组把不同批次的份额混在一起重组，得到一个长度正确却解不开备份的错误密钥，值班同学还以为摘要校验已经生效。相关逻辑在模块 `gsb/batch50-go-safety-other-04` 的 `shamir_seal_splitter.go`，类型 `ShamirSealSplitter`，包名 `task`，需要把分片拆分、份额校验、门限重组与封装解封收成可恢复的密钥台账。

关键签名：

```go
NewShamirSealSplitter(cfg SplitterConfig) *ShamirSealSplitter
SetThreshold(n int) error
Split(secret []byte, threshold, total int) ([]Share, error)
Combine(shares []Share) ([]byte, error)
VerifyShare(share Share) error
Rotate(secret []byte) ([]Share, error)
Seal(id string, secret []byte) (Envelope, error)
Unseal(env Envelope, shares []Share) ([]byte, error)
Stats() SplitterStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Split`：密钥为空返回 `ErrEmptySecret`，超过 `MaxSecretBytes` 返回 `ErrSecretTooLarge`；门限小于 2 或超过 `MaxThreshold` 返回 `ErrInvalidThreshold`；总数小于门限返回 `ErrInvalidTotal`；总数超过 `MaxShares` 返回 `ErrShareLimit`。
2. 拆分成功返回总数份份额，序号从 1 连续编号，每份带门限、总数、批次标识、载荷与摘要；载荷不得等于明文，份额之间不得重复。
3. `VerifyShare` 用附带摘要识别篡改，载荷或元数据被改动返回 `ErrShareTampered`；完整份额返回成功。
4. `Combine`：份额数不足门限返回 `ErrInsufficientShares`；序号越界返回 `ErrInvalidShareIndex`；混入其他批次份额返回 `ErrShareMismatch`；门限声明不一致返回 `ErrThresholdMismatch`。
5. 份额序号重复时先去重再计数，去重后不足门限直接拒绝，不得用重复份额互相覆盖凑数。
6. 达到门限的任意子集都必须重组出原密钥，输入顺序不影响结果；低于门限不得泄露任何明文片段，重组前要逐份校验摘要，任何一份损坏都不能让重组静默产出错误密钥。
7. `SetThreshold`：非法值返回 `ErrInvalidThreshold`；已经拆分出门限份额后再改门限返回 `ErrThresholdLocked`，避免旧份额按新门限被误用。
8. `Rotate` 生成新批次份额并作废旧批次；旧批次份额参与重组返回 `ErrShareMismatch`，统计累加轮换次数。
9. `Seal`：封装编号空白返回 `ErrBlankEnvelope`，编号重复返回 `ErrEnvelopeExists`；封装只保存门限、总数与明文摘要，不保存明文。
10. `Unseal`：封装不存在返回 `ErrEnvelopeNotFound`；份额不足返回 `ErrInsufficientShares`；重组结果摘要与封装不符返回 `ErrEnvelopeDigestMismatch`；同一封装重复解封按幂等返回首次结果。
11. `Snapshot` 只保存封装元数据、门限配置与统计，快照字节里不得出现明文密钥；`Restore` 整份替换并恢复封装打开状态，损坏数据返回 `ErrBadSnapshot`；并发封存同一编号只能有一个成功，落败请求不得留下半套封装记录。

硬约束：份额的批次、门限与序号必须整体校验，任何一项不一致都整批拒绝，不能按多数派推断；门限、份额总数与密钥长度受配置硬顶限制，超限不得留下半套份额；快照恢复必须全成或全不成，恢复后封装与统计继续可用。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定密钥字节写死结果。并发封存与重启恢复请自行构造场景核验，只做本地实现。