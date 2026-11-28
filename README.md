周五晚高峰，文档协作服务的编辑接口开始互相覆盖：两位同事几乎同时提交同一份配置，后到的请求把先到的结果整段盖掉；值班同学准备回滚，又发现客户端手里的实体标签和服务端代际对不上，网关缓存里还留着已经删除的旧副本。请在模块 `gsb/batch50-go-app-server-01` 的 `http_precondition_ledger.go` 中完善 `HttpPreconditionLedger`，包名 `task`，把资源代际、实体标签与条件写入收成一本可恢复的账。

关键签名：

```go
NewHttpPreconditionLedger(opt LedgerOptions) *HttpPreconditionLedger
Create(key string, body []byte) (Version, error)
Read(key string) (Record, error)
Update(key string, body []byte, cond Condition) (Version, error)
Delete(key string, cond Condition) error
Tag(key string) (string, error)
Compare(a, b string) Match
SetWeak(enabled bool) error
Prune(keep int) error
Generation(key string) (int64, error)
History(key string) []Version
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 键去除首尾空白后为空，或正文为空，必须在落账前拒绝，分别返回 `ErrInvalidKey` 与 `ErrEmptyBody`；已存在的键再次创建返回 `ErrKeyExists`，原有代际、标签和正文都不能被改写。
2. 首次创建返回第一代版本：代际从 1 开始，规范标签带强标签前缀且非空，读取到的正文与提交内容逐字节相同；读取不存在的键返回 `ErrKeyNotFound`，读取返回的正文必须与账内存储解耦，调用方改写返回值不得影响后续读取。
3. 已有资源上的条件写入缺少前置条件时返回 `ErrPreconditionRequired`，不允许无条件覆盖；条件类型既不是 `CondIfMatch` 也不是 `CondIfNoneMatch` 时返回 `ErrUnknownCondition`。
4. `If-Match` 携带的标签与当前代际不符时返回 `ErrPreconditionFailed`，正文、代际和标签保持原样；标签匹配时写入成功，代际严格加一，标签随之更换，旧标签立即失效。
5. `If-None-Match` 星号只允许用于尚不存在的键；对已有资源使用星号必须返回 `ErrPreconditionFailed`，不存在的键仍按 `ErrKeyNotFound` 处理，不能借条件写入隐式创建。
6. 删除同样要求前置条件：缺条件返回 `ErrPreconditionRequired`，标签不符返回 `ErrPreconditionFailed` 且记录可继续读取；删除成功后读取该键返回 `ErrDeleted`，`Tag` 给出墓碑标签，墓碑标签必须与刚删除那一代不同，再次创建同名键仍按已存在拒绝。
7. `Compare` 按标签形态分类：两个同底强标签返回 `MatchStrong`，强弱同底或两个弱标签相同都返回 `MatchWeak`，底值不同、空前缀或形态非法返回 `MatchNone`。
8. `SetWeak` 切换对外读取标签的强弱形态：开启后新代际的读取标签带弱前缀，记录的弱标记为真，规范标签仍是强标签并继续用于写前置条件；关闭后读取标签恢复强形态。
9. `Prune` 的保留条数必须至少为一，否则返回 `ErrInvalidLimit`；裁剪只压缩历史版本，不改变当前代际、当前标签和正文。
10. 同一键的写入必须串行化：多个写者拿同一个旧标签并发更新，只允许一个成功，其余全部拿到 `ErrPreconditionFailed`，结束后代际只加一；失败方随后读取 `Tag` 应看到胜者发布的新标签。
11. `Snapshot` 要覆盖记录、墓碑、代际和历史，`Restore` 整份替换账本；损坏快照返回 `ErrBadSnapshot` 且不得破坏当前可用状态。

并发与恢复约束：正文长度和历史深度受选项硬顶约束，超限请求不得留下半成品；`Restore` 必须全成或全不成，恢复后新写入继续在既有代际上单调递增，快照抓取时不得看到只写了一半的记录。

验收口径：在包目录执行 `go test ./...`，15 条测试应全部通过；不得修改测试、跳过用例或按固定键名写死结果。并发写入、墓碑和恢复场景请自行构造核验，只做本地实现。