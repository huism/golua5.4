# 04 — The Application Program Interface（嵌入 API / Go 宿主接口）

> 对应官方 Lua 5.4 手册第四部分 "4 – The Application Program
> Interface"。**关键差异**：官方为 C API；golua54 提供 **Go 宿主
> API**——不追求 Lua C ABI 二进制兼容（硬边界，见第 01 章 §1.3 与
> [ADR-0006](../adr/ADR-0006-embedding-api.md)）。本章镜像官方小节
> 结构（4.1–4.7），逐节给出 Go 等价面； golua54 特有表面（无官方
> 对应物）单列 §4.8。
> 依据（提取 2026-12-20）：`lua` 包导出面全清单（锚点见各节）、
> `lua/doc.go`、[docs/api/](../api/README.md) 五指南、
> [embedding.md](../compatibility/embedding.md)（官方 C API 对照与
> 未公开表面登记）。

## 4.0 总览与所有权模型

- 公开包 `lua`：State 生命周期、低层栈 API、值交换、Check\* 参数
  校验族（`lua/doc.go` 总览）。
- **所有权与并发**：一个 State 由单个 goroutine 拥有——官方
  lua_State 无内部锁，golua54 镜像该口径；多个独立 State 可并行
  （各拥有运行时状态与 GC 组；CLI 与测试 harness 即此模式）。
- **接线 seam**：公开 API 经 runtime 注册 seam 驱动 Lua 闭包
  （`lua/wire.go`，database/sql driver-registry 模式）；未接线的
  Lua 闭包调用显式失败（ErrUnimplemented 边界，CLAUDE.md §6）——
  不伪造实现。
- 详细指南：[state.md](../api/state.md)（生命周期）、
  [values.md](../api/values.md)（值转换）、
  [calling.md](../api/calling.md)（双向调用）、
  [limits.md](../api/limits.md)（预算/受限模式）、
  [errors.md](../api/errors.md)（错误模型）。

## 4.1 The Stack（栈）

官方 4.1（含 4.1.1 Stack Size、4.1.2 Valid and Acceptable Indices、
4.1.3 Pointers to strings）的 Go 等价面：

- **栈操作**：`Push(v)` / `Pop(n)` / `Top()` / `Get(i)` / `Set(i, v)`
  / `SetTop(n)` / `Insert(i)` / `Remove(i)` / `Type(i)`
  （lua/api.go:47-196）。`SetTop`/`Pop`/`Remove` 遵循官方口径——
  lua_pop IS lua_settop(-(n)-1)（lua.h:405）、lua_remove IS rotate +
  lua_pop(1)（lua.h:403），三者经同一 close-aware settop 实现
  （`lua/doc.go` «Stack operations»）；截断区域执行被弹出值的
  `<close>` 终结器。
- **索引口径**（官方 4.1.2）：镜像官方 index2stack（lapi.c:93-107，
  2026-12-18 探针对参考构建钉住）——正索引 = 函数槽位 + index；
  native 帧内 index 1 = 首实参；负索引自顶计数（-1 = 栈顶）；
  index 0 与越界无效——golua54 **校验并报告**（官方依赖 debug-build
  断言，golua54 不依赖断言路径）。
- **栈大小**（官方 4.1.1）：上限语义以官方手册为准；golua54 资源
  限制面见 §4.8 与 [limits.md](../api/limits.md)。
- **字符串指针**（官方 4.1.3）：Go 字符串不可变且由 GC 管理，无
  指针 API 对应物；字符串经 `Get(i).Str()` 路径
  （[values.md](../api/values.md)）。

## 4.2 C Closures → Go 闭包（GoFunc）

官方 `lua_CFunction`/`lua_pushcclosure` 的 Go 等价面：

- `Register(name string, fn GoFunc) error`（library.go:187）——全局
  注册（命名/覆盖口径钉住：TestRegisterNaming/TestRegisterOverwrite）。
- `NewFunction(fn GoFunc) (Value, error)`（library.go:210）——闭包
  值化，供栈交换。
- **GoFunc 契约**：实参经索引口径读取、失败返回 error、panic 在
  保护边界转换为 Lua error（ADR-0008）——契约全文见
  [calling.md](../api/calling.md) «GoFunc 契约»。
- 内部 seam：`internal/runtime.NativeFunc`（stdlib 十库即以此构建，
  见第 06 章）。

## 4.3 Registry（注册表）

官方 `LUA_REGISTRYINDEX`/`luaL_ref` 族的 Go 等价面（lua/ref.go）：

- `Registry() Value`（ref.go:39）——注册表伪索引。
- `Ref(v Value) (RegistryRef, error)`（ref.go:68）——锚定值。
- `Unref(ref RegistryRef) error`（ref.go:119）、
  `GetRef(ref RegistryRef) Value`（ref.go:142）。

## 4.4 Error Handling in C → Go 错误模型

官方 4.4（含 4.4.1 Status Codes）的 Go 等价面：

- **状态码**（官方 4.4.1）：`ThreadStatus` 六常量逐字镜像官方
  lua.h:49-54——`StatusOK`(LUA_OK)/`StatusYield`(LUA_YIELD)/
  `StatusErrRun`(LUA_ERRRUN)/`StatusErrSyntax`(LUA_ERRSYNTAX)/
  `StatusErrMem`(LUA_ERRMEM)/`StatusErrErr`(LUA_ERRERR)
  （lua/coroutine.go:17-22）。
- **错误类型**（lua/errors.go）：`ErrStateClosed`（:15）、
  `*OpError`（:22，操作上下文）、`*TypeError`（:42，类型失配）、
  `*Error`（:76，Lua error 值 + 可选 cause；`Unwrap` 支持
  errors.Is 穿透）。
- **保护调用**：`PCall(fn Value, args ...Value)`（execute.go:66）、
  `Call(name string, args ...Value)`（execute.go:43）；顶层执行
  `DoString`/`DoFile`（execute.go:115/132）。
- **panic 边界**：Go panic 不作为全部错误语义——仅在保护边界捕获
  并转换（ADR-0008；errors.go `classifyBoundaryError` 口径）。
- 错误通道映射、traceback 口径、取消/预算 cause 链 →
  [errors.md](../api/errors.md)。

## 4.5 Handling Yields → 协程句柄

官方 `lua_yield`/`lua_checkstatus` 面的 Go 等价面（lua/coroutine.go）：

- `CreateThread(body Value) (*State, error)`（:52）、
  `Resume(co *State, args ...Value) ([]Value, ThreadStatus, error)`
  （:136）、`Yield(args ...Value) error`（:242）、
  `IsYieldable() bool`（:303）、`CloseThread(co *State) error`
  （:328）。
- **跨 Go 边界 yield**：GoFunc 契约允许受控 yield（yield 重入完成
  经 wire seam；[calling.md](../api/calling.md)）。
- **生命周期注册差异**：官方对 use-after-lua_close 未定义；
  golua54 定义之——COROUTINE 句柄 Close 仅标记该句柄，组回收归
  main 句柄职责，协程自身生命周期 GC 管理（`lua/doc.go`
  «Lifecycle»；embedding.md 登记）。

## 4.6 Functions and Types（函数与类型）

官方 `lua_type`/`lua_objlen`/`lua_t*` 查询与 table/userdata 访问面
的 Go 等价面：

- **类型词表**：`Type` 枚举 = 官方 lua_T\* 词表——
  `TypeNone`(LUA_TNONE, -1)/`TypeNil`/`TypeBoolean`/`TypeNumber`/
  `TypeString`/`TypeTable`/`TypeFunction`/`TypeUserData`/`TypeThread`
  （lua/value.go:16-24）；`Type()`/`TypeName()` 官方名称口径
  （value.go:33/118/121；values.md 词表全节）。整数与浮点内部两种
  kind、对外同为 `TypeNumber`（`IsInteger` 细分）。
- **查询族**：栈级 `IsNone/IsNoneOrNil/IsNil/IsBoolean/IsNumber/
  IsString/IsTable/IsFunction/IsUserData/IsThread/IsInteger`
  （api.go:196-256）；值级 `Value.Is*` 同词表（value.go:128-186，
  含 `IsTrue`/`IsFalse`）。
- **校验族**：`CheckInteger(i) (int64, error)`（api.go:257）、
  `CheckNumber(i) (float64, error)`（:288）、`CheckString(i)
  (string, error)`（:321）——官方 luaL_check\* 语义，失败返回
  error；边界值（大整数/NaN/Infinity/NUL）口径见 values.md。
- **表访问**：宿主侧经 metamethod-aware seam（`GetIndexed`/
  `SetIndexed`，官方 lua_geti/lua_seti lapi.c:695-709/877-893 镜像，
  library.go `tableAccess` 注释）；全局读写 `Gets`/`Sets`
  （library.go:72/94，元方法口径与 raise 口径钉住：
  TestGetsSetsMetamethodCaliber/TestGetsSetsRaiseCaliber）。
- **Userdata**：`NewUserdata(payload any)`（userdata.go:25）——
  Go payload 封装；元数据 golden 钉住（TestUserdataMetatableGolden）。
- **加载**：`LoadString(src)`/`LoadFile(filename)`/`LoadReader(r,
  chunkname, mode)`（load.go:31-65）——文本/字节码双模式与
  mode 口径见 load.go 与第 07 章（luac 产物互操作，
  ADR-0007）。

## 4.7 The Debug Interface → Hook 接口

官方 `lua_sethook`（mask/count）面的 Go 等价面：

- `SetHook(fn HookFn, mask, count int) error`（lua/hook.go:73）——
  hook 事件词表与官方一致（debug 库 hookNames 镜像 ldblib.c:324-325：
  "call"/"return"/"line"/"count"/"tail call"）；firing golden、
  脚本捕获、线程视图测试钉住（hook_test.go）。
- debug 库全表面（17 函数）→ 第 06 章 §6.10。

## 4.8 golua54 特有表面（无官方对应，注册在案）

以下表面官方 C API 无对应物，属 golua54 设计扩展
（[ADR-0010](../adr/ADR-0010-security-resource-limits.md)、
[SECURITY.md](../../SECURITY.md)）：

- **Options**：`WithContext(ctx)`（取消绑定——ctx 到期中止求值，
  错误携带 ctx error，errors.Is 穿透边界）、`WithStdin/WithStdout/
  WithStderr`（官方 stdio 口径缺省绑定进程 os.Stdin/Stdout/Stderr，
  doc.go «Lifecycle»）。
- **资源限制**：`WithLimits(l Limits)`（limits.go:174）——预算字段
  表与持续性分档见 [limits.md](../api/limits.md)。
- **能力裁剪**：`WithCapabilities(c Capabilities)`（capabilities.go:96）
  ——SEC-003 能力三面消息与 CLI `--sandbox` 口径见 limits.md 与
  SECURITY.md；「禁用几个库」不等于完整沙箱（第 01 章 §1.3）。
- **Close 后行为二分**（注册差异）：官方 use-after-close 未定义；
  golua54 定义——变更操作返回 `ErrStateClosed`、查询返回空态值
  （Top()==0、Get→Nil、Type→TypeNone、Is\*→false），永不 panic
  （doc.go «Lifecycle»；state.md «Close 后行为二分»）。