素材审核组最近被投诉漏报：同一段游戏宣传片的背景音乐只换了开头两秒，检索系统却判成全新素材，重复配乐一路发到投放渠道；还有一批纯静音的占位音轨把哈希配额吃满，正常素材反而入不了库。问题集中在音频指纹的峰值配对与偏移投票，落点 `gsb/batch50-go-game-av-04` 的 `audio_fingerprint_matcher.go`，类型名 `AudioFingerprintMatcher`，包名 `task`。

关键签名：

```go
NewAudioFingerprintMatcher() *AudioFingerprintMatcher
SetSampleRate(hz int) error
SetBandPlan(edges []int) error
Ingest(id string, pcm []float32) error
Finalize(id string) (int, error)
Fingerprint(id string) ([]Hash, error)
Query(pcm []float32) ([]Match, error)
Vote(hashes []Hash) ([]Offset, error)
Match(id string, minScore int) (Match, error)
SetQuota(q Quota) error
Stats() Stats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的行为：

1. 采样率只接受 8000 到 192000，其余返回 `ErrBadSampleRate`；频带边界要三到八个、严格递增、首个不小于零且末个不超过采样率的一半，否则返回 `ErrBadBandPlan`。默认采样率 8000，默认边界为 200、800、1600、2400、3200。
2. `Ingest` 的条目标识去掉首尾空白后不得为空，否则返回 `ErrBadEntryID`；音频块为空返回 `ErrEmptyInput`；样本按帧追加，尾部不足一帧按零补齐。
3. `Finalize` 只对已入库的标识生效，未知标识返回 `ErrUnknownEntry`，成功时返回生成的哈希条数。
4. 条目数、单条时长秒数与哈希总数是三个硬顶，超限在 `Finalize` 返回 `ErrQuotaExceeded`，已在库的条目不得被顶掉；`SetQuota` 只接受正数且不得低于当前占用，否则返回 `ErrBadQuota`。
5. `Fingerprint` 对未知标识返回 `ErrUnknownEntry`，对尚未定稿的条目返回 `ErrNotFinalized`，返回的是副本，调用方改动不影响索引。
6. 峰值按频带能量与邻域极大值挑选，完全静音或能量低于门限的帧不产生峰值，也不占哈希配额。
7. 配对只在锚点之后的固定窗口内进行，时间差取 1 到 64 帧，超出窗口的峰不组成哈希。
8. 哈希按锚点频率与到达时间差编码，频率字段写赫兹值并落在频带边界范围内，同一段输入必须得到完全相同的哈希序列。
9. `Query` 对输入重新取指纹后按偏移投票检索，结果按票数降序；峰值分散或票数不足时不产出匹配。
10. `Vote` 把哈希按时间差聚成偏移直方图并按票数降序；`Match` 的负门槛返回 `ErrBadMinScore`，未知标识返回 `ErrUnknownEntry`。
11. 同一段音频重复入库时按内容摘要覆盖旧指纹，不产生第二份条目；投票同分时按偏移绝对值小者优先，仍相同再按条目标识字典序裁决，不依赖入库顺序。
12. `Snapshot` 覆盖采样率、频带、配额与索引；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot`。

并发与容量约束：多路入库与查询会同时到达，同一标识的追加、定稿与读取必须在同一临界区内完成，读方看到的索引要么是定稿前要么是定稿后；条目数、时长与哈希总数都是硬上限，超限一律报错，不允许静默淘汰旧指纹。

验收时在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改测试、跳过用例或按固定样本写死结果。并发入库与快照恢复请自行构造场景核验，只做本地实现。
