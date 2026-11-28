# batch50-go-data-analysis-05

市场投放周报连续两周对不上账：各渠道归因金额加起来比转化总额少了七块，运营重跑一次又变成多出三块；同一个渠道在同一秒里被记了两次曝光，权重分母跟着变大，该渠道的份额凭空翻倍；一笔已经撤销的转化仍然出现在渠道窗口里，冲回记录还被下一笔转化复用。口径要求触点先裁剪再分配，金额按整数拆分且总额守恒，撤销与重复提交都要能复算。

请在模块 `gsb/batch50-go-data-analysis-05` 的 `attribution_window_allocator.go` 中完善 `AttributionWindowAllocator`，包名 `task`，测试经 `gsb/batch50-go-data-analysis-05` 导入，只允许使用标准库。

关键签名：

```go
NewAttributionWindowAllocator(limits Limits) *AttributionWindowAllocator
DefinePolicy(name string, p Policy) error
RecordTouch(t Touch) error
RecordConversion(c Conversion) (Allocation, error)
Allocate(conversionID string) (Allocation, error)
Void(conversionID, reason string) error
Window(channel string, from, to time.Time) (Amount, error)
Explain(conversionID string) (Trace, error)
SetLookback(d time.Duration) error
Channels() []string
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `DefinePolicy` 的名称空白返回 `ErrBlankPolicy`；归因口径只认首次触点、末次触点、线性与位置加权四种，其他取值返回 `ErrInvalidPolicy`；位置加权的首、中、末权重都必须为正，重名返回 `ErrPolicyExists`。
2. `RecordTouch` 的触点号或渠道为空白分别返回 `ErrBlankTouchID` 与 `ErrBlankChannel`；触点号重复返回 `ErrDuplicateTouch`；时间为零值返回 `ErrInvalidEvent`；渠道数与触点数超过 `Limits` 上限分别返回 `ErrChannelLimit` 与 `ErrTouchLimit`。
3. 触点只在转化时刻之前且不早于回看窗口下界时有效，窗口外的触点不参与分配；窗口按时间闭区间判断，恰好落在下界的触点仍然有效。
4. `SetLookback` 只接受正数且不超过 `Limits.MaxLookback`，否则返回 `ErrInvalidLookback`；没有单独设置时回看窗口等于上限。
5. `RecordConversion` 的转化号空白返回 `ErrBlankConversion`，金额非正返回 `ErrInvalidAmount`，策略不存在返回 `ErrUnknownPolicy`，窗口内没有可用触点返回 `ErrNoTouches`。
6. 同一转化号重复提交按幂等返回首次结果，渠道窗口不得因此翻倍；首次结果一直保留到该转化被撤销。
7. 分配按渠道整数份额计算，各部分之和必须等于转化金额；线性口径每个触点等权，首次与末次口径只给对应触点全额，位置加权按首、中、末权重拆分。
8. 同一渠道同一秒内的多个触点先去重再参与权重，重复触点不改变总权重分母，也不额外占用渠道份额。
9. 金额除不尽时余数按触点时间先后逐份补足，同一时刻按触点号稳定排序决定先后；同一输入重复计算必须得到完全相同的渠道分配。
10. `Void` 在转化不存在时返回 `ErrConversionNotFound`，原因为空白返回 `ErrBlankReason`；撤销把已分配金额从渠道窗口冲回，重复撤销返回 `ErrAlreadyVoided`。
11. `Window` 汇总某渠道在给定时间区间内的有效分配，已撤销的不计入；区间起点不早于终点返回 `ErrBadRange`；`Channels` 按字典序返回出现过的渠道。
12. 撤销后再提交同一转化号按新转化处理，旧的冲回记录不再复用；`Snapshot` 保存策略、触点、分配与撤销标记，`Restore` 整份替换，载荷损坏返回 `ErrBadSnapshot`；所有写入共用同一临界区。

硬约束：分配、冲回与窗口汇总必须原子可见，不允许出现只写了一半的渠道份额；触点数、渠道数与回看窗口长度都是硬上限，不能靠先收后截绕过；同一转化号的分配必须幂等，同一批触点的余数顺序必须稳定。

验收：在包目录执行 `go test ./...`，现有 15 条用例应全部通过；不得修改用例、跳过用例或按固定金额写死结果；并发提交与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch50-go-data-analysis-05`，包名 `task`，实现文件 `attribution_window_allocator.go`，测试文件位于 `tests/test_attribution_window_allocator_test.go`。
