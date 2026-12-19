# 安全/资源限制兼容矩阵（Lua 5.4.9 基准）

SEC 阶段专矩阵（SEC-001 资源限制 A / SEC-002 资源限制 B / SEC-003 能力
裁剪）。状态图例：✅ 已实现且有测试证据 | 🚧 开发中 | ❌ 明确不支持
（边界）。证据列记录测试/commit 依据；无证据不得标 ✅。

官方基准事实（核实记录）：官方 Lua 5.4.9 **没有任何预算机制**——无指令
计数、无执行时间预算、无协程数上限、无库裁剪面。官方仅有的相关表面是
两个编译期常量：LUAI_MAXSTACK = 1,000,000（luaconf.h:749）与
LUAI_MAXCCALLS = 200（llimits.h:255），golua54 将其镜像为默认值。因此
本矩阵的「官方对照面」一栏对多数预算项为「无」——受限模式是 golua54
的扩展表面，不是官方行为的偏离；默认模式则逐项镜像官方常量与语义。

## 双模式声明（ADR-0010）

- **默认兼容模式**：不配置任何预算（`lua.NewState()` 无 WithLimits）。
  每个预算门为一次可预测分支（VM 分派循环经可内联的 `HasBudget` 字段
  测试门控计数调用）；栈/C 调用上限为官方常量。开销记录见
  tests/benchmark/vm_bench_test.go（commit 1dd5b8c）：三个 VM 负载
  与干净 main 基线噪声带内一致（fib 7.41 vs 7.31 ms 均值、loop 3.61 vs
  3.77、table 8.73 vs 8.70，count=3）。
- **受限模式**：`lua.WithLimits(lua.Limits{...})` 在 NewState 时安装于
  主线程，任何用户代码运行前生效；协程经 newState 继承（组属性：指令
  倒计时与活动协程计数为组共享，栈/C 调用上限逐线程）。开销 = 执行
  本身：约 1.5-1.8 ns/分派（fib +6.5%、loop +19%、table +12% vs 默认）。

## 预算表面矩阵（SEC-001）

| 预算项 | 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|---|
| 指令数 | 无（官方无指令预算） | `Limits.InstructionBudget`——VM 分派边界计数（组共享倒计时；N = 恰好 N 次分派；**持续性**：耗尽错误可被 pcall 捕获但下一检查点再触发，捕获不能恢复执行容量） | ✅ | runtime budget_test 倒计时边界/持续性/组共享；lua limits_test 触发/不触发/边界/恶意脚本；da38b9d + 24775b7 |
| 执行时间 | 无（官方无 deadline） | `WithContext` deadline + 指令计数协作取消（ADR-0010 配对；API-003 已有中断机制 + SEC-001 预算单元，同一指令边界轮询，先到者拥有运行） | ✅ | lua limits_test ContextDeadlineAbort + LimitsWithContextCombo 双向；da38b9d |
| 栈/帧深度 | LUAI_MAXSTACK = 1,000,000（编译期） | `Limits.MaxStackSlots`（默认镜像官方常量）——growStack 按线程上限钳制，错误栈余量随上限（cap+200）；帧深度经槽预算约束；最小上限 = BasicStackSize（40 = 2×MinStack，低于即 panic——出生栈即超限会走 err-err 臂而非官方 "stack overflow"） | ✅ | runtime TestStackCapCeiling 五臂；lua TestStackSlotsOverflow/WithinCap（恶意深递归预算内终止）；da38b9d + 24775b7 |
| C 调用链 | LUAI_MAXCCALLS = 200（编译期） | `Limits.MaxCCalls`——checkCStack/ccall/resume 链三门读配置深度；泄漏臂随上限缩放 `max(limit/10*11, limit)`（官方 220@200；小上限下 /10*11 下溢为 0，以 cap 兜底）；Go 栈溢出守卫（native→Lua→native 递归） | ✅ | runtime TestCCallsCapCeiling（默认臂 + 小上限臂）；lua TestCCallsOverflow（resume 链）；da38b9d |
| 协程数 | 无（官方 lua_newthread 无上限；GC 回收无锚线程——g03/f13 golden） | `Limits.MaxCoroutines`——创建入口门控（cocreate + CreateThread，先检查后占槽）；槽释放转移全钉：正常完成/error 死亡/close/GC 清扫（sweepOnDead）；**门控创建而非循环**——pcall 包裹的创建炸弹需指令预算终止旋转（组合故事有测试） | ✅ | runtime TestCoroutineSlotLifecycle（含幂等释放）；lua TestCoroutinesCap 六子测 + TestCoroutinesBomb；da38b9d + 24775b7 |
| Lua 内存/字符串/表容量/chunk 大小/解析深度/pattern 复杂度 | 无 | SEC-002 计划（ADR-0004 统计口径） | 🚧 | TASKS SEC-002 |
| 能力裁剪（io/os/debug/package、路径白名单、进程启动、环境变量） | 无 | SEC-003 计划 | 🚧 | TASKS SEC-003 |

## 错误消息登记

| 消息 | 来源 | 装饰口径 | 官方对照 |
|---|---|---|---|
| `instruction budget exhausted` | golua54 自有（官方无预算机制可镜像） | raiseInterrupt 帧装饰臂（官方 chunk:line 口径经 addInfo）；类型化 cause `*runtime.BudgetError{Kind, Limit}` 经 ADR-0008 通道（errors.As 达上限值） | 无对照——登记为扩展表面 |
| `too many active coroutines` | golua54 自有（lcorolib 消息房屋风格） | raiseRunError 口径（创建帧 chunk:line） | 无对照——官方创建无上限 |
| `stack overflow` | 官方消息保留（LUAI_MAXSTACK 只改值不改语义） | 官方装饰不变（raiseRunError，isLua 臂） | 官方同消息同口径 |
| `C stack overflow` | 官方消息保留（LUAI_MAXCCALLS） | 官方装饰不变 | 官方同消息同口径 |
| `error in error handling` | 官方泄漏口径保留 | 官方 luaD_errerr 口径（裸形，不经 errfunc） | 官方同消息；阈值随配置上限缩放（见上） |
| `too many arguments to resume` / `too many results to resume` | 官方字面量保留（lcorolib.c:33-40） | 失败为返回值形（false + 消息），从不 raise | 官方同字面量；golua54 CheckStack 按需增长、越配置上限才失败——小上限下双臂诚实可达（COR-008 耗尽夹具 958585c） |

负值/最小上限契约：`WithLimits` 负字段在 NewState panic（选项面无法返回
错误，友好消息含选项名）；`ApplyLimits` 防御性同契约（含
MaxStackSlots < BasicStackSize panic）。

## 边界声明（ADR-0010，SEC-003 文档审查锚点）

- 这些是**进程内预算**，不是 OS 隔离。严格隔离 = 独立进程 + OS 级保护；
  golua54 不提供隔离原语。
- Lua 管理内存预算（SEC-002 计划）约束 Lua 层，不是 Go runtime 自身消耗
  的硬限制。
- Go native 函数不受指令预算约束（宿主管理 Go 侧；WithContext 的取消经
  native 调用契约运行——precallC 返回点轮询）。
- 禁用部分库 ≠ 完整沙箱（SEC-003 能力裁剪的边界声明，README/SECURITY.md
  同口径）。
- 原生 C 动态扩展加载恒返回明确错误（KI-001 边界，不得伪造成功）。

## 性能记录（SEC-001 近零验证）

负载分派计数（二分探针实测，非假设）：fib(22) = 315,222、
sumloop(200000) = 400,010、tabloop(100000) = 600,015。

| 负载 | 默认模式（预算门关） | 基线（干净 main f99747c） | 受限模式（预算开） |
|---|---|---|---|
| VMFib | 7.41 ms 均值 | 7.31 ms 均值（噪声带内） | 7.89 ms（+6.5%） |
| VMLoop | 3.61 ms 均值 | 3.77 ms 均值（噪声带内） | 4.31 ms（+19%） |
| VMTable | 8.73 ms 均值 | 8.70 ms 均值（噪声带内） | 9.79 ms（+12%） |

首版门直接调用不可内联的 CheckBudget（+4-5%，与分派数成比例）；可内联
HasBudget 测试拆分后默认模式回到基线噪声带——ADR-0010 近零承诺成立。
条件：AMD Ryzen 7 9800X3D / WSL2 / count=3 / 默认 benchtime（1dd5b8c；
Phase 12 将复测并记录回归带）。