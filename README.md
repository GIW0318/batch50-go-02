客户维表上周做了一次批量修正：运营按业务键补录历史等级，结果同一个客户在报表里同时出现两条“当前”记录，按日期回溯时又查出两个有效期重叠的版本；更麻烦的是补录的生效时间落在旧版本区间中间，明细表和汇总表给出的等级对不上。落点在模块 `gsb/batch50-go-data-analysis2-02` 的 `scd2_version_ledger.go`，类型名为 `Scd2VersionLedger`，测试包名为 `task`，测试经 `gsb/batch50-go-data-analysis2-02` 导入实现，需要把带生效区间的版本链、迟到修正与当前版本切换补齐。

关键签名：

```go
NewScd2VersionLedger(limits LedgerLimits) *Scd2VersionLedger
Apply(change Change) (Version, error)
AsOf(key string, day int64) (Version, bool)
History(key string) []Version
Current(key string) (Version, bool)
Delete(key string, day int64) error
VersionCount(key string) int
TotalVersions() int
Continuity(key string) (int, error)
AppliedCount() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 业务键为空报 `ErrEmptyKey`，变更编号为空报 `ErrEmptyChange`，非删除变更的值为空报 `ErrEmptyValue`，生效日为负报 `ErrInvalidDay`；被拒绝的变更不得产生版本。
2. 单键版本上限与全局版本上限都小于等于零时报 `ErrInvalidLimits`，此时任何变更都不受理。
3. 首次变更建立 `[生效日, OpenEnd)` 的当前版本，`Revision` 从 1 开始，`Current` 为真。
4. 生效日不早于当前版本起点的变更新建版本：旧版本在上界处关闭，`Current` 置假，新版本承接 `OpenEnd` 与下一个 `Revision`；同一天只允许一个当前版本。生效日早于当前版本起点的迟到更正插入到历史位置，不得覆盖当前版本。
5. `AsOf` 按日期返回唯一覆盖该日的版本；日期早于首版本返回零值与 false，不得报错。
6. 同一 `ChangeID` 重复提交必须幂等：返回既有版本，版本数、总数与 `AppliedCount` 都不增加。
7. `History` 按生效日升序给出该键全部版本，`Revision` 随之递增；不存在的键返回空切片。
8. `Current` 只返回 `Current` 为真的那一条。`Delete` 只关闭当前区间并保留历史，删除前的日期仍能按 `AsOf` 查到原版本；键不存在报 `ErrUnknownKey`。
9. 单键版本数超过 `MaxVersionsPerKey` 报 `ErrVersionLimit`，全局超过 `MaxTotalVersions` 报 `ErrTotalLimit`；拒绝时版本链与计数保持原样。
10. `Continuity` 返回该键相邻版本之间的断口数，从首版本起点到当前版本终点必须首尾相接；与现有版本边界恰好相接的区间视为连续，不得凭空多出一天空洞；键不存在报 `ErrUnknownKey`。
11. `Snapshot` 覆盖版本链、已应用变更与计数，`Restore` 整份替换；损坏快照报 `ErrBadSnapshot`，且不得破坏当前可用状态。
12. 恢复后区间边界、`Current` 标记、`Revision` 与 `AppliedCount` 要与中断前逐项一致，已应用的变更不能重放成新版本。

硬约束：同一业务键的区间不得重叠，任何时刻最多一个当前版本；版本数与总区间数是硬顶，不能靠追加再清理绕过；快照恢复要么全成要么全不成，恢复后相邻区间边界必须与中断前相同。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定输入写死结果。并发写入与重启恢复请自行构造场景核验，只做本地实现。
