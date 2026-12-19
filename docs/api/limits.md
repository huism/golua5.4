# 资源预算与受限模式

> 嵌入 API 指南之四。口径基准：ADR-0010（SEC-001/002/003）、
> docs/compatibility/security.md（预算/能力矩阵 + 消息登记 + 口径/豁免）。
> 可运行示例：`examples/sandbox`（能力裁剪全类探针）、
> `cmd/lua --sandbox`（CLI 策展姿态）。

## 双模式（ADR-0010）

- **默认兼容模式**：不配置任何选项——每个预算门为一次可预测分支，
  栈/C 调用上限为官方常量镜像（LUAI_MAXSTACK = 1,000,000、
  LUAI_MAXCCALLS = 200）；能力策略 nil（各门一次 nil 检查）。开销经
  实测在基线噪声带内（security.md «性能记录»）。
- **受限模式**：`WithLimits` / `WithContext` / `WithCapabilities` 在
  NewState 时安装于主线程，任何用户代码运行前生效；协程经 newState
  继承（组属性）。开销 = 执行本身：约 1.5-1.8 ns/分派（fib +6.5%、
  loop +19%、table +12% vs 默认）。

## WithLimits 字段表

| 字段 | 类型 | 语义 | 持续性 |
|---|---|---|---|
| `InstructionBudget` | int64 | VM 分派倒计时（组共享；N = 恰好 N 次分派） | **持续** |
| `MemoryBudget` | int64 | 累计逻辑记账（ADR-0004 估算口径；从不减少——GC 回收不恢复容量） | **持续** |
| `MaxStringLen` | int64 | 单字符串上限（lexer token + 构造结果门：concat/rep/format/gsub） | 无状态 |
| `MaxTableNodes` | int64 | 单表逻辑节点总量（array+hash；增长检查点在分配之前） | 无状态 |
| `MaxChunkSize` | int64 | 源/字节码大小（全部 load 入口；as-read 口径） | 无状态 |
| `MaxParseDepth` | int | 解析嵌套深度（0 = 官方默认臂 "C stack overflow"） | 无状态 |
| `PatternBudget` | int64 | matcher 步数（整库操作共享一个预算） | 无状态 |
| `MaxCoroutines` | int | 活动协程数（创建入口门控；槽释放转移全钉） | 组共享计数 |
| `MaxStackSlots` | int | 每线程栈槽（0 = 官方镜像 1,000,000；最小 BasicStackSize） | 逐线程 |
| `MaxCCalls` | int | C 调用链深度（0 = 官方镜像 200；含 Go 栈溢出守卫） | 逐线程 |

**0 = 关（默认）；负值 = NewState panic**（选项面无法返回错误，友好
消息含选项名与字段）。`WithContext(ctx)` 与指令预算配对（ADR-0010）：
取消经组共享中断单元映射为运行错误，`errors.Is(err, context.Canceled)`
贯穿公开 `*Error` 边界；不强杀 goroutine。

**持续性分档**：指令倒计时与内存计数器持续——耗尽错误可被 pcall 捕获
但下一检查点再触发，捕获不能恢复执行容量（需要更多工作的宿主应铸造
新 State）；其余五项为无状态上限（逐次构造/操作/对象）。

## WithCapabilities（SEC-003 能力裁剪）

**存在性激活面**：无 `WithCapabilities` = 官方兼容默认（全库全路径可用）；
`WithCapabilities(lua.Capabilities{})` 零值 = 面激活 + ADR 默认姿态
（进程启动**关**、env 读取允许、无 jail、无裁剪）。

| 字段 | 语义 |
|---|---|
| `DisabledLibs` | 整库禁用，限 io/os/debug/package——stub 表逐字段 raise；package 禁用连带 require 全局 stub |
| `DisabledFuncs` | 按函数禁用，"<lib>.<fn>" 限定名（base 库为 "_G.<fn>"）——构造器 stub 或调用时门 |
| `FileRoots` | 路径 jail：Abs（相对按 cwd）+ Clean + 分隔符边界前缀；拒绝为固定消息（不回显路径）；Abs 失败 fail closed |
| `AllowProcessSpawn` | os.execute/io.popen——默认关，显式 true 重开 |
| `DisableEnvRead` | os.getenv 读取关 |

豁免族（tmpfile/tmpname、stdin 臂、package.path 引导 LUA_PATH、Go
natives/宿主 API）与平台 caveat（Windows 字节精确、symlink 不解析）
登记于 security.md «SEC-003 口径与豁免登记»。

## 错误消息

预算与能力消息为 golua54 自有扩展表面（官方无对应机制可镜像），逐条
登记（措辞、装饰口径、类型化 cause）于 security.md «错误消息登记»：
`instruction budget exhausted`、`memory budget exhausted`、`string
length budget exhausted`、`table capacity budget exhausted`、`chunk
size budget exhausted`、`parse depth budget exhausted`、`pattern
complexity budget exhausted`、`too many active coroutines`、
`capability disabled: <name>`、`file access outside capability roots`。
类型化 cause 经 ADR-0008 通道：`errors.As` 达 `*runtime.BudgetError`
（kind/上限值）与 `*runtime.CapabilityError`（kind/name）——表增长通道
仅消息（登记偏差）。

## CLI --sandbox（cmd/lua/sandbox.go 策展常量）

指令 1 亿分派 / 内存 256 MiB / 字符串 16 MiB / 表 4M 节点 / chunk
4 MiB / pattern 1000 万步 / 协程 64；io/os/debug/package 关 +
_G.dofile/_G.loadfile 裁剪 + env 关 + 进程启动关。usage 块保持逐字
官方——选项登记于 SECURITY.md（bad-option 差分钉字节）。

## 边界（ADR-0010，不得夸大）

这些是**进程内预算**，不是 OS 隔离。严格隔离 = 独立进程 + OS 级保护；
Lua 管理内存预算不是 Go 进程硬内存限制；Go natives 不受指令预算约束；
禁用部分库 ≠ 完整沙箱；原生 C 动态扩展加载恒返回明确错误（KI-001）。