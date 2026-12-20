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
  3.77、table 8.73 vs 8.70，count=3）；SEC-002/SEC-003 受限开销已复测（FIN-001，2026-12-20）——回归带见 «性能记录» 之 «FIN-001 复测» 小节。
- **受限模式**：`lua.WithLimits(lua.Limits{...})` 在 NewState 时安装于
  主线程，任何用户代码运行前生效；协程经 newState 继承（组属性：指令
  倒计时与活动协程计数为组共享，栈/C 调用上限逐线程）。开销 = 执行
  本身：约 1.4-2.0 ns/分派（首测 fib +6.5%、loop +19%、table +12%；FIN-001 复测 2026-12-20：fib +6.7% ≈1.6 ns、loop +16.1% ≈1.4 ns、table +13.8% ≈2.0 ns、strwork +2.5% vs 默认——分派计数 = 节首二分探针实测）。
- **能力面（SEC-003）**：默认兼容模式无能力策略（`L.caps` nil——各门为
  一次 nil 检查，预算同纪律）；`lua.WithCapabilities(...)` 的存在激活
  能力面（零值策略 = ADR 默认姿态：进程启动关、环境变量读取允许、无
  jail、无裁剪）。策略安装于用户代码之前、安装后不可变、协程经 newState
  继承（组属性）。受限开销复测与 SEC-002 同批（FIN-001 完成，2026-12-20）：表面存在开销在负载粒度处于宿主噪声带内（−1.3%..+0.2%，带与默认重叠）；门分支级成本低于本宿主分辨力——NOT MEASURED（分支级），结构声明：默认 = 每门一次 nil 检查，表面存在 = 仅被门控条目（io/os/debug/package + 路径/进程/env）一次策略字段分支，核心库无门。见 «性能记录» FIN-001 复测小节。

## 预算表面矩阵（SEC-001）

| 预算项 | 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|---|
| 指令数 | 无（官方无指令预算） | `Limits.InstructionBudget`——VM 分派边界计数（组共享倒计时；N = 恰好 N 次分派；**持续性**：耗尽错误可被 pcall 捕获但下一检查点再触发，捕获不能恢复执行容量） | ✅ | runtime budget_test 倒计时边界/持续性/组共享；lua limits_test 触发/不触发/边界/恶意脚本；da38b9d + 24775b7 |
| 执行时间 | 无（官方无 deadline） | `WithContext` deadline + 指令计数协作取消（ADR-0010 配对；API-003 已有中断机制 + SEC-001 预算单元，同一指令边界轮询，先到者拥有运行） | ✅ | lua limits_test ContextDeadlineAbort + LimitsWithContextCombo 双向；da38b9d |
| 栈/帧深度 | LUAI_MAXSTACK = 1,000,000（编译期） | `Limits.MaxStackSlots`（默认镜像官方常量）——growStack 按线程上限钳制，错误栈余量随上限（cap+200）；帧深度经槽预算约束；最小上限 = BasicStackSize（40 = 2×MinStack，低于即 panic——出生栈即超限会走 err-err 臂而非官方 "stack overflow"） | ✅ | runtime TestStackCapCeiling 五臂；lua TestStackSlotsOverflow/WithinCap（恶意深递归预算内终止）；da38b9d + 24775b7 |
| C 调用链 | LUAI_MAXCCALLS = 200（编译期） | `Limits.MaxCCalls`——checkCStack/ccall/resume 链三门读配置深度；泄漏臂随上限缩放 `max(limit/10*11, limit)`（官方 220@200；小上限下 /10*11 下溢为 0，以 cap 兜底）；Go 栈溢出守卫（native→Lua→native 递归） | ✅ | runtime TestCCallsCapCeiling（默认臂 + 小上限臂）；lua TestCCallsOverflow（resume 链）；da38b9d |
| 协程数 | 无（官方 lua_newthread 无上限；GC 回收无锚线程——g03/f13 golden） | `Limits.MaxCoroutines`——创建入口门控（cocreate + CreateThread，先检查后占槽）；槽释放转移全钉：正常完成/error 死亡/close/GC 清扫（sweepOnDead）；**门控创建而非循环**——pcall 包裹的创建炸弹需指令预算终止旋转（组合故事有测试） | ✅ | runtime TestCoroutineSlotLifecycle（含幂等释放）；lua TestCoroutinesCap 六子测 + TestCoroutinesBomb；da38b9d + 24775b7 |
| Lua 内存/字符串/表容量/chunk 大小/解析深度/pattern 复杂度 | 无 | SEC-002 六项预算——逐项登记见 «预算表面矩阵（SEC-002）» | ✅ | 767684a + fca05b4 + 037f855 + 1fd8c9e + fd5aeaf |
| 能力裁剪（io/os/debug/package、路径白名单、进程启动、环境变量） | 无（官方无裁剪面——库恒开放、路径恒可达） | SEC-003 已落地——逐项登记见 «能力裁剪矩阵（SEC-003）» | ✅ | 03d2701 + b864b95 + f8bc383 + 文档批 |

## 预算表面矩阵（SEC-002）

六项均为 golua54 扩展表面（官方无任何预算机制；默认模式全部 idle——
零值 = 关）。**持续性分档**：内存计数器与指令倒计时为**持续性**预算
（组共享、单调不减、pcall 捕获不能恢复容量，耗尽后下一次探测即再触发）；
其余五项为**无状态**上限（逐次构造/逐次操作/逐对象，从不累计）。

| 预算项 | 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|---|
| Lua 内存 | 无（分配为运行时内存驱动，无计数器） | `Limits.MemoryBudget`——累计逻辑记账（ADR-0004 口径：估算对象大小，SizeObjectBase = 104 + 字段扩展）。计费点：Link 事件（eager：table join/wrap、upvalue 出生、userdata、thread；lazy-net：收集器首次标记遍历计费）+ 表增长增量；从不减少——GC 回收不能恢复容量。检查点投影（拒绝先于变更）：VM 表/闭包出生（OP_NEWTABLE 投影 EmptyGCSize；OP_CLOSURE 以 HasOpenUpvalue 搜索数 fresh upvalue——闭包惰性计费但 upvalue 出生 eager，估计 = 104 + 56 + nUp×8 + nNew×104）、字符串构造（VM concat 总长 join 前、rep/format/gsub builder 门）、线程出生（估计 1544 = 104 + 160 + 40×32）。类型化 cause `*runtime.BudgetError` 经 ADR-0008 通道；**表增长通道仅消息**（登记见下） | ✅ | runtime/vm/stdlib budget_sec002_test + lua limits_test 分配炸弹；767684a + 037f855 + 1fd8c9e |
| 字符串长度 | 无（"string length overflow" 仅 MAX_SIZE 内部防御，实践不可达——KI-021） | `Limits.MaxStringLen`——双表面：① lexer 字符串 token 完成处（解码后内容口径——转义/长字符串归一值，非原始 span；注释豁免——内容非字符串值）；② 构造结果门（VM concat 总长、rep/format/gsub——分配前/ builder 边界）。无状态（逐次构造）；派生豁免：sub 结果 ≤ subject、tostring 数值转换有界——不能超出界定其来源的上限；表面豁免：table.concat（table 库生产点）不在构造面枚举内——官方 tconcat 同样无 MAXSIZE 守卫（ltablib.c 零命中，行为保真），其分配经 Link 路径计入累计内存（MemoryBudget 口径） | ✅ | lexer stringcap_test（短/长/级别/注释/转义）+ vm concat 门 + stdlib string budget_test + lua 电池（5000B 字面量/concat 炸弹）；fca05b4 + 037f855 + 1fd8c9e |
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

## 能力裁剪矩阵（SEC-003）

全部为 golua54 扩展表面（官方无能力裁剪机制——库恒开放、路径恒可达、
进程/环境无门禁）。策略面 = `lua.WithCapabilities`（公开选项在 NewState
校验——程序员错误契约 panic；runtime 接缝 ApplyCapabilities/TrimLib/
TrimFunc/CheckFunc/CheckPath 供 CLI 与内部接线）。默认兼容模式零成本：
策略 nil，各门一次 nil 检查（SEC-001 纪律）。

| 能力项 | 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|---|
| 整库裁剪 io/os/debug/package | 无（库恒开放） | `DisabledLibs`——OpenLibs 安装 stub 表（空表 + metatable `__index` = raising 函数，官方 getmeta 通道）；显式请求打开被禁库 = Go 错误（宿主按名索求）；package 禁用同时以 raising stub 占据 `require` 全局（require 为 package 所有——loadlib.c:752-754 _G 注册） | ✅ | lua capabilities_test TestDisabledLibStubs / TestDisabledLibExplicitOpenRequest；03d2701 + b864b95 |
| 按函数裁剪 | 无 | `DisabledFuncs`（"<lib>.<fn>" 限定名，base 库为 "_G.<fn>"）——库构造器建表时经 TrimFunc 安装 raising stub（TrimmedFuncValue：函数形状可见，调用恒 raise）；base 库 FS 入口（_G.dofile/_G.loadfile）无构造器策略接缝 → 调用时 CheckFunc 门（裁剪先于文件访问——顺序探针以不存在路径钉死） | ✅ | lua capabilities_test TestDisabledFuncStubs；cli_sandbox_test base-fs-entry-trimmed；03d2701 + b864b95 + f8bc383 |
| 进程启动 os.execute/io.popen | 无（官方恒可用） | 面下默认**关**（ADR-0010 默认姿态）——`AllowProcessSpawn` 显式重开；消息为限定函数名 | ✅ | lua capabilities_test TestProcessSpawnPosture；examples/sandbox process 探针；03d2701 |
| 环境变量读取 os.getenv | 无 | `DisableEnvRead` 裁剪 os.getenv；package.path 引导在库打开时读 LUA_PATH（官方 init 表面——package 库整体裁剪即消除，登记豁免） | ✅ | lua capabilities_test TestProcessSpawnPosture env 臂；03d2701 |
| 文件系统路径 jail | 无（无白名单机制） | `FileRoots`——**参数级**裁剪：CheckPath 门位于取路径 native 调用内（io.open 直门 + opencheck 共享咽喉覆盖 io.lines/input/output；os.remove/rename 双参数；loadfile/dofile 文件臂；require 文件臂）。语义：filepath.Abs（相对路径按 cwd 解析）+ Clean + 分隔符边界前缀（root 本身在内）；Abs 失败 = fail closed；拒绝为固定消息（不回显路径） | ✅ | lua capabilities_test TestPathJailEnforcement（10 例）/ TestPathJailRequireArm / TestJailExemptions；接线 b864b95 |
| 协程继承 | 无 | 组属性：co.caps = 创建者策略指针（newState 继承，预算单元同构）——进程姿态与 jail 在协程体内均生效 | ✅ | lua capabilities_test TestCapabilityCoroutineInheritance；examples/sandbox group 探针；03d2701 |
| CLI 受限模式 --sandbox | 无（官方 CLI 无此选项） | collectargs 精确匹配 "--sandbox"（其余 "--xxx" 保持官方拒绝形）；pmainNative 经 runtime 接缝安装策展姿态（预算先、能力后，先于 OpenLibs——策略须在库打开前就位）；usage 块保持逐字官方（差分测试钉字节）——选项登记于 SECURITY.md | ✅ | cli_sandbox_test 七组；cmd/lua/sandbox.go；f8bc383 |

### SEC-003 口径与豁免登记

1. **强制位置二分**：整库/按函数裁剪为**表面级**裁剪（构造器建表时安装
   raising stub——被裁名或不可见或恒 raise）；路径 jail 为**参数级**裁剪
   （路径是运行时参数，表面裁剪不可见——CheckPath 调用时门控）。两族
   消息形态不同：库名 / 限定函数名 / 固定消息。
2. **解析次序（单点 p.trimmed）**：disabledFuncs["<lib>.<fn>"] →
   disabledLibs[<lib>]（消息显示库名）→ 进程默认姿态
   （!AllowProcessSpawn 且 ∈ {os.execute, io.popen}）→ env 姿态
   （DisableEnvRead 且 os.getenv）。TrimFunc（bool）与 raiseTrimmed
   （消息）共用同一解析点——判定与措辞恒一致。
3. **错误通道与装饰**：各门经 raiseInterrupt 抛出——类型化
   `*runtime.CapabilityError{Kind, Name}` 走 ADR-0008 cause 通道
   （errors.As 达 kind 与 name；path 族 Name 为空）；Lua 可见消息按官方
   装饰分支：native C 帧取调用方 Lua 帧行（luaL_where(1) 口径），无帧
   状态裸形。固定路径消息永不回显所请求路径（宿主需要时自行记录请求）。
4. **策略不可变**：安装于用户代码前一次成型（选项面 NewState 校验——
   DisabledLibs 限 io/os/debug/package、DisabledFuncs 为 "<lib>.<fn>"
   格式且库 ∈ 可裁剪集、FileRoots 非空且 Abs 解析——违例 panic，友好消息
   含选项名）；安装后无接缝变更策略（组共享无需同步）。fail-safe：stub
   若先于策略失效（不可变契约下不可能）抛官方 "attempt to call a nil
   value"，绝不静默放行。
5. **默认兼容模式 vs 零值策略**：无 WithCapabilities = L.caps nil，各门
   idle（官方兼容默认——os.execute/io.popen/require 全可用）；
   WithCapabilities(Capabilities{}) 零值 = 面激活 + ADR 默认姿态（进程
   启动关、env 读取允许、无 jail、无裁剪）。**存在性**激活面，零值不等于
   无面。
6. **文件句柄方法与 stdio 字段不在按函数裁剪范围**：已打开句柄的方法
   （file:read/write/…）与 io.stdin/stdout/stderr 由整库粒度治理（io 库
   禁用则整面 stub）；按函数裁剪只覆盖库构造器可见的函数条目。
7. **豁免族**：io.tmpfile/os.tmpname 创建 OS 管理的临时对象（无宿主路径
   暴露——os.tmpname 经 os.CreateTemp 留文件，宿主可自行按函数裁剪）；
   loadfile/dofile stdin 臂读宿主提供的流（非路径）；package.path 引导
   在库打开时读 LUA_PATH（官方 init 表面——裁剪 package 库即整体消除）；
   Go natives 与宿主 API 不在能力面（native 边界，预算口径第 7 条同
   款）。
8. **CheckPath 平台 caveat**：比较为字节精确（filepath.Abs + Clean +
   分隔符边界前缀）——大小写不敏感文件系统（Windows）上同一路径的异写
   可绕过前缀比较（登记 caveat；严格隔离本即进程级保护，ADR-0010
   边界）。路径不经符号链接解析（无 EvalSymlinks）——指向 root 外的
   symlink 不被 jail 拦截（登记 caveat：jail 拦路径访问，不拦文件系统
   拓扑）。
9. **CLI --sandbox 策展常量**（cmd/lua/sandbox.go 登记）：指令 1 亿次
   分派 / 内存 256 MiB / 字符串 16 MiB / 表 4M 节点 / chunk 4 MiB /
   pattern 1000 万步 / 协程 64；栈/C 调用/解析深度上限保持官方镜像（0）。
   能力姿态：io/os/debug/package 关 + _G.dofile/_G.loadfile 裁剪 + env
   读取关 + 进程启动关（默认姿态，库关闭下的纵深防御）+ 无 jail（库关闭
   使 jail 对 CLI 姿态无意义——保留 io 的嵌入方自行配置 FileRoots）。
10. **--sandbox usage 块不列**：printUsage 保持逐字官方（cli_diff_test
    钉 usage 字节——bad-option 例差分 stderr）；选项可发现性落
    SECURITY.md/本文件（cmd/lua/main.go printUsage 注释登记决策），
    不进帮助文本。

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
| `capability disabled: <name>` | golua54 自有（官方无能力裁剪机制可镜像） | raiseInterrupt 装饰分支（native C 帧取调用方 Lua 帧行——luaL_where(1) 口径；无帧状态裸形）；类型化 cause `*runtime.CapabilityError{Kind, Name}` 经 ADR-0008 通道（errors.As 达 kind 与 name） | 无对照——登记为扩展表面 |
| `file access outside capability roots` | golua54 自有（固定消息——不回显所请求路径） | 同上 raiseInterrupt 通道；CapabilityPath 族 Name 为空 | 无对照 |

负值/最小上限契约：`WithLimits` 负字段在 NewState panic（选项面无法返回
错误，友好消息含选项名）；`ApplyLimits` 防御性同契约（含
MaxStackSlots < BasicStackSize panic）。

## 边界声明（ADR-0010，SEC-003 文档审查锚点）

- 这些是**进程内预算**，不是 OS 隔离。严格隔离 = 独立进程 + OS 级保护；
  golua54 不提供隔离原语（KI-002 登记：禁用部分标准库不构成完整沙箱；
  Lua 管理内存 ≠ Go 进程硬内存限制——SECURITY.md Scope 同口径）。
- Lua 管理内存预算（SEC-002 已落地）约束 Lua 层的估算对象大小记账口径，
  不是 Go runtime 自身消耗的硬限制（收集器 nets、Go 侧缓冲、宿主内存
  不在预算内——«SEC-002 口径与豁免登记» 第 1 条）。
- Go native 函数不受指令预算约束（宿主管理 Go 侧；WithContext 的取消经
  native 调用契约运行——precallC 返回点轮询）。
- 禁用部分库 ≠ 完整沙箱（SEC-003 能力裁剪的边界声明，README/SECURITY.md
  同口径；口径/豁免详见 «SEC-003 口径与豁免登记»，可运行示例
  examples/sandbox 尾注同口径）。
- 原生 C 动态扩展加载恒返回明确错误（KI-001 边界，不得伪造成功）。

## 性能记录（SEC-001 近零验证；FIN-001 回归带 2026-12-20）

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
FIN-001 已复测——见下 «FIN-001 复测» 小节）。

### FIN-001 复测（2026-12-20）：受限开销回归带

条件：AMD Ryzen 7 9800X3D / WSL2 / count=3 / 默认 benchtime（1s）/
`go test ./tests/benchmark -run '^$' -bench . -benchmem -count=3`。矩阵 =
4 模式 × 4 负载；扩展负载 strwork = 字符串构造（concat builder 门 +
内存投影）+ pattern 匹配（matcher 步计费——"a.c" 含 "." 特殊字符，
plain-find 快径不适用）+ os.getenv stdlib 入口触碰（SEC-003 门面；
string 库不可裁剪——capabilities.go:37-39），5000 迭代/调用。均值与带
（3 跑 min..max）：

| 负载 | 默认模式 | SEC-001 指令预算 | SEC-002 资源预算 | SEC-003 能力面 |
|---|---|---|---|---|
| fib(22) | 7.490 ms（7.446..7.531） | 7.989（+6.7%） | 7.743（+3.4%） | 7.503（+0.2%） |
| sumloop(200000) | 3.380（3.356..3.409） | 3.924（+16.1%） | 3.681（+8.9%） | 3.346（−1.0%） |
| tabloop(100000) | 8.799（8.755..8.837） | 10.009（+13.8%） | 9.219（+4.8%） | 8.685（−1.3%） |
| strwork(5000) | 4.662（4.524..4.761） | 4.778（+2.5%） | 4.714（+1.1%） | 4.645（−0.4%） |

- **默认模式回归核对**（vs 1dd5b8c 基线）：fib 7.41→7.490（+1.1%）、
  loop 3.61→3.380（−6.4%——更快方向，宿主状态漂移，无回归）、table
  8.73→8.799（+0.8%）——全部噪声带内，ADR-0010 近零承诺复核成立。
- **SEC-001**：与首测方向/量级一致（fib +6.7% vs 首测 +6.5%、loop
  +16.1% vs +19%、table +13.8% vs +12%）；strwork +2.5%（新数据点——
  分派占比低，Go 侧字符串操作主导；strwork 分派数未单独实测，不编造）。
  ns/分派复核（分派计数 = 节首二分探针）：fib ≈1.6、loop ≈1.4、table
  ≈2.0——«双模式声明» 的量级声明维持（更新为 1.4-2.0 ns）。
- **SEC-002 机制观察（新登记）**：资源预算成本不局限于构造/匹配
  chokepoint——**任一 limit 字段安装即令共享预算 cell 常驻**
  （budget.go:273-291：八字段任一 >0 → cell 安装）→ 每分派
  HasBudget() 分支恒真 → CheckBudget() 每分派调用（instrLimit ≤ 0 →
  两级字段测试后返回 nil——budget.go:409-417；cell 为协程上限/
  ceiling reader 而常驻）。纯分派循环因此付 cell-常驻成本：fib +3.4% /
  loop +8.9%（与节首「首版门直接调用不可内联 CheckBudget +4-5%」观察
  同族——可内联 HasBudget 拆分只救默认模式（cell nil））；构造密集
  负载摊薄：table +4.8%（增长投影 + cell 常驻）/ strwork +1.1%
  （concat/pattern/string ceiling 门分支）。B/op 与 allocs/op 四模式
  全同（门零分配成本）。**优化候选登记**（本批不实施——FIN-001 为
  测量任务；如实施须 ADR-0010 复评 + benchmark 全矩阵重验）：
  instrLimit==0 时分派门免 CheckBudget 调用（字段测试前置），或纯资源
  limit 配置不安装 cell（ceiling reader 改走独立路径）。
- **SEC-003**：表面存在开销在负载粒度处于宿主噪声带内（−1.3%..+0.2%，
  带与默认模式重叠）——门分支级成本（每 stdlib 入口调用 ns 级）低于
  本宿主分辨力：**NOT MEASURED（分支级）**。结构声明：默认模式 = 每门
  一次 nil 检查（L.caps nil）；表面存在（零值策略）= 被门控条目一次
  策略字段分支；核心库（string/table/math/coroutine/utf8）无门。