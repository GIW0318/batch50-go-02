客户资料采集表单改版后，RPA 填写流程出现字段先后错乱：依赖地区才能显示的城市字段先被提交，隐藏的字段仍被要求必填，只读的编号被前端写成了空值；同一份资料重复提交时级联重算把已填内容清空，客服收到的资料里同一字段还出现两个值。定位到模块 `gsb/batch50-go-data-crawl2-05` 的 `form_fill_planner.go`，类型 `FormFillPlanner`，包名 `task`，请把字段声明、可见性、填写顺序与校验收成一份可快照恢复的填写计划。

关键签名：

```go
NewFormFillPlanner() *FormFillPlanner
Declare(spec FieldSpec) error
SetValue(name, value string) error
Fill(values map[string]string) (FillResult, error)
Order() ([]string, error)
Visible() []string
Validate() error
Reset() error
Value(name string) (FieldState, bool)
Changed() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 字段名为空白、依赖名为空白返回 ErrInvalidField；重名字段返回 ErrDuplicateField；字段总数超过 512 返回 ErrFieldLimit，被拒绝的声明不得占用名额。
2. 依赖允许前向声明，Order 解析时依赖不存在返回 ErrUnknownDependency；形成环返回 ErrDependencyCycle 并报告环上字段，只报告最小环。
3. Order 返回全部字段的拓扑序，依赖排在前面；同层字段按字段名升序排列，结果稳定，不依赖 map 遍历。
4. 根字段始终可见；依赖字段只有全部依赖都可见且值非空时才可见；Visible 按 Order 顺序返回当前可见字段。
5. 依赖字段被隐藏后，其下游字段一并隐藏，但保留原值，不得因为隐藏而清空已填写内容。
6. SetValue 遇到未知字段返回 ErrUnknownField，隐藏字段返回 ErrFieldHidden，只读字段返回 ErrReadOnlyField，被拒绝的写入不得留下部分状态。
7. 重复写入相同值幂等：值不变、不追加变更记录、不触发下游重算；写入不同值只记一次变更，保留最后一次的值。
8. Fill 按拓扑序应用一批值，返回实际应用与跳过的字段；未知字段整批拒绝；同一批里先应用的值可以打开后续依赖字段的可见性。
9. Validate 对可见且必填的空值返回 ErrRequiredMissing；隐藏字段退出必填校验，不得因为保留的原值而报错。
10. 只读字段只能由联动回填，回填绕过必填校验但计入变更记录；直接写只读字段仍按 ErrReadOnlyField 拒绝。
11. Reset 清空值、填写标记与变更记录，保留字段声明；恢复后字段可见性与声明顺序必须与快照时刻一致。
12. Snapshot 覆盖字段声明、当前值、填写标记与变更记录；Restore 整份替换，损坏内容返回 ErrBadSnapshot 且不破坏当前计划。

并发与原子：多个填写协程同时 SetValue、Fill、Visible 时，可见性重算与值写入必须在同一个临界区完成，读方不能看到半更新的表单；快照只能看到完整旧态或完整新态，恢复失败必须保留原计划。

幂等与容量：同值写入不得重复记录变更，变更记录按首次变更顺序去重并保留最近 256 条；字段总数按配置硬顶，超限拒绝而不是静默丢弃。

验收时在包目录执行 `go test ./...`，15 条用例全部通过；不得修改测试、跳过用例或按固定字段名写死结果。并发与重启恢复请自行构造场景核验，只做本地实现。
