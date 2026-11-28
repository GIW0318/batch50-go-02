周三凌晨，运维给一台对外服务主机做加固：给证书与账本文件加上不可变属性后，备份任务仍能把新内容写进去；给审计日志加上只追加属性后，巡检脚本照旧截断成功；同一份日志通过两个路径访问时，一条路径报告只追加、另一条路径报告可写，文件还出现了被清空的副本。请在模块 `gsb/batch50-go-safety-sys2-01` 的 `immutable_attr_arbiter.go` 中完善 `ImmutableAttrArbiter`（包名 `task`，测试经 `gsb/batch50-go-safety-sys2-01` 导入实现），把保护属性的授予、访问判定与整批生效收成一套可恢复的台账。

关键签名：

```go
NewImmutableAttrArbiter(limits Limits, admin string) *ImmutableAttrArbiter
SetCaller(caller string)
Register(path, owner string, dir bool, size int64) error
Link(from, to string) error
SetImmutable(path string, on bool) error
SetAppendOnly(path string, on bool) error
Get(path string) (Flags, error)
CanWrite(path string, offset, n int64) error
CanTruncate(path string) error
CanRemove(path string) error
CanRename(from, to string) error
Rename(from, to string) (Flags, error)
EvaluateBatch(ops []Op) (Report, error)
AuditTail(n int) []Entry
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 路径或属主为空白必须在登记前拒绝，不能占用受保护文件名额；超过 `MaxProtectedFiles` 的登记返回容量错误，已有条目不受影响。
2. 设置或清除属性只允许文件属主与 `admin` 执行，其他调用方一律返回权限错误；文件不存在时返回不存在错误。
3. 重复设置同一属性按幂等处理：返回值与属性值都不变，也不重复计入审计条目。
4. 不可变文件拒绝一切写入、截断、删除与改名，即使调用方是属主或管理员。
5. 只追加文件允许在末尾继续追加；在末尾之前落笔的写入必须拒绝，并给出明确的偏移错误。
6. 清除只追加属性后，普通写入、截断与删除恢复正常。
7. 同一硬链接的多个路径共享同一份属性：任一路径上设置或清除都会立刻反映到其他路径，不会产生第二份状态。
8. 同目录改名保留当前属性，旧路径立即失效；跨目录移动按目标目录重新评估，移动完成后不留原有属性。
9. 不可变目录对其下的删除与改名同样生效：目录被标记后，即使条目自身没有属性，也不能从该目录移除或改名。
10. `EvaluateBatch` 一次最多处理 `MaxBatchOps` 条操作；空批次返回空批错误，超限批次整批拒绝。任一条失败必须整批回滚，已成功的条目不得留在台账里。
11. 审计按发生顺序追加，只保留最近 `MaxAuditEntries` 条；`AuditTail` 返回从旧到新的尾部记录，数量不足时返回全部。
12. `Snapshot` 必须覆盖文件清单、属主、大小、inode 归属、属性与审计；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且不得破坏当前有效状态。

并发与原子约束：同一属性变更与其审计写入必须在一个临界区内完成；整批操作要么全部生效要么全部回退；容量判定与登记写入不可分离，不能靠无限追加绕过上限。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定路径写死结果。并发批量与重启恢复请自行构造场景核验，只做本地实现。
