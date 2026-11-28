周三凌晨运维做了一次公钥收敛，把一批运维账号的授权条目从旧跳板机迁到新堡垒机。迁移后监控出现两种相反的告警：一部分本该只能跑备份脚本的账号拿到了交互 shell，另一部分源地址明明在允许网段内却被全部拒绝。回滚脚本还被同事重跑了一次，同一把公钥在策略里出现两条记录，紧接着的热加载又把整份策略清空，值班同事只能逐台手工补条目。请在模块 `gsb/batch50-go-safety-sys-01` 的 `authorized_keys_policy.go` 中完善 `AuthorizedKeysPolicy`，包名 `task`，测试经 `gsb/batch50-go-safety-sys-01` 导入。

关键签名：

```go
NewAuthorizedKeysPolicy(cfg PolicyConfig) *AuthorizedKeysPolicy
ParseLine(line string) (KeyEntry, error)
Compile(entries []KeyEntry) (Policy, error)
Authorize(fingerprint, sourceAddr, command string) (Decision, error)
OptionsFor(fingerprint string) (Options, error)
CheckSource(fingerprint, sourceAddr string) error
Revoke(fingerprint string) error
Reload(entries []KeyEntry) error
Snapshot() ([]byte, error)
Restore(data []byte) error
Entries() []KeyEntry
Count() int
```

处理口径：

1. 空行或全空白行返回 `ErrEmptyLine`；带选项但缺少密钥类型或密钥材料的行返回 `ErrMalformedEntry`，不能当注释静默跳过。
2. 解析按空白切出选项段、密钥类型、Base64 材料与注释，选项段内的逗号只有在双引号外才算分隔；`Options` 按出现顺序保留每段原文，指纹取密钥材料字节的 SHA-256 小写十六进制。
3. `Compile` 以指纹为唯一键重建索引，条目数为零、超过 `MaxEntries`、单条选项数超过 `MaxOptions`、强制命令长度超过 `MaxCommandLen` 时整份拒绝并返回对应错误，不允许截断后放行。
4. 同一指纹重复出现返回 `ErrDuplicateKey`，既有条目、顺序和计数都不被覆盖；`Count` 与 `Entries` 必须与编译结果一致。
5. `Authorize` 遇到未编译的指纹返回 `ErrUnknownKey`；来源地址不落在 `from` 的地址或 CIDR 列表内返回 `ErrSourceDenied`，判为拒绝而不是放行。来源地址先归一化再匹配，IPv4 映射的 IPv6 地址按 IPv4 参与比较。
6. 条目带 `command=` 时请求命令必须完全一致才放行，不一致返回 `ErrCommandDenied`；放行时 `Decision.Command` 回填强制命令。
7. `OptionsFor` 返回生效能力，`no-pty`、`no-agent-forwarding`、`no-x11-forwarding`、`no-port-forwarding`、`permitopen`、`permitlisten` 与 `command` 逐项落到返回值，未出现的选项保持零值。
8. 同一公钥存在多条记录时按能力交集合并：任一记录关闭的能力合并后仍关闭，`from` 取交集，强制命令不一致时该指纹整体拒绝。
9. 出现无法识别的选项名时整条条目必须拒绝并返回 `ErrUnknownOption`，不能忽略该项后按剩余选项放行。
10. `restrict` 建立最严基线，此后写 `permitopen` 只放行对应端口转发，其余能力继续保持关闭；显式 `permit*` 不得反向打开 `restrict` 关掉的能力。
11. `Revoke` 只移除指定指纹，不存在时返回 `ErrKeyNotFound`，其余条目与计数不受影响；`Reload` 整份替换，校验失败时保留原策略。
12. `Snapshot` 覆盖条目、指纹索引与配置上限，`Restore` 整份替换，损坏数据返回 `ErrBadSnapshot` 且不破坏当前策略。

并发与原子约束：`Authorize`、`OptionsFor` 与 `Reload`、`Revoke` 会并发发生，读方只能看到整份旧策略或整份新策略，不能读到一半旧一半新；上限检查与索引写入要在同一个临界区完成。容量约束同时覆盖条目数、单条选项数与强制命令长度，超限一律拒绝，不能先收下再裁剪。快照恢复必须全成或全不成。

验收：在包目录执行 `go test ./...`，现有 15 条用例全部通过；不得修改测试、跳过用例或按固定指纹与地址写死结果。并发加载与重启恢复请自行构造场景核验，只做本地实现。
