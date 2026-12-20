# 02 — Basic Concepts（基础概念）

> 对应官方 Lua 5.4 手册第二部分 "2 – Basic Concepts"（§2.1–2.6）。
> 依据（提取 2026-12-20）：ADR-0002/0003/0004/0005/0008/0012、`lua`
> 包导出面（lua/*.go）、internal/gc、
> internal/stdlib/base/collectgarbage.go、
> internal/stdlib/string/metamethods.go、
> [gc-memory.md](../compatibility/gc-memory.md)。语言语义以官方手册为
> 权威；本章记录 golua54 实现面与注册差异指向。

## 2.1 Values and Types（值与类型）

官方八类型：`nil`、`boolean`、`number`、`string`、`table`、`function`、
`userdata`、`thread`；`number` 含整数与浮点两种表示（5.4 中两者是不同
的类型细分，混合运算规则见官方 §3.4.3 与本手册第 03 章）。

**golua54 实现面**：

- `Value` 为显式 tagged 结构（无 unsafe）：nil / bool / int64 / float64
  / \*Object——见
  [ADR-0002](../adr/ADR-0002-value-representation.md)。整数与浮点是
  不同 kind，`IsInteger` 精确区分。
- 类型词表与官方 `lua_type` 名称一致（"nil" "boolean" "number"
  "string" "table" "function" "userdata" "thread"）；Type/TypeName 与
  转换全表见 [api/values.md](../api/values.md)。
- `Table` 为 array+hash 混合实现，Go map 仅作组成部分
  （[ADR-0003](../adr/ADR-0003-table-implementation.md)）。
- Go 交互：构造器 `Nil()/Bool()/Int()/Float()/Str()`；读取
  `v.Int()/Float()/Str()/Bool()/Userdata()`；校验族
  `CheckInteger/CheckNumber/CheckString`（官方 luaL_check\* 词表口径，
  失败返回 error 而非 panic——api/values.md）。
- 数值语义细节（整数除法 `//`、位运算、字符串强制转换、整数/浮点
  混合）→ 第 03 章 §3.4；特性状态面以
  [language.md](../compatibility/language.md) 为准，语料 p10（数值
  语义）差分钉住。

## 2.2 Environments and the Global Environment（环境与全局环境）

官方语义（手册 §2.2 权威）：每个函数携带 `_ENV` upvalue；全局环境是
普通表（`_G`）；加载 chunk 可指定环境。

**golua54 实现面**：`_ENV` 由编译器支持（internal/compiler）；
`require` 注册于全局表（镜像官方 loadlib.c:752-754 口径——
internal/stdlib/package/package.go）；CLI `arg` 表构建镜像 lua.c:180-190
（cmd/lua/main.go `createargtable`）。环境相关特性的逐项状态面以
language.md 为准。

## 2.3 Error Handling（错误处理）

官方语义（手册 §2.3 权威）：error 值可为任意类型；`error` 抛出；
`pcall`/`xpcall` 提供保护调用边界，message handler 附加信息。

**golua54 实现面**
（[ADR-0008](../adr/ADR-0008-error-handling.md)）：

- Lua error 值 + 保护调用边界为主语义；panic/recover 不作为全部错误
  语义——Go panic 仅在保护边界被捕获并转换。
- Go 侧错误映射：`*lua.Error` / `*lua.OpError` / `*lua.TypeError`
  （lua/errors.go；错误通道与 traceback 口径见
  [api/errors.md](../api/errors.md)）。
- `error`/`pcall`/`xpcall`/`warn`/`print`/`tostring` 等 STD-001 族已
  实现（base 库注册表镜像 lbaselib.c:506-530 顺序）。
- `debug.traceback` 口径 → 第 06 章 §6.10。

## 2.4 Metatables and Metamethods（元表与元方法）

官方 5.4.9 源码元方法名全集（27 个，`grep '"__' src/*.c *.h` 提取，
2026-12-20）：`__add __sub __mul __mod __pow __unm __div __idiv`
（算术）、`__band __bor __bxor __bnot __shl __shr`（位）、`__concat
__len __eq __lt __le`、`__index __newindex __call __close __name
__gc`，以及 `__tostring __pairs __metatable __mode`。

**golua54 实现面**（已核实部分）：

- string 类型元表：八个算术元方法
  （internal/stdlib/string/metamethods.go，镜像 lstrlib.c:1851-1863；
  标准构建不定义 `LUA_NOCVTS2N`，字符串→数字强制转换生效——
  `"10" + 5 == 15` 有探针钉住）+ `__index` → string 库。
- 文件对象元方法：`__index`/`__gc`/`__close`/`__tostring`（io 库，
  镜像官方 liolib.c 文件元表）。
- `__close`：to-be-closed 变量（`<close>`）已实现——语料 p09
  （const·close）差分钉住。
- 其余元方法的实现状态与注册偏差 →
  [language.md](../compatibility/language.md) «登记偏差索引»
  （DOC-002 已逐行复核并附证据）。

## 2.5 Garbage Collection（垃圾回收）

官方双模式：incremental 与 generational（§2.5.1/§2.5.2）；GC 元方法
`__gc`（§2.5.3）；弱表（§2.5.4）。

**golua54 实现面**
（[ADR-0004](../adr/ADR-0004-gc-strategy.md) +
[ADR-0012](../adr/ADR-0012-gc-billing-caliber.md)）：

- 模型：Lua 层可达性追踪 + mark/sweep；Go GC 负责物理回收。
- 增量引擎：GC-001（对象头 + 分配簿记 + allgc 链 + Root 集 +
  停止世界原子 mark/sweep）与增量 cycle（镜像 lgc.c 步进粒度）。
- 分代引擎：GC-004 已实现——age 位（G_NEW/G_SURVIVAL/G_OLD0/G_OLD1/
  G_OLD/G_TOUCHED1/G_TOUCHED2）+ 写屏障 + entergen/enterinc/
  changemode（镜像 lgc.c:1333-1373）；模式切换有探针 cg05b 钉住
  （generational↔incremental 交替与官方参考实现行为一致）。
- `collectgarbage`：GC-003——luaB_collectgarbage（镜像
  lbaselib.c:199-251）+ lua_gc 镜像（全 10 选项；
  "generational"/"incremental" 模式字符串——
  internal/stdlib/base/collectgarbage.go）。
- Finalizer：GC-006——`__gc` 可终结对象集核实 + finobj/tobefnz 链。
- 弱表：GC-005——weak key/value/both + kpair/kepair（ephemeron）
  语义 + setmetatable weak mode 路径（ltm.c 核实）。
- `collectgarbage("count")` 计费口径：ADR-0012 +
  [gc-memory.md](../compatibility/gc-memory.md)（TD-005/KI-017
  登记）。

## 2.6 Coroutines（协程）

官方库面（lcorolib.c 基准，8 函数）：`coroutine.create`、
`coroutine.resume`、`coroutine.yield`、`coroutine.status`、
`coroutine.wrap`、`coroutine.isyieldable`、`coroutine.close`、
`coroutine.running`。

**golua54 实现面**：

- 模型：显式 VM 状态挂起/恢复
  （[ADR-0005](../adr/ADR-0005-coroutine-model.md)）；协程句柄与主
  线程同属一个 State 组（生命周期与 GC 组语义见 `lua/doc.go`
  «Lifecycle»）。
- 库面：8 函数全集注册（internal/stdlib/coroutine/library.go，镜像
  官方注册顺序）。
- Go 嵌入：`CreateThread/Resume/Yield/IsYieldable/CloseThread`
  （lua/coroutine.go）；跨 Go 边界 yield = GoFunc 契约
  （[api/calling.md](../api/calling.md)）。
- 协程在官方 C API 对照面 →
  [embedding.md](../compatibility/embedding.md) «Userdata / Registry /
  协程 / Hook»。