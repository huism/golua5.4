# 05 — The Auxiliary Library（辅助库）

> 对应官方 Lua 5.4 手册第五部分 "5 – The Auxiliary Library"
> （luaL_\* 家族，官方 §5.1 Functions and Types）。golua54 无单一
> 「辅助库包」——官方 luaL_\* 类别的等价面分布于 `lua` 包各文件与
> internal seam；本章镜像官方类别映射 Go 等价面，无等价物者明示
> 边界。官方未公开/异名表面的逐项登记在
> [embedding.md](../compatibility/embedding.md) «未公开表面登记»，
> 本章不逐条罗列。
> 依据（提取 2026-12-20）：lua/{library,ref,value,userdata,load,
> errors,api}.go 导出面、[ADR-0006](../adr/ADR-0006-embedding-api.md)、
> [docs/api/](../api/README.md) 五指南。

## 5.1 库打开（官方 luaL_openlibs / luaL_requiref）

- golua54：`OpenLibs(names ...string) error`（lua/library.go:287）、
  `OpenBaseLibs() error`（:366）——镜像官方 luaL_openlibs
  （linit.c:57，loadedlibs 十库表与注册顺序）；语义钉住：
  TestOpenLibsFull/TestOpenLibsOfficialOrder/TestOpenLibsSubset/
  TestOpenLibsUnknownName/TestOpenLibsTwice（library_test.go）。
- 十库名面（官方 LUA\_\*LIBNAME，linit.c loadedlibs 对照）：
  `base`、`package`、`coroutine`、`table`、`io`、`os`、`string`、
  `math`、`utf8`、`debug`——各库函数面见第 06 章。
- require 机制与 package 表面 → 第 06 章 §6.3。

## 5.2 全局与字段访问（官方 lua_getglobal/setglobal、luaL_getmetafield 类）

- `Gets(name string) (Value, error)` / `Sets(name string, v Value)
  error`（library.go:72/94）——官方 getglobal/setglobal 口径 +
  元方法语义（calling.md «全局元方法口径»；raise 口径与元方法
  golden 钉住）。
- `GetMetatable(v Value) Value` / `SetMetatable(v Value, mt Value)
  error`（userdata.go:48/94）。
- 表访问 seam：metamethod-aware `GetIndexed`/`SetIndexed`（官方
  lua_geti/lua_seti，lapi.c:695-709/877-893 镜像；library.go
  `tableAccess`——protectedCall 包裹，元方法 raise 泄漏帧至保护
  边界的口径与官方 longjmp 一致）。

## 5.3 注册（官方 lua_register / luaL_setfuncs / luaL_register）

- `Register(name string, fn GoFunc) error`（library.go:187）——
  注册命名与覆盖口径钉住（TestRegisterNaming/
  TestRegisterOverwrite）。
- `NewFunction(fn GoFunc) (Value, error)`（library.go:210）——
  GoFunc 值化（契约见 calling.md）。

## 5.4 参数校验（官方 luaL_check\* / luaL_argcheck 族）

- `CheckInteger` / `CheckNumber` / `CheckString`（api.go:257/288/
  321）——官方 luaL_checkinteger/checknumber/checkstring 语义；
  失败返回 error（错误形状 `*TypeError`，errors.go:42；
  TestTypeErrorShape 钉住）。
- 词表与边界值口径（NaN/Infinity/大整数/NUL/负索引）→
  [values.md](../api/values.md) «Check\* 族»；
  TestCheckNaNAndInfinity/TestCheckNegativeIndex 钉住。

## 5.5 引用与注册表（官方 luaL_ref / luaL_unref）

- `Ref(v Value) (RegistryRef, error)`（ref.go:68）、
  `Unref(ref RegistryRef) error`（:119）、`GetRef(ref) Value`
  （:142）、`Registry() Value`（:39）。

## 5.6 加载与执行（官方 luaL_loadfile / luaL_loadstring / luaL_dofile 族）

- 加载：`LoadString` / `LoadFile` / `LoadReader(r, chunkname,
  mode)`（load.go:31-65）。
- 执行：`DoString(src) error` / `DoFile(filename) error`
  （execute.go:115/132）；带保护语义的调用 `PCall`/`Call`
  （execute.go:66/43）。
- 字节码模式（文本/预编译 chunk）与 luac 产物互操作 → 第 07 章、
  [ADR-0007](../adr/ADR-0007-bytecode-format.md)。

## 5.7 错误与诊断（官方 luaL_error / luaL_traceback 族）

- GoFunc 内 raise：返回 error 或经 panic 边界转换（ADR-0008）——
  错误通道映射见 [errors.md](../api/errors.md)。
- 错误类型：`*Error`（Lua error 值 + cause 链，`Unwrap` 穿透）、
  `*OpError`、`*TypeError`、`ErrStateClosed`（errors.go）。
- traceback 口径：debug 库（第 06 章 §6.10）+ errors.md。

## 5.8 无等价物项（注册边界）

- **luaL_Buffer（字符串缓冲）**：Go 字符串不可变且 GC 管理，无
  buffer API 对应物；字符串拼装在宿主侧以 Go 语义完成。
- **字符串指针族（lua_tolstring 临时指针口径）**：无 Go 对应；
  经 `Value.Str()`（第 04 章 §4.1）。
- **C 动态库面（官方 loadlib 的 dlopen/LoadLibrary 路径）**：硬
  边界——`package.loadlib` 返回明确错误、绝不伪造（第 01 章
  §1.3；第 06 章 §6.3；
  [package.md](../compatibility/package.md)）。
- 其余官方辅助表面（构造 helper、where 族等）的等价/登记状态：
  以 [embedding.md](../compatibility/embedding.md) «未公开表面
  登记» 为准。