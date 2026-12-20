# 06 — The Standard Libraries（标准库）

> 对应官方 Lua 5.4 手册第六部分 "6 – The Standard Libraries"
> （§6.1–6.10，小节编号与官方 TOC 一致）。
> **核对记录（2026-12-20）**：本章函数表从官方源码 `luaL_Reg` 表
> 逐库提取（lbaselib.c / lcorolib.c / loadlib.c / lstrlib.c /
> lutf8lib.c / ltablib.c / lmathlib.c / liolib.c / loslib.c /
> ldblib.c），与 golua54 `internal/stdlib/*/library.go` 注册表
> （open\*Regs 族）逐项对照——**十库函数名与顺序一致**；utf8 的
> charpattern 注册特例亦镜像（utf8/library.go:531 注释 ↔ 官方
> `{"charpattern", NULL}` 占位形态）。
> 各函数语义以官方手册 §6.x 为权威；本章记录 golua54 实现面、
> 注册差异指向与矩阵归宿。语言域偏差归
> [language.md](../compatibility/language.md) «登记偏差索引»。

## 6.1 Basic Functions（基础函数）

官方 base 库 23 个全局函数（lbaselib.c:506-530 顺序）：
`assert collectgarbage dofile error getmetatable ipairs load loadfile
next pairs pcall print rawequal rawlen rawget rawset select
setmetatable tonumber tostring type warn xpcall`——golua54
`openBaseRegs` 镜像同一顺序（base/library.go:807+）。另有 `_G`
与 `_VERSION`（OpenBase 自行处理，镜像官方尾部占位）。

要点：

- `warn`：5.4 新增警告函数（STD-001 族）。
- `collectgarbage`：GC-003——全 10 选项 + 模式字符串
  （"incremental"/"generational"，collectgarbage.go:30）；GC 语义
  见第 02 章 §2.5。
- `pairs`：支持 `__pairs` 元方法（base/library.go:667 ↔
  lbaselib.c:286；yield 经 pairs 展开的 LUA_YIELD 语义同官方）。
- `ipairs`：ipairsaux 机制（base/library.go:760 ↔ lbaselib.c:316）。
- `load`/`loadfile`：文本与预编译字节码双模式（STD-006 loader 族；
  字节码互操作见第 07 章、ADR-0007）。
- `xpcall`：handler 形态；`error`：level 与消息形态口径见官方
  §6.1。
- 归宿：[base.md](../compatibility/base.md) 矩阵（23 名）；电池
  n01–n10 钉住分支矩阵（base/library.go:16 注释）。

## 6.2 Coroutine Manipulation（协程操作）

官方 8 函数（lcorolib.c 基准）：`create resume running status wrap
yield isyieldable close`——golua54 注册表同序镜像
（coroutine/library.go）。

要点：

- 模型：显式 VM 状态挂起/恢复（ADR-0005）；协程与主线程同 State
  组。
- `status`：suspended / running / normal / dead 四态口径见官方
  §6.2。
- `running`：返回当前协程句柄与 isyieldable 标志。
- Go 嵌入侧句柄 API（CreateThread/Resume/Yield/IsYieldable/
  CloseThread）→ 第 04 章 §4.5；跨 Go 边界 yield 契约 →
  [calling.md](../api/calling.md)。
- 协程 C API 对照面 →
  [embedding.md](../compatibility/embedding.md) «Userdata / Registry /
  协程 / Hook»。语料 p06（协程簇）差分钉住。

## 6.3 Modules（模块）

官方 package 表面（loadlib.c `plib` 表）：`package` 表字段
`loadlib searchpath preload cpath path searchers loaded` + 全局
`require`（注册于**全局表**，loadlib.c:752-754）。

golua54 实现面（package/package.go）：

- `require` 全局注册镜像官方（package.go:129-139；trim 名机制
  `TrimFunc("package", "require")`，Lua 调用帧存在时用注册名
  "require"——探针 p24 钉住）。
- `package` 表七字段全数注册：`loadlib`（:100）、`searchpath`
  （:101）、`path`/`cpath`（:110-111）、`loaded`（:122）、
  `preload`（:125）、`searchers`（:304）。
- **loadlib C 路径 = 硬边界**：官方经 dlopen/LoadLibrary 加载 C
  共享对象的路径返回明确、有文档的错误，绝不伪造成功
  （package.go:6-10 never-fakes；[package.md](../compatibility/package.md)
  矩阵；第 01 章 §1.3）。
- searchers 链：Lua searcher 全支持；C searcher（searcher_C/
  searcher_Croot）在候选文件命中时的 C 加载臂为上述边界
  （package.go:9/16 注释）。
- loader 协议与模块搜索路径语义以官方手册 §6.3 为准。

## 6.4 String Manipulation（字符串操作）

官方 string 库 17 函数（lstrlib.c:1829 `strlib[]`）：`byte char
dump find format gmatch gsub len lower match rep reverse sub upper
pack packsize unpack`——golua54 注册表同序镜像
（string/library.go）。

- string 类型元表：八个算术元方法（`__add __sub __mul __mod
  __pow __unm __div __idiv`，镜像 lstrlib.c:1851-1863；
  string/metamethods.go——数字字符串经算术强制转换，`"10" + 5 ==
  15` 探针钉住）+ `__index` → string 库。
- `string.dump`：序列化为二进制 chunk（与 luac 产物互操作，
  ADR-0007）。
- `string.pack`/`packsize`/`unpack`：二进制打包族；资源放大路径
  修复见 STD-013（pack `'c<N>'` 形态 + fuzz worker 健壮性，
  CI-002 fuzz 重放发现，2026-12-20）。

### 6.4.1 Patterns（模式）

模式语法（字符类、魔术字符、捕获、锚点、 `%` 族）以官方手册
§6.4.1 为权威。golua54 pattern 引擎与官方的偏差登记于
language.md «登记偏差索引»（兼容性 README 覆盖面图：pattern 引擎
归 language.md）。find/gmatch/gsub/match 模式行为由差分与
golden 电池钉住。

### 6.4.2 Format Strings for Pack and Unpack（打包格式串）

格式选项（`b c i n s x X` 等、尺寸前缀、对齐/填充标志）以官方
手册 §6.4.2 为权威。相关缺陷修复：CMP-010（反汇编器常量注释把
含 `%` 的字符串按格式串渲染——修复为逐字输出；该缺陷在
bytecode/disasm 侧而非 string.format，但格式串纪律同源，回归
TestPercentConstantComments golden 钉住 `"%d\|%x\|%%"`）。

## 6.5 UTF-8 Support（UTF-8 支持）

官方 5.4 含 utf8 库（lutf8lib.c 存在性 2026-12-20 核实）。官方 6
函数：`offset codepoint char len codes charpattern`。

golua54 实现面（utf8/library.go:538-542）：

- 注册顺序镜像官方：`offset codepoint char len codes`；
  `charpattern` 注册特例镜像官方占位形态（:531 注释 ↔ 官方
  `{"charpattern", NULL}` 经 luaL_setfuncs 的 transient false
  行为）。
- 语义细节（codepoint 多返回值与字节区间、codes 迭代器、offset
  的 pos 基准、char 的变码点构造）以官方手册 §6.5 为准。
- 状态面：language.md «标准库 10 模块» 阶段日志（兼容性 README
  覆盖面图：utf8 无独立矩阵，由阶段日志 + 逐库电池承载）。

## 6.6 Table Manipulation（表操作）

官方 table 库 7 函数（ltablib.c）：`concat insert pack unpack
remove move sort`——golua54 注册表同序镜像（table/library.go）。

要点：

- `insert`：pos 参数形态（5.3+ 口径）。
- `move`：5.3+ 新增（1-based、重叠搬移语义以官方 §6.6 为准）。
- `pack`/`unpack`：打包族（`n` 字段；unpack 的 i/j/step 形态）。
- `sort`：比较器与全序约定（语料约定：sort 全序、无 pairs 序依赖
  ——CLI-003 测试文件头部登记）。
- Table 内部表示（array+hash 混合）→ ADR-0003；表语义偏差归
  language.md。语料 p05（表簇）差分钉住。

## 6.7 Mathematical Functions（数学函数）

官方 math 表面（lmathlib.c）：

- 主表 21 函数：`random randomseed abs acos asin atan ceil cos deg
  exp tointeger floor fmod ult log max min modf rad sin sqrt tan
  type`——golua54 `mathFuncs` 镜像除 random/randomseed 外的顺序
  （math/library.go:629）；**random/randomseed 为闭包形态**
  （setrandfunc：RanState userdata 作共享 upvalue 1，time+地址
  种子——NewLib 注释镜像官方）。
- 兼容表 8 函数（LUA_COMPAT_5_3，lmathlib.c:767；参考构建启用
  compat，为差分对齐而存在）：`atan2 cosh sinh tanh pow frexp
  ldexp log10`——golua54 `compatFuncs` 同序镜像（:659；atan2 映射
  官方 math_atan 口径）。
- 常量：`pi huge maxinteger mininteger`（NewLib 镜像官方）。
- 整数语义：`ult`（无符号比较）、`tointeger`、max/min 的整数/
  浮点分派以官方 §6.7 为准。
- **浮点保真族注册差异**：超越函数与浮点 `^` 的 libm 分歧
  （KI-010/KI-029，经 language.md 索引）——语料约定不含超越函数
  与浮点 `^`（CLI-003 测试文件头部登记）。

## 6.8 Input and Output Facilities（输入输出）

官方 io 表面（liolib.c）：

- 库函数 11：`close flush input lines open output popen read tmpfile
  type write`——golua54 注册表同序镜像（io/library.go）。
- 标准句柄：`stdin stdout stderr`。
- 文件方法：`read write lines seek close setvbuf flush`——同序
  镜像。
- 文件对象元方法：`__index __gc __close __tostring`（镜像官方
  文件元表；`__close` 与 `<close>` 变量协同见第 03 章 §3.3.8）。
- 语义细节（open 模式 r/w/a 与 b、read 格式 `*n *l *L *a` 与数字、
  lines 迭代器、popen 形态）以官方手册 §6.8 为准。
- stdio 缺省绑定进程 os.Stdin/Stdout/Stderr；Options
  WithStdin/WithStdout/WithStderr 覆盖（第 04 章 §4.8；
  `lua/doc.go`）。
- 平台面（popen/execute 等宿主形态）→
  [platform.md](../compatibility/platform.md)；io 库矩阵 →
  [io.md](../compatibility/io.md)。

## 6.9 Operating System Facilities（操作系统设施）

官方 os 库 11 函数（loslib.c）：`clock date difftime execute exit
getenv remove rename setlocale time tmpname`——golua54 注册表
同序镜像（os/library.go）。

- 语义细节（date 的字符串/表模板、execute 的命令与 shell 形态、
  setlocale 的 locale 面、exit 的码）以官方手册 §6.9 为准。
- 平台差异（execute/popen 宿主形态、locale 行为）→
  [platform.md](../compatibility/platform.md)；os 库矩阵 →
  [os.md](../compatibility/os.md)。

## 6.10 The Debug Library（调试库）

官方 debug 库 17 函数（ldblib.c:457 `dblib[]`）：`debug
getuservalue gethook getinfo getlocal getregistry getmetatable
getupvalue upvaluejoin upvalueid setuservalue sethook setlocal
setmetatable setupvalue traceback setcstacklimit`——golua54
注册表同序镜像（debug/library.go）。

- hook 事件词表 5 项镜像官方（debug/library.go:139 hookNames ↔
  ldblib.c:324-325："call" "return" "line" "count" "tail call"）；
  hookf 哨兵口径镜像 ldblib.c:323-336。
- Go 侧 SetHook（mask/count）→ 第 04 章 §4.7；hook firing golden、
  脚本捕获、线程视图测试钉住（hook_test.go）。
- `getinfo` 选项族（source/short_src/what/linedefined/... 名目与
  返回形态）以官方手册 §6.10 为准。
- `traceback` 口径与 Go 错误通道映射 →
  [errors.md](../api/errors.md)。
- debug 库矩阵 → [debug.md](../compatibility/debug.md)。

---

**十库总核对**：base 23 / coroutine 8 / package（7 字段 + require
全局）/ string 17 / utf8 6 / table 7 / math 21+8+4 常量 / io
（11 库函数 + 3 句柄 + 7 文件方法 + 4 元方法）/ os 11 / debug 17
——与官方源码逐项一致（提取与对照 2026-12-20）。语言域与库域偏差
的唯一登记权威：[KNOWN_ISSUES.md](../KNOWN_ISSUES.md)；矩阵索引：
[compatibility/README.md](../compatibility/README.md)。