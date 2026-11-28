赛季大版本更新后，客服收到成批反馈：老存档进游戏后背包里的材料变成空白，部分玩家的赛季奖励被重复补发，还有一份存档在迁移到一半时报错，之后再进就一直提示版本不认识。请在模块 `gsb/batch50-go-game-other-02` 的 `save_schema_stepper.go` 中把 `SaveSchemaStepper` 的逐级迁移、校验和与未知字段处理理顺，包名 `task`，测试经 `gsb/batch50-go-game-other-02` 导入。

关键签名：

```go
NewSaveSchemaStepper(cfg StepperConfig) *SaveSchemaStepper
Register(from int, step Step) error
Current() int
Plan(from int) ([]int, error)
Migrate(payload []byte) (Result, error)
DryRun(payload []byte) (Result, error)
Verify(payload []byte) error
PreserveUnknown(on bool) error
SetMaxJump(n int) error
Snapshot() ([]byte, error)
Restore(data []byte) error
Encode(version int, doc map[string]any) ([]byte, error)
Checksum(doc map[string]any) (string, error)
```

行为要求：

1. `Register` 只接受紧接当前版本的下一级：`from` 必须等于 `Current`；已登记的版本返回 `ErrStepExists`，零或跳号返回 `ErrInvalidVersion`，空步骤返回 `ErrEmptyStep`。
2. 单级新增、改名与删除的字段总数超过 `MaxStepFields` 时返回 `ErrStepTooWide`，被拒绝的登记不得改变链；`Current` 从一计，每成功登记一级加一，失败不加。
3. `Plan` 返回从来源版本到当前版本的逐级目标；来源等于当前返回空；越界返回 `ErrUnknownVersion`；缺少中间台阶返回 `ErrMissingStep`，不得用空步骤补位。
4. `Migrate` 解析载荷并验证结构与校验和：版本高于当前返回 `ErrUnknownVersion`，校验和不符返回 `ErrChecksum`，结构损坏返回 `ErrMalformedSave`，超过 `MaxPayloadBytes` 返回 `ErrPayloadTooLarge`。
5. 迁移严格按相邻台阶逐级执行改名、删除与补默认值，每级之后重算校验和，实际经过的版本写进结果的步骤序列，结果摘要等于目标文档的摘要。
6. 缺少中间版本时整份拒绝，不用当前版本直接改写旧结构，也不能先应用一半台阶再把半成品落库。
7. 未知字段默认原样保留；关闭保留开关后不再带入；某一级把旧名改掉之后，旧名不得再出现在后续结果里。
8. 同一份存档重复迁移按内容摘要识别并返回首次结果，不重复追加奖励或计数，也不重复执行副作用。
9. `DryRun` 与 `Migrate` 返回相同的目标版本、步骤与摘要，但不改动传入载荷，也不留下迁移记录。
10. `SetMaxJump` 设定单次允许跨越的级数，非正数或超过链上限返回 `ErrInvalidLimit`；实际跨越级数超过上限返回 `ErrChainTooLong`。
11. `Snapshot` 覆盖已登记步骤、链上限、保留开关与跳跃上限；`Restore` 损坏载荷返回 `ErrBadSnapshot` 且不破坏现有链，恢复后继续迁移的结果与中断前一致。

硬约束：台阶必须按版本顺序一级一级执行，不能跳级或倒序；同一份存档的重复迁移按摘要幂等，返回首次结果；恢复后未完成的迁移不得把半成品写入下一次结果；载荷大小、链长度与单级字段数都是硬上限，超限整份拒绝而不是截断。

验收：在包目录执行 `go test ./...`，现有用例全部通过；不得修改用例、跳过或按固定输入写死结果；重复迁移与重启恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```
