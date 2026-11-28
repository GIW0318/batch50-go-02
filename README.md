生产集群混跑 amd64 与 arm64 节点，一次发布后边缘节点上的服务起不来：镜像仓库里明明有对应条目，节点却拉到了另一套架构的层，运行时报可执行格式错误；发布同学把摘要钉回上一版，重启后同一摘要又被解析成了别的平台条目，两个节点上跑的不是同一份镜像。更麻烦的是清单里新增的变体条目把老节点挤掉，声明过的回退链没有生效，仓库返回的解析结果在并发请求下前后不一致。请在模块 `gsb/batch50-go-infra-cloud2-05` 的 `platform_image_matcher.go` 中完善 `PlatformImageMatcher`（包名 `task`，测试经 `gsb/batch50-go-infra-cloud2-05` 导入），把平台筛选、回退与摘要核对收成一套可核对的实现。

关键签名：

```go
NewPlatformImageMatcher(limits MatcherLimits) *PlatformImageMatcher
AddManifest(manifest Manifest) error
Match(platform Platform) (Entry, error)
Rank(platform Platform) ([]Entry, error)
SetFallbackChain(chain []Platform) error
Fallback(platform Platform) (Entry, error)
Pin(digest string, platform Platform) error
Verify(digest string) error
Resolve(ref string) (Entry, error)
Count() int
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. `AddManifest` 拒绝空白引用、空条目清单与重复引用，分别返回 `ErrBlankRef`、`ErrInvalidPlatform` 与 `ErrDuplicateRef`；清单数或条目数超过上限返回 `ErrMatcherLimit`，被拒绝的清单不得占用配额。
2. 条目的操作系统、架构、变体三者与目标完全一致才算候选；目标平台缺少操作系统或架构时返回 `ErrInvalidPlatform`。
3. 候选按内核版本从高到低排序，同版本按摘要字典序升序决定先后；`Match` 取排在最前的一条，`Rank` 返回完整候选顺序。
4. 目标声明了最低内核版本时，条目内核版本低于要求不得入选；条目未声明版本而目标要求了最低版本时按不满足处理。
5. 没有任何候选时 `Match` 返回 `ErrNoMatch`，不做隐式降级；降级只走 `SetFallbackChain` 显式声明的链。
6. `SetFallbackChain` 拒绝空链、字段不完整的平台与重复的平台三元组，成功调用整份替换旧链。
7. `Fallback` 先按精确匹配取条目，取不到时按声明链顺序逐项尝试，链走完仍无匹配返回 `ErrNoMatch`。
8. 架构变体不匹配时只有显式声明了回退链才允许降级，未声明链的调用方直接拿到 `ErrNoMatch`。
9. `Pin` 把摘要钉扎到指定平台，之后同一平台的 `Match` 必须返回被钉扎的条目，不得漂移到排序更高的其它条目；钉扎未知摘要返回 `ErrUnknownDigest`。
10. 同一摘要出现在多个条目时只计一次并复用解析结果；`Verify` 对已登记摘要返回空错误，未知摘要返回 `ErrUnknownDigest`；`Resolve` 按引用返回单一条目，引用没有条目返回 `ErrNoMatch`。
11. `Snapshot` 覆盖清单条目、回退链与钉扎；`Restore` 整份替换，损坏快照返回 `ErrBadSnapshot` 且保持当前状态；`Count` 返回已登记的条目总数。

并发与容量约束：`Match`、`Rank` 与 `Resolve` 会被多个拉取协程同时调用，解析结果必须一致且不得看到登记到一半的清单；清单数、条目数是硬上限，超限按错误处理而不是覆盖旧清单。

验收时在包目录执行 `go test ./...`，现有测试应全部通过；不得修改测试、跳过用例或按固定摘要写死结果。并发解析与重启恢复请自行构造场景核验，只做本地实现。
