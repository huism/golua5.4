# Package 库 + chunk 加载兼容矩阵（Lua 5.4.9 基准）

STD-006 专矩阵（language.md 标准库行指向本文件）。状态图例：
✅ 已实现且有测试证据 | ❌ 明确不支持（边界）| 🚧 开发中。
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

探针电池位置：`testdata/scripts/package_lib/`（p01-p20 + p23-p34，
goldens 官方 5.4.9 **先捕获**，md5 防漂移守卫内嵌于 Go 测试
（integration/differential 双份 md5 map）；0 字节 cmod.so/a.so 为
边界探针夹具，经 .gitignore 豁免规则追踪）。

## 表面矩阵

| 表面 | 状态 | 证据 | 备注 |
|---|---|---|---|
| require（搜索器链/loaded 缓存/模块返回/true 语义/循环 require） | ✅ | p02/p03/p04/p05/p16/p18/p29 golden + e2e + live 差分字节一致；findloader 镜像 loadlib.c:615-645（lua_rawgeti 游走，穷尽剥尾 "\n\t" raise 全链） | 循环 require → 搜索链穷尽报错（p05，C-call-budget 溢出形）；非字符串名 → "string expected"（p29） |
| package.loaded / preload | ✅ | p01/p02/p18 golden + e2e | loader 双结果协议 (module, loaderdata)（p18）；loader 返回非 true 值即模块本体 |
| package.path / cpath（setpath 环境解析） | ✅ | p01/p28/p33 golden + p15 环境通道（LUA_PATH ";;" 拼接/版本化变量 LUA_PATH_5_4 优先/无标记不拼接——loadlib.c:293-318） | mid-splice 钉跳过（见下）；类型守卫 "'package.path' must be a string"（p28）；数字强制（p33） |
| package.searchers（表可替换） | ✅ | p01/p16/p34 golden + e2e | 非表 → "'package.searchers' must be a table"（p34）；自定义 searcher 经表消费（p16） |
| package.searchpath | ✅ | p13/p23/p30 golden + e2e | 分隔符替换 + 数字强制（p30）；bad-argument 形（p23） |
| package.config | ✅ | p01 golden + e2e | — |
| package.loadlib | ❌ 边界 | p08/p23 golden + e2e + live 差分 C-boundary 通道 | KI-001/ADR-0010：三结果形 (nil, 边界消息, "absent")（ll_loadlib 形 loadlib.c:402-410；**CONF-001 口径修正 2026-12-19**：when-token "open"→"absent"——镜像官方 no-DL fallback 分支（loadlib.c:225），官方套件 attrib.lua:269-272 探针以 "absent" 为 loadlib 不可用规范信号；官方 dlopen 构建 "open"（loadlib.c:55）分歧归 KI-001 登记通道），绝不伪造成功 |
| searcher_C / searcher_Croot | ❌ 边界（找到 .so 时） | p07/p26/p27 golden + e2e + live 差分 C-boundary 通道 | checkload 形边界错误（"error loading module '%s' from file '%s':\n\t%s"，loadlib.c:388-390）；root-miss 搜索链 p26 |
| load（string/reader/chunkname/mode） | ✅ | p09/p10d/p25/p31/p32 golden + reader_raise 回归 3 例 + loader 单元电池 | reader raise → (nil, errObj) 两结果协议（load_aux lbaselib.c:323-337）；reader raise 栈平衡修复 a706f4c（Pcall 边界镜像 luaD_protectedparser ldo.c:1009-1052）；checkmode 含 ModeNil/空串臂 |
| loadfile（文件/stdin） | ✅ | p06/p12 golden + stdin 电池（TestStd006StdinLoadfile 3 例） | "=stdin" chunkname（lauxlib.c:803-806）；skipComment BOM/shebang 行号校正（:766-774/:814-815）；errfile 形态（:750-759/833） |
| dofile | ✅ | p12/p13 golden + e2e | loadfile + 立即调用 |
| 二进制 chunk（0x1b 签名） | ❌ 边界 | TestStd006BinaryBoundary（bin.lua 经 LoadFile） | BC-001：明确 "precompiled chunk support is not implemented" 错误，绝不模拟 undump |

## 登记偏差

| 编号 | 偏差 | 说明 |
|---|---|---|
| KI-001 | C 扩展加载 | 设计边界（ADR-0010）：loadlib/searcher_C/Croot 报明确边界错误，绝不伪造成功。STD-006 落地边界表面（上表 ❌ 行）。 |
| KI-031 | ~~drain-then-parse~~ **已闭合（2026-12-18，f822dfb）** | 官方 ZIO 几何逐字镜像：lexer.NewPumped 填充回调（块追加至平面源，行/列算术不变）+ 粘滞 EOZ（lzio.h:20 zgetc 仅耗尽时 fill；lzio.c:23-34 nil 与空串同为 EOZ，解析器止于 TK_EOS 不再拉取）；LoadReader 泵闭环（每 generic_reader 调用一内层边界——p31 栈平衡纪律；空串=EOZ；数字经 lua_tolstring 式强制；异类 raise lbaselib.c:381；reader raise 成为 load 错误对象；Go 级失败优先于截断解析结果）+ 单一外层边界镜像 luaD_protectedparser（ldo.c:1009-1052）；protectedRun *Error 透传（镜像 luaZ_fill 内 lua_call 的 longjmp）。解析错误即时停调 reader——never-nil reader + 解析错误不再挂起。p36_stream 双通道（官方捕获 s1-s6）+ 单元 15 臂钉；p22 维持不接线（case-2 golden 携 CLI msghandler traceback lua.c:135-165，Phase 10/KI-026 族），其几何由 p36 s5/s6 钉住。 |
| KI-032 | ~~strerror 罕见 errno~~ **已闭合（2026-12-18，f645632）** | errfile 渲染：loader 从错误链提取 syscall.Errno（errors.As），1-40 以宿主 glibc C-locale 串表渲染（C strerror(3) 探针权威捕获），表外走 glibc 自身 "Unknown error %d"；合成 Go 错误（无 Errno）保留 Go 文本——loader 文件操作恒携 errno，无官方对应物（口径）。io 表 EIO/EXDEV musl 串一并更正。p35_fserrno 双通道 + loader 单元 14 臂钉。 |
| KI-028(5) | funcName 双通道 | **复核一致（非偏差）**：pkgFuncName 现仅承担 NULL 臂兜底——argError 先咨询 STD-007 resolver（L.ArgName）；Lua 调用帧臂得调用点名（funcnamefromcode，VM-010 复现，直接调用 package.X 形时等于注册名）；C 边界臂 package.loaded 字段扫描模块前缀形；require 全局字面名。p23/p24 官方捕获 golden 字节一致（2026-12-20 复核无变化）。残余：KI-028(6)（无名寄存器 Lua 帧拓扑）；searchpath 零参检查序见 KI-052。 |
| KI-054 | Windows 路径常量族 | 2026-12-20 Windows 原生观测轮（PRJ-019）发现并修复：官方 _WIN32 臂（LUA_DIRSEP=`\` + `!\` 根 .dll 默认模板 + setprogdir 库打开时 `!`→可执行文件目录展开）现以构建标签镜像（internal/platform/lua_paths_windows.go / lua_paths_other.go + execdir_windows.go / execdir_other.go，ADR-0009 纪律；PRJ-020 归纳至 internal/platform）；Windows 臂期望值源派生（luaconf.h/loadlib.c v5.4.9——lua.org 无官方 Windows 二进制，实证 UNVERIFIED）；golden 电池 POSIX 捕获 Windows 跳过集（windowsHostPathSkip：p01/p04/p06/p17/p26/p33/p23），std006_platform_test.go 四源派生钉承接（默认模板展开 / env `!` 展开 / searchpath 默认 dirsep / searcher_L 替换形态）；std006_core config + std006_io splice 标记平台绑定。残余（MAX_PATH 伪象 / ANSI 码页 / 防御错误臂）见 KNOWN_ISSUES KI-054。 |

## 刻意跳过的钉（登记原因，非掩盖）

1. **mid-splice setpath 钉**：`LUA_PATH='A;;B;;'` → 官方 package.path
   为 "A;<default>B;;"（尾部 ";;" 微妙行为，loadlib.c:288-318）。
   拼接中段行为脆弱/环境依赖，package 覆盖已超 §7 目标——不钉。
   setPath 镜像存在；无标记形态（"only" 原样）由 plain-env-no-splice
   子测试钉，拼接形态由 p15 通道钉。
2. **p23/p27 不入 live 差分 comparable 通道**：KI-001 C-boundary 分歧 +
   dlopen 时代 golden 环境脆弱（依赖参考构建 dlopen 失败文本）。
   集成 C-boundary 通道覆盖（golua54 侧注册边界 + p23 其余行官方精确
   全量硬编码钉）。p23 仅第 1 行分歧（loadlib 数值 libname），第 2-6 行
   与官方字节一致。
3. **p22_interleave 不入电池**：原因为 KI-031 挂起形态（never-nil
   reader + 解析错误）；KI-031 已闭合（f822dfb），挂起消除，但 case-2
   golden 携 CLI msghandler traceback（lua.c:135-165 经 errfunc 在 raise
   点改写对象；lua_pcallk 清除 errfunc → pcall 内为裸对象），测试
   harness 无法复现——Phase 10/KI-026 族。脚本+golden 已捕获入
   testdata（文档性捕获，不接线），其两条几何由 p36 s5/s6 钉住。
4. **p10_reader/p10a/p10e/p10f 不入电池**：never-nil reader 使官方捕获
   OOM（exit 137）；caught-reader 形态由 p10d 代表。
5. **p19/p20/p21 函数值/未捕获形态**：p19 打印函数 VALUE（地址非确定，
   BC-001 经 loader 层 TestStd006BinaryBoundary 钉）；p20 golden 内部
   不一致 + 函数值；p21 未捕获主块语法错误需 CLI msghandler（Phase 10，
   KI-026）。

## 验证证据（2026-12-17 实测）

- **电池**：p01-p34 共 32 探针（24 字节一致 golden + p07/p08/p23/p27
  C-boundary + p14/p15 stdin-env 通道 + p19/p20/p21/p22 排除形态登记）；
  夹具 bin.lua/fl.lua/fserr.lua/sub/ + 0 字节 cmod.so/a.so。
- **e2e**：tests/integration/std006_golden_test.go（24 golden + 4
  C-boundary + BC-001）+ std006_io_test.go（stdin 3 例 + env 3 子测试）
  + std006_reader_raise_test.go（回归 3 例）+ std006_core_test.go。
- **差分**：tests/differential/package_lib_diff_test.go 三通道
  （comparable 24 / C-boundary 2 双侧钉 / stdin-env 2）——官方 5.4.9
  参考构建 live，首跑字节一致。
- **单元**：internal/loader/loader_test.go（skipComment 8 例 / checkmode
  6 例 / 二进制模式拒绝 / LoadFile 三错误臂 / strerror 四臂）。
- **覆盖**（TD-004 纪律：`-count=1` + scripts/cover-union.py 多段 union）：
  loader **85.7%**（78/91）、package **86.6%**（207/239）、
  base/load.go 86.6%（58/67）、全局 **94.0%**（9957/10588）——均 ≥85%。
- **race**：go test -race loader/base/integration/differential 清洁
  （0 DATA RACE）。
- **提交链**：5667244（A 核心）+ c6bbfec（B 电池）+ 4d6336b（C 差分）
  + a706f4c（reader-raise 修复）+ 4bddab7（扩展 + .so 夹具追踪）。
- **KI-032 闭合批（2026-12-18，f645632）**：strerror Errno 表渲染
  （errors.As 提取 syscall.Errno → glibc C-locale 1-40 串表，C
  strerror(3) 探针权威捕获；表外 "Unknown error %d" glibc 回退；合成
  Go 错误保留 Go 文本——口径）+ io 表 EIO/EXDEV musl→glibc 更正 +
  p35_fserrno 官方探针先捕获接线 integration golden（25）/差分
  comparable（25）双通道 + loader 单元扩至 LoadFile 六臂 / strerror
  八臂；loader union 实测 85.4%（76/89）。