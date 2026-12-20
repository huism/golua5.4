# 资源限制与安全

> **边界声明**（与 README / SECURITY.md 一致）：「禁用几个库」不等于
> 完整沙箱；资源限制与能力裁剪是进程内防御，不是隔离。设计决策见
> [ADR-0010](../../adr/ADR-0010-security-resource-limits.md)；实测开销
> 与回归带见 [docs/compatibility/security.md](../../compatibility/security.md)。

## 资源预算：WithLimits

`lua.NewState(lua.WithLimits(lua.Limits{...}))`——十字段（口径与
`lua/limits.go` 字段注释一一对应）：

| 字段 | 类型 | 口径 | 默认 |
|---|---|---|---|
| InstructionBudget | int64 | VM 指令派发总预算；耗尽为**持续性**——pcall 可捕获但后续指令再触发；error 携带 `*runtime.BudgetError` 类型化 cause | 0 = 关 |
| MaxStackSlots | int | 单线程栈槽上限（官方 LUAI_MAXSTACK 口径，默认 1,000,000）；错误 "stack overflow" | 0 = 官方默认 |
| MaxCCalls | int | 嵌套不可 yield C 调用链深度（官方 LUAI_MAXCCALLS 口径，默认 200）；错误 "C stack overflow" | 0 = 官方默认 |
| MaxCoroutines | int | 组内存活协程上限；错误 "too many active coroutines"（门控创建，不门控循环） | 0 = 不限 |
| MemoryBudget | int64 | 组 Lua 管理累计分配字节；持续性；错误 "memory budget exhausted" | 0 = 关 |
| MaxStringLen | int64 | 单次字符串构造字节上限（每次构造无状态）；错误 "string length budget exhausted" | 0 = 关 |
| MaxTableNodes | int64 | 单表节点上限（array+hash 逻辑和）；错误 "table capacity budget exhausted"（表保持原状、可捕获） | 0 = 关 |
| MaxChunkSize | int64 | 单次加载源码/字节码字节上限；返回官方 nil+message 形态（绝不产 Go error） | 0 = 关 |
| MaxParseDepth | int | 解析器递归深度；0 = 官方默认（裸 "C stack overflow"）；配置后超限产 "parse depth budget exhausted"（golua54 扩展） | 0 = 官方默认 |
| PatternBudget | int64 | 每库级操作模式匹配步数预算（find/match/gsub/gmatch 整操作，含 gmatch 迭代）；错误 "pattern complexity budget exhausted"；字面量 find 豁免 | 0 = 关 |

**负值字段在 NewState 时 panic**（程序员错误应炸在构造期）。Limits
可与 `WithContext` / IO 选项组合。

## 取消：WithContext

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
L := lua.NewState(lua.WithContext(ctx))
```

ctx 取消/截止把运行中的求值中止为 error；`errors.Is` 可穿透错误边界；
与 InstructionBudget 组合时充当协作取消通道（ADR-0010 组合口径）。

## 能力裁剪：WithCapabilities

五字段（`lua/capabilities.go` 注释为口径）：

| 字段 | 类型 | 口径 |
|---|---|---|
| DisabledLibs | []string | 仅 io/os/debug/package 可整库裁剪；被禁库的全局变为 raising stub 表（官方派发表口径）；显式打开被禁库 = 宿主错误；未知条目 = panic |
| DisabledFuncs | []string | `"<lib>.<fn>"` 限定名；核心库不可裁（点名 panic）；被禁函数 raise "capability disabled: \<lib\>.\<fn\>"；显式条目优先于整库条目；os.execute/io.popen 受 AllowProcessSpawn 门控、os.getenv 受 DisableEnvRead 门控 |
| FileRoots | []string | 路径牢笼：路径参数须落于根内（字节级精确比较；Windows 大小写不敏感注意已登记）；io.tmpfile/os.tmpname 与 loadfile/dofile 的 stdin 臂豁免；空 = 不设牢笼 |
| AllowProcessSpawn | bool | opt-in 放行 os.execute/io.popen；默认关（裁剪姿态） |
| DisableEnvRead | bool | opt-out 禁用 os.getenv；默认允许 |

## CLI：--sandbox

`lua --sandbox` 安装 curated 严格姿态（golua54 特有选项；官方 usage
不含此项）。见 [SECURITY.md](../../../SECURITY.md)。

## 深入阅读

- `go run ./examples/sandbox`、`go run ./examples/limits`、
  `go run ./examples/context`（全类探针，自验证）。
- 中文详解：[docs/api/limits.md](../../api/limits.md)（字段表与持续性
  分类）。
- [ADR-0010](../../adr/ADR-0010-security-resource-limits.md)（设计
  决策）、[SECURITY.md](../../../SECURITY.md)（威胁模型）、
  [docs/compatibility/security.md](../../compatibility/security.md)
  （实测开销）。