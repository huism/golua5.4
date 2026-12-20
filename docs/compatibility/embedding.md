# 嵌入 API 兼容矩阵（Lua 5.4.9 官方 C API 基准）

官方对照面 = Lua 5.4.9 的 lua.h/lauxlib.h 公开 C API。golua54 **不追求
Lua C ABI 二进制兼容**（明确边界，KI-001/ADR-0010）：本矩阵对照的是
**语义口径**——官方函数的行为契约在 `lua` 包的 Go 化镜像。状态图例：
✅ 已实现且有测试证据 | 🚧 开发中 | ❌ 明确不支持（边界）。证据列记录
测试/ADR-0006 修订条目（R1-R4）/探针日期；无证据不得标 ✅。

双层 API 声明（ADR-0006 Decision）：低层 Stack API（官方语义的 Go 化）
+ 高层便捷 API（Call/DoString/类型转换），高层构建在低层之上；
`lua.Value` 为精选包装（不暴露 internal 类型，R1 第 2 条）。

## 生命周期

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_newstate(lua_Alloc*)` | `NewState(opts ...Option)`——分配器为 Go runtime，无自定义分配面（登记：官方 lua_Alloc 钩子无公开对照；MemoryBudget 为逻辑记账口径非物理分配钩子） | ✅ | lua doc.go；state_test |
| `lua_close` | `State.Close()`——幂等；主句柄拆全组（官方口径）；协程句柄 Close 仅标记自身（登记偏差 R3 第 5 条：无句柄注册表，组拆除归主句柄） | ✅ | R3 第 5 条；doc.go Lifecycle |
| （官方对 use-after-close 未定义） | Close 后行为二分：变更类 → `ErrStateClosed`；查询类 → 确定空栈语义值（Top=0/Get→Nil/Type→TypeNone/Is*→false）；任何情况不 panic、不读过期数据（细化 R1 第 1 条） | ✅ | R1 第 1 条；state_test/ref_test 关闭臂 |
| stdio 三通道（FILE* 全局） | `WithStdin/WithStdout/WithStderr`（默认进程 os.Stdin/Stdout/Stderr 口径） | ✅ | doc.go Lifecycle |

## 栈操作

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_pushnil/boolean/integer/number/string` | `Nil()/Bool()/Int()/Float()/Str()` 构造 + `Push`——登记偏差：栈耗尽返回错误（官方裸 push 预留余量 + longjmp "stack overflow"） | ✅ | R1 第 6 条；api_test |
| `lua_gettop` | `Top()` | ✅ | R1 |
| `lua_pop` / `lua_settop` / `lua_remove` | `Pop/SetTop/Remove`——三者共用 close-aware settop 单实现（官方 lua_pop 即 lua_settop(-(n)-1) lua.h:405、lua_remove 即 rotate+pop lua.h:403；截断先跑 `<close>` 终结器 lapi.c:200-203，失败先于截断传播） | ✅ | R1 第 4 条；settop 探针 2026-12-18 |
| `lua_get`（压副本） | `Get` 为 **peek 不 push**（登记偏差；组合 Get+Push 达成官方模式） | ✅ | R1 第 6 条 |
| （官方无裸原位写；最接近 lua_replace） | `Set` 原位写入（登记偏差） | ✅ | R1 第 6 条 |
| `lua_insert` | `Insert` | ✅ | R1 |
| `index2stack` 口径（lapi.c:93-107） | 公开索引口径镜像：正索引 = 帧函数槽 + 索引（宿主层 base 帧 vs native 帧内参数）；负索引自顶；索引 0/越界校验报告（官方 api_check debug 断言的宿主形） | ✅ | R1 第 1 条；索引探针 2026-12-18 |
| `lua_type` / `lua_typename` | `Type(i)`/`Type()` = 官方 LUA_T* 编号（TypeNone=-1…TypeThread=8）；`TypeName()` = lua_typename 词表（两 userdata 标签同渲染 "userdata"；TypeNone → "no value"） | ✅ | R1 第 2 条 |
| `lua_isnumber/isstring/isboolean/...` 族 | State 级 `Is*(i)` 与 Value 级 `Is*()` 保持逐函数官方口径（isnumber 计数字字符串 lapi.c:309-313；isstring 计字符串+数字 lvm.h:17；isuserdata 计 full+light lapi.c:322-325） | ✅ | R1 第 7 条 |
| `luaL_checkinteger/checknumber/checkstring` 词表 | `CheckInteger/CheckNumber/CheckString`——`*TypeError{Index, Msg}`：官方消息体逐字 + "lua: index N: " 前缀替代官方 "bad argument #N to 'func'" 包装（宿主级调用无 C 函数上下文可名） | ✅ | R1 第 3 条；Check* 词表探针 2026-12-18 |
| `lua_checkstack`/预留余量 | 无公开对照（内部 CheckStack 按需增长 + MaxStackSlots 配置门） | ❌ 登记 | limits.md |

## 类型转换（Value 访问器）

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_tointeger`（tointeger 宏 lvm.h:62-65） | `Int()`——整数直通；浮点恰为整值才转换（F2Ieq）；字符串经 l_strton；其余 = 0（官方失败默认值） | ✅ | R1 第 7 条；value_test 链钉板 |
| `lua_tonumber` | `Float()`——浮点直通（NaN/Inf 原样）、整数转浮点、数字字符串强转、其余 = 0 | ✅ | R1 第 7 条 |
| `lua_tostring`（lua_tolstring 链） | `Str()`——字符串直通；数字经官方 tostringbuff 规则（整数十进制、浮点 "%.14g" + ".0" 后缀）；其余 = ""（官方 NULL 臂） | ✅ | R1 第 7 条 |
| `lua_toboolean`（!l_isfalse） | `Bool()`——仅 nil/false 为假 | ✅ | R1 第 7 条 |
| `lua_touserdata`/`getudatamem` | `Userdata() (any, bool)`——payload 往返；light userdata = (nil, false)（官方 light userdata 无 Go-payload 通道） | ✅ | R3 第 11 条；userdata_test |

## 函数注册与调用

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_register`/`lua_pushcfunction` | `Register(name, GoFunc)` / `NewFunction(GoFunc)`——共享同一 wrapper（viewOf + YieldError 透传 + Raise 通道，单点维护） | ✅ | R3 第 10 条；native 电池 |
| C 函数契约（栈参数/返回值） | `GoFunc func(*State, ...Value) ([]Value, error)`——args 帧相对计数（vararg 友好）；结果 = 返回值（LUA_MULTRET 收集） | ✅ | library.go 契约文档 |
| C 函数错误通道（lua_error） | GoFunc error 映射四臂：挂起信号原样转发 / runtime Lua error 对象原样传播 / 其余 = Str(err.Error()) 可捕获 / panic 边界转换（ADR-0008 (b)：`internal error: <summary>`，traceback 展开点快照——**永不穿透 API**） | ✅ | R2 第 3 条；panic 电池 |
| `lua_call`/`lua_pcall` | `Call(name, args...)` / `PCall(fn, args...)` → `([]Value, error)`——成功与错误两路均恢复栈 | ✅ | R2 第 6 条 |
| （DoString 执行入口） | `DoString/DoFile` 丢弃结果（登记偏差 R2 第 6 条：官方留 MULTRET 区于栈——Go 宿主脚本入口无 stray 栈之用） | ✅ | R2 第 6 条 |
| `lua_rawgeti` 等 C table API | 无公开对照——引用类型（table）在公开层不透明；宿主经 Value 交换/DoString 操作表 | ❌ 登记 | R1 第 2 条 |
| upvalue C API（lua_setupvalue 等） | 无公开对照（闭包 upvalue 经 DoString 语义使用） | ❌ 登记 | R1 第 2 条 |

## 全局与加载

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_getglobal/setglobal`、`luaL_getfield/setfield` | `Gets/Sets`——元方法感知口径（auxgetstr lapi.c:639-653 / auxsetstr lapi.c:829-844：命中读 raw、未命中触发 __index；命中写 raw 覆盖、未命中触发 __newindex）；每宿主操作受保护（raise 原样返回 + 帧恢复） | ✅ | R2 第 1 条；api4 探针 2026-12-19 |
| `luaL_requiref` 序列 | OpenLibs 路由（_LOADED 探针 + 先 LOADED 后 global 两写元方法感知；OpenBaseLibs = requiref("_G") 逐字） | ✅ | R2 第 2 条 |
| `luaL_loadstring/loadfile/buffer/x` | `LoadString/LoadFile/LoadReader`——chunkname 约定（"=name"/"@file"/plain `[string ...]`；LUA_IDSIZE 45 截断）、mode 失配词表无装饰 | ✅ | R2 第 5 条；mini5/mini6 探针 |
| errfile 词表（lauxlib.c:750-759/811/833） | 文件 open/read 失败以 *Error 携官方 "cannot open <name>: <reason>" 词表 | ✅ | R2 第 8 条 |
| （官方增量流式 reader） | 登记偏差：LoadReader 单次 io.ReadAll 排空 reader；中途读失败 = Go-level error（官方流式 reader 无 Go-error 通道）；LoadStdin 中途失败同（Go 级） | ✅ 登记 | R2 第 9 条 |

## Userdata / Registry / 协程 / Hook

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| `lua_newuserdatauv`（分配即链入组 lapi.c:1344-1354） | `NewUserdata(payload any)`——nuvalue=0 口径（io-handle 口径；uv 槽无公开对照，登记——debug getuservalue/setuservalue 面到达时随附）；payload Go 所有（GC 不追踪） | ✅ | userdata.go；p2 探针 |
| `lua_getmetatable/setmetatable` | `GetMetatable/SetMetatable`——table/userdata/string 三 kind；登记拒绝（大声不伪造）：非 table metatable → TypeError "table expected"；其余 kind → "type-global metatables are unimplemented" 报告（官方 G->mt[ttype] 槽除 string 外未实现）；nil-set = 移除；写屏障 + __gc finalizer 注册（checkfinalizer 臂） | ✅ | R3 第 8 条；p2 探针；userdata_test |
| `luaL_ref/unref`（lauxlib.c:663-713 逐字） | `Ref/Unref/GetRef`——freelist 链口径（哨兵 RefNoRef=-2/RefNil=-1；nil → RefNil；复用即 unlink；unref 槽不置 nil——GetRef RAW 读回 stale 值为官方口径）；Close 后使用 → ErrStateClosed | ✅ | R3 第 7 条；p1 探针；ref_test |
| `lua_registrytable` | `Registry()` Value——公开面交 Reference 而非裸槽位 | ✅ | ref.go |
| `lua_newthread`（栈锚 lstate.c:303-304） | `CreateThread(body)`——thread 值压入创建者栈（锚定纪律：宿主弹出或持 Reference——Go 句柄对 Lua 层收集器不可见）；body 类型检查先于创建（cocreate 顺序词表） | ✅ | R3 第 1 条；p3 探针 |
| `lua_resume`（auxresume） | `Resume(co, args...)` → `([]Value, ThreadStatus, error)`——参数直落 co.L 栈（fresh/yield 两臂与 xmove 等价）；状态词汇 = 官方枚举值；"too many arguments" 官方词表；登记："too many results" 无对应（Go slice 无该限制）、Go 级失败原样透传不做 dead marking | ✅ | R3 第 2 条；p3/cbad 探针 |
| `lua_yield` | `Yield(args...)`——挂起信号经 GoFunc 契约透传；Resume 参数完成被挂起帧（c-resume2 形）；登记偏差：空闲句柄显式 Go 错误（官方 UB）、主线程官方词表 "attempt to yield from outside a coroutine" | ✅ | R3 第 3 条；examples/coroutine |
| `lua_closethread`（lcorolib.c:170-189 状态开关） | `CloseThread(co)`——dead/suspended → nil（true 臂）；running/normal → 官方 "cannot close a %s coroutine" 词表（bare）；关闭通道失败 → 携对象 *Error（官方 false+xmove 臂）+ Go 级失败透传（登记：官方无此通道） | ✅ | R3 第 4 条；c04 探针 |
| `lua_isyieldable` | `IsYieldable()`——主线程永不可挂起（lstate.c:382 口径） | ✅ | R3；coroutine_test |
| `lua_sethook` + LUA_HOOK*/MASK* 词表 | `SetHook(HookFn, mask, count)`——事件/掩码常量 = 官方枚举值；hook 错误经 GoFunc 契约；nil 函数关闭 hook；State 参数 = 运行中线程视图；hook 内自关可用（恰 1 事件金板）；hook 继承官方口径（主线程 hook 对协程也触发） | ✅ | R3 第 9 条；p4 探针；hook_test |
| （官方无 Go 概念） | 运行线程视图 `viewOf`：GoFunc/HookFn 作用于运行中线程栈、共享创建者取消上下文 | ✅ 扩展 | R3 第 6/10 条 |

## 错误处理

| 官方对照面 | golua54 表面 | 状态 | 证据 |
|---|---|---|---|
| longjmp 错误通道 | Go error 通道（ADR-0008）：`*Error{Value, Traceback}`（Lua error 对象保留——string/table/thread 任意值）+ `ErrStateClosed` + `OpError` + `TypeError` | ✅ | errors.go；ADR-0008 |
| 装饰口径（addInfo/luaL_where） | 执行期 chunk:line 装饰（isLua 臂 addInfo；native C 帧 Where(1) 调用方帧）；load-phase Traceback 空；LUA_IDSIZE 截断 | ✅ | R2 第 5/7 条 |
| traceback（debug.traceback 口径） | `*Error.Traceback` = 错误点帧链快照（level 0，无消息前缀）；error-return 路径或 panic 展开期间捕获；__close 替换对象 → 留空（官方替换规则 ldo.c:954-972） | ✅ | R2 第 7 条 |
| errfunc/xpcall handler | 宿主边界 protectedCall 为 ef=0 形（保护区间内无 handler、其后恢复；嵌套宿主 PCall 的 raise 不触发外层 xpcall handler）；Lua 侧 pcall/xpcall 官方口径 | ✅ | R2 第 4 条；nest 探针 |
| （官方无 panic 概念） | Go panic 边界转换（ADR-0008 (b)）：recover → Lua error 携摘要 + traceback 快照——不穿透 API 面 | ✅ 扩展 | ADR-0008；examples |

## 扩展表面（官方无对照，登记为 golua54 自有）

- `WithContext`：取消/超时经组共享中断单元映射为运行错误
  （errors.Is(err, context.Canceled) 贯穿公开边界；不强杀 goroutine）。
- `WithLimits`：资源预算十项（SEC-001/002——compatibility/security.md
  矩阵与消息登记；默认兼容模式近零开销实测噪声带内）。
- `WithCapabilities`：能力裁剪五面（SEC-003——io/os/debug/package 整库、
  按函数、路径 jail、进程启动、环境变量；CLI `--sandbox` 策展姿态）。
- 预算/能力消息的类型化 cause 通道（*runtime.BudgetError /
  *runtime.CapabilityError 经 errors.As）。

## 边界声明

- **不追求 Lua C ABI 二进制兼容**：原生 C 动态扩展加载
  （package.loadlib/C 共享对象）恒返回明确错误，绝不伪造成功（KI-001/
  ADR-0010）。
- **解析深度基线（KI-006 登记，DOC-001 审计归属）**：官方 enterlevel
  共享解释器 C 调用计数（luaE_incCstack），CLI（lua.c/luac.c）将编译
  包在 lua_pcall(pmain) 中 → 基线 1；直接调用 load API 的嵌入方官方
  基线 0。golua54 parser.Parse 固定基线 1（与 CLI 一致；公开 load API
  尚未实现）——直接嵌入方在 199/200 层极端嵌套边界比官方晚一层报错。
  同族 KI-016（C 栈基线偏移）→ platform.md «已知平台边界»。
- **并发契约**：一个 State 单 goroutine 所有权；多 State 可并行（每
  State 独立 GC/栈；race 测试覆盖）。
- **无公开 GC 步进**：__gc 触发归收集器（内部 Collect seam；官方
  lua_gc 无公开对照）；Close 不运行 __gc（官方 lua_close 同）。
  pacing corollary（GC-011 登记，TD-005(11)）：官方宿主 API 创建/
  转换入口自动步进 GC（lapi.c 9 站 debt-gated，含库内 helper 路径）；
  golua54 宿主入口计费不步——API-only 宿主循环（不执行 Lua）不推进
  Lua 收集器（__gc 顺延至 Lua 执行时），VM 驱动工作负载步进平价。
  站点矩阵 = docs/compatibility/gc-memory.md «Step/Raise 站点矩阵»。
- 禁用部分库 ≠ 完整沙箱；进程内预算 ≠ OS 隔离（ADR-0010 边界，
  SECURITY.md 同口径）。

## 未公开表面登记（诚实清单）

官方 C API 中无公开对照的面（宿主需求出现时按任务登记，不静默缺失）：
自定义分配器（lua_Alloc）、C table API 族（lua_rawgeti/lua_rawseti 等）、
upvalue C API（lua_getupvalue/lua_setupvalue）、uv 用户值槽
（lua_getuservalue/lua_setuservalue）、lua_checkstack 公开形、
luaL_Buffer 字符串构建器、lua_gc 步进、版本/编译选项查询常量
（LUA_VERSION_NUM/LUA_RELEASE 等）。