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
  测试门控计数调用）；栈/C 调用上限为官方常量。SEC-002 上限同纪律：
  零值 = 关，各门（lexer/parser/pattern/VM/stdlib/loader）均为一次
  上限字段测试分支。开销记录见
  tests/benchmark/vm_bench_test.go（commit 1dd5b8c）：三个 VM 负载
  与干净 main 基线噪声带内一致（fib 7.41 vs 7.31 ms 均值、loop 3.61 vs
  3.77、table 8.73 vs 8.70，count=3）；SEC-002 受限开销 Phase 12 复测。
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
| Lua 内存/字符串/表容量/chunk 大小/解析深度/pattern 复杂度 | 无 | SEC-002 六项预算——逐项登记见 «预算表面矩阵（SEC-002）» | ✅ | 767684a + fca05b4 + 037f855 + 1fd8c9e + fd5aeaf |
| 能力裁剪（io/os/debug/package、路径白名单、进程启动、环境变量） | 无 | SEC-003 计划 | 🚧 | TASKS SEC-003 |

## 预算表面矩阵（SEC-002）

六项均为 golua54 扩展表面（官方无任何预算机制；默认模式全部 idle——
零值 = 关）。**持续性分档**：内存计数器与指令倒计时为**持续性**预算
（组共享、单调不减、pcall 捕获不能恢复容量，耗尽后下一次探测即再触发）；
其余五项为**无状态**上限（逐次构造/逐次操作/逐对象，从不累计）。

| 预算项 | 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|---|
| Lua 内存 | 无（分配为运行时内存驱动，无计数器） | `Limits.MemoryBudget`——累计逻辑记账（ADR-0004 口径：估算对象大小，SizeObjectBase = 104 + 字段扩展）。计费点：Link 事件（eager：table join/wrap、upvalue 出生、userdata、thread；lazy-net：收集器首次标记遍历计费）+ 表增长增量；从不减少——GC 回收不能恢复容量。检查点投影（拒绝先于变更）：VM 表/闭包出生（OP_NEWTABLE 投影 EmptyGCSize；OP_CLOSURE 以 HasOpenUpvalue 搜索数 fresh upvalue——闭包惰性计费但 upvalue 出生 eager，估计 = 104 + 56 + nUp×8 + nNew×104）、字符串构造（VM concat 总长 join 前、rep/format/gsub builder 门）、线程出生（估计 1544 = 104 + 160 + 40×32）。类型化 cause `*runtime.BudgetError` 经 ADR-0008 通道；**表增长通道仅消息**（登记见下） | ✅ | runtime/vm/stdlib budget_sec002_test + lua limits_test 分配炸弹；767684a + 037f855 + 1fd8c9e |
| 字符串长度 | 无（"string length overflow" 仅 MAX_SIZE 内部防御，实践不可达——KI-021） | `Limits.MaxStringLen`——双表面：① lexer 字符串 token 完成处（解码后内容口径——转义/长字符串归一值，非原始 span；注释豁免——内容非字符串值）；② 构造结果门（VM concat 总长、rep/format/gsub——分配前/ builder 边界）。无状态（逐次构造）；派生豁免：sub 结果 ≤ subject、tostring 数值转换有界——不能超出界定其来源的上限 | ✅ | lexer stringcap_test（短/长/级别/注释/转义）+ vm concat 门 + stdlib string budget_test + lua 电池（5000B 字面量/concat 炸弹）；fca05b4 + 037f855 + 1fd8c9e |
| 表容量 | 无（hash 部分 Go map 承载——运行时内存驱动，MAXHBITS 防御不可达——KI-014）；数组部分官方 MAXASIZE 口径镜像为 maxArrayCap = 2^24（无条件先触发——登记次序边界） | `Limits.MaxTableNodes`——逻辑总量 len(array) + len(hash 部分)。增长检查点在**分配之前**：数组增长投影增长后长度 + 存活 hash 条目；hash 追加先计数后变更；拒绝时表保持原样（可捕获）。宿主自有表（未 join 组）豁免——native 边界 | ✅ | runtime 表预算测试 + vm newtable 探针 + lua hash 炸弹（100k 键 @ 节点上限 100）；767684a + 1fd8c9e |
| Chunk 大小 | 无（源码长度无上限） | `Limits.MaxChunkSize`——全部 load 入口（Load/LoadFile/LoadStdin/LoadReader + CLI）：Load 入口在 dispatch 前检查 collected src（字节码 blob 同口径——常量池路径见豁免登记）；LoadFile/LoadStdin 限读（LimitReader cap+1，**口径 = as-read**——shebang/BOM 剥离前，登记）；LoadReader 累计泵计数所有字节（无论结果 kind——字符串或数字强制经 ToString）。超限返回官方 load 形状（nil + 消息，绝非 Go 错误）。LoadReader 优先级：perr（Lua raise）→ goFail（Go 内部）→ overflow（预算覆盖截断解析诊断）→ 正常 | ✅ | loader chunkcap_test（超限/限内/as-read 口径/优先级/数字强制）+ lua 电池（5.5KB 源 @ 上限 1000）；fca05b4 + 1fd8c9e |
| 解析深度 | LUAI_MAXCCALLS 口径 200（编译期常量，parser 递归深度——裸 "C stack overflow"） | `Limits.MaxParseDepth`——ParseWithDepth 入口（负值钳 0 = 默认）。0 = 官方默认：耗尽 raise 官方裸 "C stack overflow"；配置值 ≠ 默认：登记裸消息 "parse depth budget exhausted"（配置上限为 golua54 扩展——官方深度为编译期常量）。两臂均 Line=0/Near="" 裸形（FormatChunked 裸臂） | ✅ | parser depth_test（默认臂/配置触发/官方等价/负钳）+ loader 接线 + lua 电池（500 层嵌套 @ 上限 32）；fca05b4 + 1fd8c9e |
| Pattern 复杂度 | 无（匹配步数无限制——回溯仅受 subject × pattern 长度约束） | `Limits.PatternBudget`——matcher 步数预算（MatchState.StepsLeft：0 = 关、正 = 余量、负 = 耗尽标记）。计费于工作原语：Match 入口（一次匹配尝试）、singleMatch（单字符比较）、matchBalance（平衡扫描逐字节）；其余由 pattern 静态长度界定（matchCapture 不计费——官方对齐）。**整个库操作共享一个预算**：find/gsub 扫描重试、gmatch 整迭代序列（生成器构造时接线）；StepsLeft 跨 ReprepState 不重置——耗尽标记持久，后续尝试首步即失败。保守 = 第 N 步触发；overshoot 有界 = O(1) 原语 + abort 点 Err 检查。字面搜索（plain-find 快径，NoSpecials → LMemFind）不跑 matcher，豁免 | ✅ | pattern budget_test（措辞钉/三计费点/持久性/共享扫描判别）+ stdlib string budget_test + lua 电池 + fuzz 2.4M execs 0 crashers；037f855 + fd5aeaf + 1fd8c9e |

### SEC-002 口径与豁免登记

1. **内存记账口径**：估算对象大小（ADR-0004），非 Go 堆物理用量；收集器
   nets、Go 侧缓冲、宿主内存不在预算内。闭包惰性计费（WrapFunction 不
   计数，sizeOfObject 于 marking 遍历计费）但 upvalue 出生 eager
   （FindUpvalue 即计费）——故 OP_CLOSURE 探针须在 fill 循环**之前**以
   HasOpenUpvalue（仅搜索）数 fresh upvalue（拒绝先于变更，表上限同口径；
   MemoryCeiling() = 0 时探针整体跳过——默认模式付一次分支）。
2. **lexer 源 I/O 豁免**：扫描由源大小界定（超限源已被 chunk 上限拒绝）；
   注释豁免字符串上限（注释内容非字符串值——长字符串检查在 isComment
   返回之后）。
3. **字符串上限为解码后内容口径**：转义序列、长字符串 `[==[` 级别定界符
   不计入；多行内容按归一值计（`line1\nline2` = 11 字节）。
4. **字节码常量池豁免**：undump 构造路径的常量字符串不经字符串上限
   （value.Str 直构）——blob 本身受 chunk 上限界定（Load 入口对二进制
   同源检查），登记为豁免。
5. **派生豁免**：string.sub 结果 ≤ subject 长度；tostring 数值转换为有界
   渲染——派生不能超出界定其来源的上限（无状态上限语义）。
6. **string.format 宽度解析 ≤ 2 位**：无宽度炸弹；%s 结果经 builder 边界
   门先于 push。
7. **Go natives 与宿主 API 不在预算表面**（lua 包 Set/Push/Get 等直接操作
   runtime 栈——native 边界；SEC-003 能力裁剪收紧库侧）。
8. **表通道类型化 cause 丢失**：rawSet → raiseRunError(err.Error())——
   仅消息（登记偏差；其余通道 BudgetError 带类型化 cause，errors.As 达
   kind 与上限值）。
9. **maxArrayCap 次序边界**：官方 MAXASIZE 口径镜像（2^24 槽位）无条件
   先于用户上限触发——用户上限 > 2^24 时超出部分不可达（登记）。
10. **growFor 次序**：节点预算先于内存计费检查——拒绝时表保持原样且
    内存计数器不受影响。
11. **chunk as-read 口径**：LoadFile/LoadStdin 以读入字节计（shebang/BOM
    剥离前）；LoadReader 泵计数无论结果 kind（字符串或数字强制同计）。
12. **pattern overshoot 界**：预算 N 在第 N 步触发（保守）；超出上限的
    overshoot 有界于 O(1)（一个原语 + abort 点检查）；matchCapture 不计费
    （由捕获跨度 × PEnd 界定——官方对齐）。
13. **持续性分档**：指令倒计时/内存计数器持续（组共享、单调不减、捕获
    不能恢复容量——需要更多工作的宿主应铸造新 State）；字符串/表/chunk/
    解析深度/pattern 无状态（逐次构造/操作/对象）。

## 错误消息登记

| 消息 | 来源 | 装饰口径 | 官方对照 |
|---|---|---|---|
| `instruction budget exhausted` | golua54 自有（官方无预算机制可镜像） | raiseInterrupt 帧装饰臂（官方 chunk:line 口径经 addInfo）；类型化 cause `*runtime.BudgetError{Kind, Limit}` 经 ADR-0008 通道（errors.As 达上限值） | 无对照——登记为扩展表面 |
| `too many active coroutines` | golua54 自有（lcorolib 消息房屋风格） | raiseRunError 口径（创建帧 chunk:line） | 无对照——官方创建无上限 |
| `stack overflow` | 官方消息保留（LUAI_MAXSTACK 只改值不改语义） | 官方装饰不变（raiseRunError，isLua 臂） | 官方同消息同口径 |
| `C stack overflow` | 官方消息保留（LUAI_MAXCCALLS） | 官方装饰不变 | 官方同消息同口径 |
| `error in error handling` | 官方泄漏口径保留 | 官方 luaD_errerr 口径（裸形，不经 errfunc） | 官方同消息；阈值随配置上限缩放（见上） |
| `too many arguments to resume` / `too many results to resume` | 官方字面量保留（lcorolib.c:33-40） | 失败为返回值形（false + 消息），从不 raise | 官方同字面量；golua54 CheckStack 按需增长、越配置上限才失败——小上限下双臂诚实可达（COR-008 耗尽夹具 958585c） |
| `memory budget exhausted` | golua54 自有（官方无预算机制可镜像） | 帧装饰臂（官方 chunk:line 口径经 addInfo）；类型化 cause `*runtime.BudgetError` 经 ADR-0008 通道；**表增长通道仅消息**（raiseRunError(err.Error())——类型化 cause 在表边界丢失，登记偏差） | 无对照——登记为扩展表面 |
| `string length budget exhausted` | golua54 自有 | lexer 臂：当前行 newError（源表面口径）；构造臂：raiseRunError 帧装饰（chunk:line） | 无对照——官方 "string length overflow" 仅 MAX_SIZE 内部防御（KI-021 不可达） |
| `table capacity budget exhausted` | golua54 自有 | 仅消息（表边界丢类型化 cause——登记偏差）；拒绝先于变更（表保持原样，可捕获） | 无对照——官方 "table overflow" 不可达（KI-014，Go map 口径） |
| `chunk size budget exhausted` | golua54 自有 | 官方 load 形状：nil + 消息（load 失败口径，非错误通道；DoString 表面为 load error） | 无对照 |
| `parse depth budget exhausted` | golua54 自有（配置 ≠ 默认臂） | 裸形（Line=0/Near=""——FormatChunked 裸臂）；默认 200 臂为官方 "C stack overflow" | 无对照——官方深度为编译期常量 |
| `pattern complexity budget exhausted` | golua54 自有 | 库错误通道（libError/raise 装饰，可捕获；gmatch 于迭代器调用时触发——整序列共享预算） | 无对照 |

负值/最小上限契约：`WithLimits` 负字段在 NewState panic（选项面无法返回
错误，友好消息含选项名）；`ApplyLimits` 防御性同契约（含
MaxStackSlots < BasicStackSize panic）。

## 边界声明（ADR-0010，SEC-003 文档审查锚点）

- 这些是**进程内预算**，不是 OS 隔离。严格隔离 = 独立进程 + OS 级保护；
  golua54 不提供隔离原语。
- Lua 管理内存预算（SEC-002 已落地）约束 Lua 层的估算对象大小记账口径，
  不是 Go runtime 自身消耗的硬限制（收集器 nets、Go 侧缓冲、宿主内存
  不在预算内——«SEC-002 口径与豁免登记» 第 1 条）。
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