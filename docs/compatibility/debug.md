# debug 库兼容矩阵（Lua 5.4.9 基准）

STD-009 专矩阵（language.md 标准库行指向本文件）。状态图例：
✅ 已实现且有测试证据 | ❌ 明确不支持（边界）| 🚧 开发中。
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

探针电池位置：`testdata/scripts/debug_lib/`（d1-d9，goldens 官方
5.4.9 **先捕获**，md5 防漂移守卫内嵌于 Go 测试（integration/
differential 双份 md5 map）；探针为纯计算/输出——无文件系统副作用，
golua54 侧无需临时目录，官方侧仍得一个新目录（chunk 名 = 裸 "dN.lua"
匹配 harness 的 "@dN.lua" short_src））。d9（未捕获错误）无 golden——
其通道为装饰 stderr 首行 + exit 码，仅差分对比。

架构：debug 库为 debug API 的 Lua 面向表面，骑在 runtime 内省原语
（GetStack/GetLocal/SetLocal/GetUpvalue/SetUpvalue/UpvalueID/
UpvalueJoin/GetInfo——debuginfo.go）与 hook 机制（SetHook/GetHook*/
HookDispatch——hook.go）之上，镜像 ldblib.c 骑 ldebug.c/lapi.c 的方式。
getinfo/getlocal/setlocal 的栈几何（treatstackoption 旋转、'>' 函数
参数、"" = NULL 约定）逐字 ldblib.c；offset 映射见 runtime/debuginfo.go。
hook 机制：HOOKKEY registry 表（弱键）映射 thread → Lua hook 函数；
runtime 安装的 hook 为 hookSentinel（db_gethook 以指针身份判别 external
hook）；makemask/unmakemask 为 ldblib.c:342-362 掩码编解码。traceback
消费 luaL_traceback（lauxlib.c:131-160）：lastlevel 指数+二分搜索、
limit2show 21 帧阈值、skipping/tail-call 标记、pushglobalfuncname 经
package.loaded 扫描命名帧。参数错误名通道骑 STD-007 A1 seam
（runtime.State.ArgName）：普通 Lua 调用点解析为裸字段名；NULL 臂回退
限定 "debug.<name>"。

## 宿主保真（tests/harness）

debug 库的可观测行为依赖两个宿主结构，harness 均镜像官方：

1. **pmain-mirror runner**（runChunk）：官方解释器自 C 主体 'pmain'
   （lua.c:634-676，main() 经 lua_pcall 调用 lua.c:682）内执行主 chunk，
   故 Lua 代码可见的底部帧为一个 C 帧——debug.traceback 渲染
   "\t[C]: in ?"（funcinfo C 臂，source "=[C]" ldebug.c:260-266），层数
   查询（getinfo levels、luaL_where）计入它。harness 以 runner native
   重现该结构（chunk 闭包为其单参数，经普通调用路径执行——nCCalls 2，
   同官方 pmain + docall 对）。
2. **package.loaded 填充**（NewEnv）：官方 luaL_openlibs 经 luaL_requiref
   （linit.c:41-57 + lauxlib.c:996-1013）"require" 每个已加载库，注册
   LOADED[modname] = 模块表并设全局。harness 注册同一库集为全局，故镜像
   LOADED 半：package.loaded 得 _G（luaopen_base 返回全局表 lbaselib.c:
   537-548）+ 每个库表。两个可观测后果均匹配官方：debug.traceback 的
   pushglobalfuncname（lauxlib.c:79-100）扫描此表命名帧（无 _G 条目则库
   C 帧渲染 "in ?" 而官方渲染 "in function '<name>'"），且 require 库名
   短路到注册表而非搜索文件（ll_require loadlib.c:648-654）。

## 表面矩阵

| 表面 | 状态 | 证据 | 备注 |
|---|---|---|---|
| debug 表 17 名（debug/getuservalue/gethook/getinfo/getlocal/getregistry/getmetatable/getupvalue/upvaluejoin/upvalueid/setuservalue/sethook/setlocal/setmetatable/setupvalue/traceback/setcstacklimit，官方 dblib[] 注册序） | ✅ | d1_surface golden + e2e + live 差分；TestDebugSurface 排序键钉 | 注册序 = 官方（library.go dblib 序）；NewLib = luaopen_debug 表面 |
| debug.getinfo（函数形 + 层形 + "flnSrtu" 选项矩阵 + '>' 函数参数臂） | ✅ | d2/d3 golden + e2e + TestDebugGetInfoShapes/ThreadInfoForms | checkstack(L1,3) → '>' argcheck；函数形（isFunction 臂 pushvalue+xmove）/层形（getstack 失败→pushfail nil；getinfo 失败→argerror "invalid option"）；表填充序 S,l,u,n,r,t,**L 然后 f**；'L' activelines Lua 函数 vs C 函数 nil |
| debug.getlocal / setlocal（活动帧局部，含协程挂起体） | ✅ | d4 golden + e2e + TestDebugLocalShapes/ThreadLocals | nvar=checkinteger 先；函数形（name only，C 函数→nil）/层形（getstack 失败→argerror "level out of range"；name→xmove+pushstring+Rotate(-2,1)→2 结果，NULL→pushfail）；挂起协程体 level 1 可查（secret→42；setlocal 99 → resume 见 99） |
| debug.getupvalue / setupvalue / upvalueid / upvaluejoin（checkupval） | ✅ | d5 golden + e2e + TestDebugUpvalueShapes | checkupval：checkinteger(argnup)→checktype(argf,FUNCTION)→upvalueid；pnup 臂 argcheck "invalid upvalue index"；upvalueid 为 lightuserdata（id token）；join 熔合两闭包共享一上值 |
| debug.getuservalue / setuservalue（userdata 用户值） | ✅ | e2e + TestDebugUserValueShapes + internal TestUserValueHasArms | optinteger 默认 n=1；非 userdata→pushfail；getiuservalue!=TNONE→(value,true) 2 结果，else 1 结果；setiuservalue 失败（n 越界）→pushfail；io.tmpfile() nuvalue=0 → 两侧同失败（**非分歧**）；has-value 臂为宿主领域（lua_newuserdatauv seam，纯 Lua 不可达——5.4 无 newproxy） |
| debug.gethook / sethook（HOOKKEY registry 表 + hookSentinel） | ✅ | d8 golden + e2e + TestDebugHookShapes/HookFiring + internal TestGetHookArms/HookfArms/GetHookRegistryMiss | isnoneornil→off；else checkstring(smask)→checktype(FUNCTION)→optinteger(count,0)→makemask；HOOKKEY 子表（__mode="k"）rawset hooktable[thread]=hookval；runtime 装 hookSentinel（db_gethook 指针判别 external hook）；gethook：nil→pushfail 1；external→"external hook"+mask+count；registry-else→push nil；firing：call/return/line + sethook 自触发（#log=2 两侧确定） |
| debug.getmetatable / setmetatable（raw vs protected） | ✅（记录形） | d6 golden + e2e + TestDebugMetaTableShapes | getmetatable 读 RAW 元表（绕过 __metatable 保护——type() 表 vs base "protected"）；number/bool 无；string 有默认；setmetatable 返回首参 + nil 移除；**登记偏差 KI-042**：number/bool/function/thread 默认类型臂明确 raise（官方填 G(L)->mt[ttype] 静默）；table/userdata/string 臂忠实（setmetatable(io.tmpfile(),{}) / setmetatable("","") 两侧工作） |
| debug.traceback（luaL_traceback 消费） | ✅ | d7 golden + e2e + TestDebugTracebackShapes/Frames/NameArms | message 强制（nil→无前缀；number→NumberToString；table/function→原样返回）；栈帧渲染：pushFuncName 五臂（globalfuncname 命中 "function '%s'" / namewhat "%s '%s'" / main chunk / <src:line> / "?"）；lastlevel 指数+二分；limit2show 21 帧阈值→skipping 标记；tail-call 标记；底部 "[C]: in ?"（pmain 帧） |
| debug.setcstacklimit | ✅（记录形） | e2e + TestDebugCStackLimit/Coercions | **登记偏差 KI-041**：golua54 C 调用预算为编译期 MaxCCalls（=200），setter 报告当前限额而非调整（不存在可增长栈）；官方调整可增长 C 栈报告有效限额（实测恒 200）；两侧输出字节一致（任意输入→200） |
| debug.getregistry | ✅ | smoke TestDebugGetRegistry | registry 表（每次调用同一表）；runtime init_registry 接线（TD-005(6)） |
| debug（REPL） | ✅（记录形） | e2e + TestDebugRepl | **登记偏差 KI-040**：官方循环（提示 + fgets + EOF/"cont\n" 退出 + load+pcall 命令行）；golua54 单遍——写 "lua_debug> " 提示、读一行；干净 EOF no-op（同官方 fgets==NULL）；"cont\n" 退出（同官方）；**命令行明确 raise**（"interactive command evaluation is not supported"）而非伪造 load+pcall（stdlib 无运行态 compile+execute 通道——随 Phase 10 CLI/REPL）；提示/EOF/cont 两侧字节一致 |
| hook 机制（hookf/makemask/unmakemask/getHookTable） | ✅ | internal TestMakeMask/UnmakeMask/HookfArms | hookf：registry HOOKKEY rawget（缺表/缺条目→nil no-hook 臂）；hooknames[event] 越界→"invalid hook event" raise；Currentline>=0→pushinteger / <0→pushnil（call/return/count/tail-call 事件 -1）；CallNoYield（官方 lua_call ldblib.c:334——hook 内 yield 浮为 C 调用边界错误）；makemask/unmakemask ldblib.c:342-362（count 位无字符——单独结果） |
| C 闭包上值（getupvalue/getinfo 'u' 对 C 函数） | ✅ | internal TestUpvalueVCCLArms + e2e/差分 m09 + math 三电池 | **KI-030 闭合（3e5c968，2026-12-18）**：Function.Upvals（官方 CClosure.upvalue[] plain slots，非共享 UpVal 盒）承载 RanState userdata；getupvalue/setupvalue/upvalueid VCCL 臂对齐（(name, value) 双结果、"" VCCL 名、越界 NULL 零结果；token = 槽地址按闭包+槽缓存，跨闭包 false——官方 per-closure upvalue[] 分配）；getinfo 'u' 报 nups（ldebug.c:345-356）；upvaluejoin 拒 C 闭包（"Lua function expected"）；GC 逐槽遍历（traverseCclosure lgc.c:599-604）。登记分歧：setupvalue 损坏上值后官方 SEGFAULT（exit 139），golua54 raise 清晰错误（见登记偏差表） |
| 参数错误名通道（A1 seam） | ✅ | behaviors TestDebugErrorChannels/BareNameChannel/MethodArm/TypeErrorNames | runtime.State.ArgName——pcall 包装通道（C 调用帧→限定 "debug.<name>"，无装饰）/ 直接通道（Lua 调用帧→裸字段名 + "src:line: " 装饰）/ method 臂（"calling '<name>' on bad self"，arg--）；typeName 六臂（table __name / userdata __name / string / light userdata 错误通道 / thread / 回退 TypeName） |
| 原生 C 动态扩展 | ❌ 边界 | KI-001/ADR-0010（既有登记） | 与 debug 无交互面；loadlib 边界见 package.md |

## 登记偏差

| 编号 | 偏差 | 说明 |
|---|---|---|
| KI-040 | REPL 单遍 | 官方 db_debug（ldblib.c）循环：写 "lua_debug> " 提示、fgets 读一行、EOF 或 "cont\n" 退出，否则 luaL_loadbuffer + lua_pcall 该行（错误送 stderr）。golua54 stdlib 无运行态 compile+execute 通道：debug() 写提示、读一行；干净 EOF no-op（同官方）；"cont\n" 退出（同官方）；命令行明确 raise（"interactive command evaluation is not supported"）而非伪造成功（funcs.go dbDebug）。提示/EOF/cont 两侧字节一致（TestDebugRepl）；命令行求值随 Phase 10 CLI/REPL。 |
| KI-041 | setcstacklimit 无可增长栈 | 官方 debug.setcstacklimit 调整可增长 C 栈并报告有效限额（实测恒 LUAI_MAXCCALLS=200——10/0/1000/3.0/"42" 全→200）；golua54 C 调用预算为编译期 MaxCCalls（=200），setter 报告当前限额而非调整（不存在可增长栈）。两侧输出字节一致（任意输入→200）；差异在内部机制。 |
| KI-042 | setmetatable 默认类型臂 | 官方 debug.setmetatable 对 number/bool/function/thread 静默存入 per-type 槽 G(L)->mt[ttype]（返回首参）；golua54 不建模 string 槽之外的 per-type 默认元表，故为这些类型设元表明确 raise（"cannot set a metatable for this type"，funcs.go dbSetMetaTable）。table/userdata/string 臂忠实；C 调用者通道留消息裸（无装饰）。 |
| KI-030 | C 闭包上值观测（已闭合）+ 损坏形态分歧 | 观测缺口闭合（3e5c968，2026-12-18）：Function.Upvals（官方 CClosure.upvalue[] plain slots）承载 RanState userdata——getupvalue/setupvalue/upvalueid/getinfo 'u' VCCL 臂对齐（m09 双电池 + TestUpvalueVCCLArms + math 结构/流/损坏三电池）；随机流位级不变（m06/m07 golden 字节不变）。剩余登记分歧（UB crusade）：debug.setupvalue 损坏 RNG upvalue 后官方解引用 lua_touserdata 的 NULL → SEGFAULT（exit 139，2026-12-18 实测，无官方消息存在）；外型 userdata 被 reinterpret 为 RanState（UB）——golua54 对一切损坏形态 raise 清晰 Lua 错误（消息为 golua54 自有，math 包文档登记）。 |
| KI-028（部分闭合） | 参数错误名 | A1 seam 与官方 getfuncname 模型字节一致（behaviors 错误双通道钉）；调用点名通道已由 seam 复现——VM-010 处置（2026-12-20）：(1)(2)(4) 闭合（n01-n10 电池），残余 (3)(6) 登记 KNOWN_ISSUES——debug 电池探 pcall 包装/直接/method 臂形态，无局部名分歧。 |

## 刻意跳过的钉（登记原因，非掩盖）

1. **io.tmpfile() 用户值非分歧**：官方 5.4 io 句柄 nuvalue=0——
   getuservalue/setuservalue 在两侧同样失败（核实捕获：两侧均 pushfail
   "nil" / "true\tnil"）。**非分歧**——has-value 臂为宿主领域（纯 Lua
   不可达：5.4 无 newproxy），由 internal TestUserValueHasArms 经
   runtime.NewUserdataUV seam 钉（fresh nil 槽报 PRESENCE，set 写槽，
   read-back 返回值 + flag）。
2. **type(lightuserdata) = "userdata"**：luaT_typenames_ 两 userdata
   标签共用 "userdata"（ltm.h:69——核实 /tmp/ulid.lua 两侧一致）；仅
   错误消息通道区分（lauxlib.c:199-200 "light userdata" 专用臂——
   TestDebugTypeErrorNames 钉）。base type() 与错误通道渲染不同，非缺陷。
3. **尾递归复用帧**：deep(30) 以 `return deep(n-1)` 不增帧（两侧尾调用
   复用帧）→ 无 skipping 标记；skipping 臂需**非尾**递归（store-into-
   local `local r = deep(n-1)`）。两臂分开捕获（P2 tail："skipping=false,
   tail=true"；P2b 非尾："skipping=true, tail=false"——TestDebugTraceback
   Frames 钉）。
4. **d9 无 golden**：未捕获错误通道为装饰 stderr 首行 + exit 码（官方
   msghandler traceback 为宿主 lua.c 责任，非 harness 通道）——仅 live
   差分对比（装饰首行 stderr 剥离 "<binary>: " 前缀 vs golua54 边界错误
   对象），不入 golden 电池。

## 验证证据（2026-12-17 实测）

- **构建/静态**：go build ./...（CGO_ENABLED=0 CLI 构建）；go vet ./...；
  gofmt -l（清洁）。
- **测试**：go test ./... 全绿（**0 FAIL**，26 测试包 ok）；go test -race
  （debug/runtime/harness/integration）0 DATA RACE。
- **golden 电池**：d1-d8 8 探针字节一致（md5 双守卫 integration/
  differential）；d9 错误通道（差分专属）。
- **live 差分**：9 探针两侧字节一致（官方 5.4.9 参考构建在位，同 chunk
  名同跑；d9 装饰首行 stderr 对比）。
- **覆盖**：debug 包 **86.9%** ≥85%（§7 标准库目标）；剩余 = Push/
  GetInfo/SetTop 错误体 + isCFunc 死臂（镜像官方）+ pushGlobalFuncName
  防御臂（不可达）。
- **commit 链**：c63a554（库 + harness 接线 + smoke）、8c1e7df（golden
  电池）、0ca91ff（live 差分）、fbd1278（behaviors + internal 电池）。