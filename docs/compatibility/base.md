# base 库兼容矩阵（Lua 5.4.9 基准）

STD-001 专矩阵（language.md 标准库行指向本文件）。状态图例：
✅ 已实现且有测试证据 | ❌ 明确不支持（边界）| 🚧 开发中。
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

探针电池位置：`testdata/scripts/base_lib/`（b1-b8，goldens 官方
5.4.9 **先捕获**，md5 防漂移守卫内嵌于 Go 测试（integration/
differential 双份 md5 map）；b6（warn 协议）golden = **stderr** 捕获
——官方 warning 默认写 stderr；b8（未捕获错误）无 golden——其通道为
装饰 stderr 首行 + exit 码，仅差分对比。e2e 电池 =
tests/integration/std001_base_test.go（s01-s06，官方捕获字节一致）。

架构：base 库 = luaopen_base 表面，四个文件镜像 lbaselib.c——
library.go（纯值/迭代器/原始访问器全局 + openBaseRegs 按 base_funcs[]
注册序 lbaselib.c:506-530）、protect.go（error/pcall/xpcall 保护调用族
luaB_error:114-124 / finishpcall:461-470 / luaB_pcall:472-481 /
luaB_xpcall:487-501）、render.go（print/tostring/warn 渲染族
luaB_print:24-37 / luaB_tostring:503-507 / luaB_warn:45-55 +
luaL_tolstring lauxlib.c:911-945 + warnf 组成协议——
State.Warn/SetWarnFunction/WarnError 在 runtime/gcfin.go，**GC-006
warn 通道顺延闭合**）、load.go（load/loadfile/dofile 参数层，主体
internal/loader，随 STD-006）；collectgarbage.go 骑 runtime lua_gc
镜像（GC-003）。错误通道 = luaError（luaL_error 口径：Where(1) 调用帧
装饰 + Raise）；**C 帧 raise 时即裸**——luaL_where(L,1)（lauxlib.c:
235-243）对 C 调用帧返回 ""，消息无 "src:line:" 前缀；未捕获输出的
traceback 才来自 CLI msghandler（lua.c:135-147，只 APPEND 不添加位置
前缀）。装饰不对称两侧核实：VM OP_SETTABLE 在 Lua 帧内 = 装饰
（"rk2.lua:1: table index is nil"）、rawset C 帧 = 裸。

## 宿主保真（tests/harness）

1. **裸态几何**（internal/stdlib/base 单元）：callBase/callBaseErr
   直驱 native——裸 State Ci().Func=0，GetTop = L.top - (Ci().Func+1)，
   stackArg 以 GetTop 判缺参；错误消息按裸口径（C 帧 raise 无装饰，
   p39/p41b 约定——callBaseErr 注释引官方归属）。
2. **装饰几何**（integration/differential）：harness runner +
   package.loaded 填充随 STD-009（debug.md 宿主保真节）——Lua 帧
   错误得 "(command line):N:" 装饰，装饰在 raise 时经 luaL_where 添加。

## 表面矩阵

| 表面 | 状态 | 证据 | 备注 |
|---|---|---|---|
| base 表 23 名（assert/collectgarbage/dofile/error/getmetatable/ipairs/loadfile/load/next/pairs/pcall/print/warn/rawequal/rawlen/rawget/rawset/select/setmetatable/tonumber/tostring/type/xpcall，官方 base_funcs[] 注册序 lbaselib.c:506-530）+ _G/_VERSION | ✅ | b1_surface golden + s01-s06 + live 差分；TestOpenBase（注册序 + _G + _VERSION 字面量） | openBaseRegs 镜像注册序；返回全局表（luaopen_base 语义 lbaselib.c:537-548） |
| type / tonumber（标准 + base 进制） | ✅ | b1 golden + TestTypeNative/NumberNative{Standard,Base,Base2,StringBase}/BStr2Int | 核心随 b3ec4a7；base 进制臂 luaB_tonumber base 参数逐字 |
| assert / select | ✅ | s 电池 + TestAssertNative/SelectNative/WantName | assert raise = 消息原样 + 消息对象透传；select '#' 与负索引逐字 |
| getmetatable / setmetatable | ✅ | s 电池 + TestGetmetatable{,Userdata}/SetmetatableNative | f08 消息闭合；保护表 __metatable 臂；setmetatable 返回首参 + nil 移除 |
| rawequal / rawlen | ✅ | s 电池 + TestRawequalNative/RawlenNative | 原始相等/长度（元方法不感知） |
| rawget / rawset（含键错误保真） | ✅ | s 电池 + TestRawgetRawsetNative + **TestRawsetNativeKeyErrors**（d8c52eb） | **保真 fix d8c52eb**：nil/NaN 键错误 = 可捕获 LUA 错误（官方 luaH_newkey→luaG_runerror）——*table.Error 曾以 Go 错误逃逸 pcall 边界；现 L.RaiseRunError 与 VM rawSet 同通道（exec_table.go:62-73）；缺参词表官方探针先捕获（"table expected, got no value"/"value expected"）；回归双层（裸单元 + s02 集成 golden "false\ttable index is nil"） |
| next / pairs（__pairs 元方法）/ ipairs | ✅ | s 电池 + TestNextNative/PairsNative{Default,Metamethod,MetamethodError}/Ipairs{NativeShape,AuxIteration,AuxIndexMetamethod,AuxErrors} | pairs __pairs 分支 = push pm + self + L.Call(funcIdx,3) 返回 3；raising __pairs  unprotected 传播（官方探针 "pm boom"）；ipairs 逐字随 3f53a5d（luaL_intop 回绕/GetIndexed 感知/1、2 结果协议） |
| error（level 0-4 + (int) 截断 + 对象臂） | ✅ | b2_error_levels golden + TestErrorNative{BadArgumentLevels,AcceptedLevels,Objects} | level = (int)luaL_optinteger(2,1)——官方 32 位截断探针钉（2147483648→裸、-2147483649→裸、INT64_MAX→裸、4294967296→裸）；字符串对象 + 正 level → luaL_where 装饰；level 2-4 traceback 追加 |
| pcall / xpcall（finishpcall 几何） | ✅ | b3_pcall_xpcall golden + TestPcallNativeChecks/XcallNativeChecks/PcallXcallResultFlow | 保护调用 + msgh（xpcall 第二参）+ finishpcall 结果协议；handler 错误经 pcall 边界 |
| print（多参渲染 + 中程 raise） | ✅ | b4_print golden + TestPrintNative | 每参 luaL_tolstring、首参前无分隔其余 "\t"、尾 lua_writeline；n==0 → 裸换行；raise 发生在写入中途（官方序）；输出走 L.Stdout() 宿主通道 |
| tostring（__tostring + 默认臂 + 引用类型指针臂） | ✅（记录形） | b5_tostring golden + TestToString{NativeScalars,Metamethod,ReferenceKinds,StringMetatable} | __tostring = RAW getmetafield（__metatable 锁定仍可触发）+ 无函数检查（"attempt to call a number value"）+ 结果须 isstring（数字经末臂转换）；引用类型 "%s: %p" 臂——**登记口径 cg06**：指针 = v.Object()（ADR-0002 一对象一身份），形状 "%s: 0x..." 可移植、绝对值跨实现不可比 |
| warn（checkstring 先行 + warnf 组成协议） | ✅ | b6_warn_protocol golden（**stderr** 捕获）+ b7_warn_checks + TestWarnNative{Checks,Channel} | luaB_warn:45-55——全部参数先 luaL_checkstring（"string expected, got X"；"warn(\"a\", true) 写入 NOTHING" 探针钉），再 lua_warning(part, tocont) 逐参组成（warn("a","b") → "Lua warning: ab"）；协议通道 = State.Warn/SetWarnFunction/WarnError（runtime/gcfin.go:401-508，GC-006 闭合）；CLI -W flag 宿主接线随 Phase 10 |
| load / loadfile / dofile（load_aux 参数层） | ✅ | p 电池（STD-006）+ load_test.go 全电池（TestLuaTolstring/OptStringDefault/EnvOrDefault/LoadAux/LoadNative{String,Reader}Path/LoadfileNativeFile/DofileNative） | 两结果协议（成功 1 fn / 失败 nil+错误）；reader 协议违例 = "(nil, \"reader function must return a string\")" 对（protected-parser 同构 loader.go:165-204——raise 被捕获转换、非 Go 错误）；dofile raise 形（lua_error lbaselib.c:418-419）；**stdin 臂注记**：LoadStdin 读进程 os.Stdin 镜像官方 C stdin（lauxlib.c:803-806），单元测试不可重定向——stdin 通道由 STD-006 差分三通道钉 |
| collectgarbage（选项矩阵 + 参数 choreography） | ✅ | collectgarbage_test.go 15 测试（Default/Control/Count/Step/SetPause/ModeNames/IncParams/Generational/InvalidOption/OptIntegerVocabulary/NilArguments/GenerationalModeName/InternalStopNil 等） | 官方 gcOpts/gcOptsNum 逐字（lbaselib.c:200-203）+ luaL_checkoption 零基索引；随 GC-003 |
| 未捕获错误通道 | ✅（记录形） | b8 差分专属（无 golden） | 装饰 stderr 首行 + exit 码两侧一致；traceback 追加 = CLI msghandler（Phase 10） |
| 原生 C 动态扩展 | ❌ 边界 | KI-001/ADR-0010（既有登记） | 与 base 无交互面；loadlib 边界见 package.md |

## 登记口径（非 KI 级偏差）

1. **cg06 指针口径**：tostring/print 引用类型指针臂渲染 v.Object()
   （ADR-0002 身份）而非 lua_topointer C 指针——形状可移植、绝对值
   跨实现不可比；电池以 type()/形状钉（count caliber），不比指针值。
2. **无限 reader 悬挂 = 同构保真**：load(function() return 42 end)
   数字每调强转、永不 nil → 官方悬挂（探针进程 kill -9 核实）；
   golua54 无守卫镜像同行为——**无守卫即正确保真**，非缺陷。
3. **warn 默认通道**：官方无 handler 时 warning 写 stderr（b6 golden
   = stderr 捕获）；宿主 handler 切换协议（SetWarnFunction）与 CLI
   -W flag 完整接线随 Phase 10。
4. **函数名口径**：消息中函数名 = 注册全局名字面量（官方经
   lua_getinfo "n" + pushglobalfuncname 回退）——局部别名调用仍报注册
   名（常见形）；funcnamefromcode 全推导机器随 Phase 10（KI-028 族）。

## 验证证据（2026-12-18 实测）

- **构建/静态**：go build ./...；go vet ./...；gofmt -l（清洁）；
  CGO_ENABLED=0 CLI 构建。
- **测试**：go test ./... 全绿。
- **golden 电池**：b1-b8 字节一致（md5 双守卫 integration/
  differential；b6 golden = stderr 捕获；b8 差分专属无 golden）；
  s01-s06 e2e 官方捕获字节一致（s02 含 rawset 键错误 pcall 行，
  fix 后官方核实字节一致）。
- **live 差分**：8 探针两侧字节一致（官方 5.4.9 参考构建在位）。
- **覆盖**：base 包 81.0% → **93.0%** ≥85%（§7 标准库目标）；剩余 =
  不可达 Push-failure 臂 + LoadStdin 进程 stdin 臂（上文注记 3 域）。
- **commit 链**：d350f5e（A 库 + harness——protect/render 族迁入 +
  warn 通道）、b797e8b（B golden 电池）、ca86ff6（C live 差分）、
  **d8c52eb（rawset 键错误保真 fix + 回归）**、8ccb48e（D 覆盖电池
  ——load_test.go 新 + pairs/rawget/rawset 扩展）。