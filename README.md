视频转码平台把素材上传切成直传分片后，上传服务在夜间批次里接连出事：一段四小时素材传到九成九时提交完成，服务端却回“分片不连续”，客户端只能从第一片重传；同一段号被网络重试推了两遍，对象总大小按两份累加，合成出来的文件尾部多出一截；还有一次会话清理和完成请求撞在一起，同一个上传既被封存又被标成已中止，对象清单和数据库状态对不上。落点是模块 `gsb/batch50-go-app-server2-02` 的 `multipart_upload_ledger.go`，类型 `MultipartUploadLedger`，包名 `task`，测试经 `gsb/batch50-go-app-server2-02` 导入；要把上传会话、分片登记与完成封存收成一本服务端台账。

关键签名：

```go
NewMultipartUploadLedger(limits UploadLimits) *MultipartUploadLedger
Create(objectKey string, now time.Time) (UploadSession, error)
PutPart(uploadID string, number int, digest string, size int64, now time.Time) (Part, error)
Parts(uploadID string) ([]Part, error)
TotalBytes(uploadID string) (int64, error)
Complete(uploadID string, now time.Time) (UploadSession, error)
Abort(uploadID string, now time.Time) error
Session(uploadID string) (UploadSession, bool)
ETag(uploadID string) (string, error)
Reap(now time.Time) int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `Create` 对空白对象键返回 `ErrBlankObjectKey`；成功时返回非空上传标识、`uploading` 状态、等于传入时刻的创建时间与按 `SessionTTL` 推算的过期时间，分片清单为空。
2. `PutPart` 的段号必须大于等于 1，否则报 `ErrInvalidPartNumber`；会话不存在时报 `ErrSessionNotFound`。
3. 段号允许稀疏登记，`Parts` 按段号升序返回；`TotalBytes` 等于各段尺寸之和，登记顺序不影响结果。
4. 同一段号用相同摘要重复上传按幂等处理，不新增分片，也不重复计入总字节。
5. 同一段号换了摘要报 `ErrDigestConflict`，原摘要、原尺寸与总字节都必须保持不动。
6. 新段号超过 `MaxParts` 时报 `ErrPartLimit`，已有分片与总字节不得变化。
7. 分片尺寸之和超过 `MaxTotalBytes` 时报 `ErrTotalBytesExceeded`，被拒绝的分片不得写入清单。
8. `Complete` 校验段号必须从 1 连续到最大段号，缺段报 `ErrPartsNotContiguous`，会话保持 `uploading` 且不能生成清单。
9. `Complete` 校验除最后一段外每段不得小于 `MinPartSize`，违反时报 `ErrPartTooSmall`；最后一段恰好等于最小段长时仍按末段豁免通过。
10. `Complete` 成功时原子封存分片清单并生成非空 `ETag`，重复 `Complete` 报 `ErrSessionCompleted`；`Abort` 之后拒绝新分片与 `Complete`，重复 `Abort` 报 `ErrSessionAborted`。
11. `Reap` 清理已过期会话并返回清理数量；会话过期清理与 `Complete` 同时发生时只允许一个结果生效，不能出现既封存又中止。

硬约束有三类：一是并发与原子性，`PutPart`、`Complete`、`Abort`、`Reap` 与快照操作必须串行生效，完成封存与并发上传分片之间只能有一方先落地，清单不能被写一半；二是容量上限，分片数、总字节与会话存活时长都按配置硬顶，超限返回错误而不是覆盖或截断；三是快照恢复，会话、已收分片、总字节与封存清单要能整份写盘并原样重建，损坏快照返回 `ErrBadSnapshot` 且不破坏当前状态。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发上传、会话过期与重启恢复请自行构造场景核验，只做本地实现，交付源码与运行结果。
