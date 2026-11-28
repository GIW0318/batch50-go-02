运营后台的富文本公告上线后，安全组在一条活动页里发现了外链脚本：编辑器允许 `a` 标签却没校验协议，`javascript:` 链接被原样输出；另一条公告里同一个 `class` 属性写了两遍，第二遍带着事件处理属性一起输出；还有一条嵌套了十几层 `div` 的排版，清洗后页面结构被整体压平，样式全部错位。落点是模块 `gsb/batch50-go-safety-other2-04` 的 `html_sanitizer.go`，包名 `task`，类型 `HtmlSanitizer`，需要把富文本标签白名单、属性协议校验与嵌套深度预算收紧。

接口保持：

```go
NewHtmlSanitizer(policy SanitizerPolicy) *HtmlSanitizer
AllowTag(name string, attrs []string) error
AllowedTags() []string
TagAttrs(name string) ([]string, bool)
Sanitize(input string) (SanitizeResult, error)
Parse(input string) ([]Node, error)
Render(nodes []Node) string
ValidateAttr(tag, attr, value string) error
NormalizeAttr(name string) string
EscapeText(text string) string
Depth(input string) (int, error)
SetDepthBudget(depth int) error
Policy() SanitizerPolicy
Stats() SanitizerStats
Snapshot() ([]byte, error)
Restore(data []byte) error
```

要落实的判断：

一、`AllowTag` 遇到空白标签名返回 `ErrBlankTag`；标签名与属性名统一转小写，属性去重后按字典序保存；以 `on` 开头的事件属性不允许登记，遇到时返回 `ErrEventAttribute`，拒绝后不得留下半个标签。

二、`AllowedTags` 与 `TagAttrs` 返回副本，标签按字典序、属性按字典序排列；调用方改动返回切片不影响内部状态。

三、`Parse` 把输入拆成标签节点与文本节点，文本节点逐字节保留，`&amp;amp;` 这类实体既不解码也不重新编码；节点按出现顺序返回。

四、`Sanitize` 保留白名单标签与白名单属性，输出格式为 `<name attr="value">`，属性按名字升序，没有属性时输出 `<name>`；属性名统一转小写后再比较。

五、事件属性一律剥离并计入已剥离属性，未列出的属性同样剥离；`href` 与 `src` 只认 `http`、`https`、`mailto`（仅 `href`）以及以 `/` 或 `#` 开头的相对地址，`javascript:`、`data:` 返回 `ErrBadProtocol`。

六、未登记标签丢掉标签本身、保留其文本内容；文本模式为真时未登记标签整体转义为普通文本，自闭合的脚本类标签同样按文本转义而不是直接删除。

七、同名属性重复出现时只保留第一个，后续值既不输出也不参与协议校验。

八、嵌套深度超过 `MaxDepth` 的部分整体截断并置 `Truncated`，截断后保留的层数等于预算；嵌套深度刚好等于预算时保留，只有超过才截断。

九、未闭合标签按栈补齐，多余的闭合标签丢弃；输出长度超过 `MaxOutputLen` 返回 `ErrOutputTooLong` 而不是截断；单个标签的属性数超过 `MaxAttrsPerTag` 返回 `ErrTooManyAttrs`。

十、重复清洗同一输入必须得到逐字节相同的输出，第二次清洗不得再剥离任何标签或属性。

十一、`SetDepthBudget` 传入小于一的值返回 `ErrBadPolicy`；`Snapshot` 覆盖白名单与各项预算，`Restore` 整份替换，坏数据返回 `ErrBadSnapshot` 且不破坏当前状态。

硬约束：同一份输入的清洗结果必须幂等且与调用顺序无关；输出长度、单标签属性数与嵌套深度都是硬顶，超限按错误或截断处理，不得静默放大；白名单与预算的快照必须整体一致，恢复期间对外只看到一份完整策略。

验收：在包目录执行 `go test ./...`，现有 15 条用例必须全过；不得修改测试、跳过用例或按固定标识写死结果；重复清洗与快照恢复请自行构造场景核验，只做本地实现。

## 运行方式

在模块目录执行：

```
go test ./... -count=1
```

模块路径 `gsb/batch50-go-safety-other2-04`，包名 `task`，实现文件 `html_sanitizer.go`，测试位于 `tests/test_html_sanitizer_test.go`。
