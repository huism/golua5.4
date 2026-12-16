# 语言特性兼容矩阵（Lua 5.4.9 基准）

状态图例：✅ 已实现且有测试证据 | 🚧 开发中 | ⬜ TODO | ❌ 明确不支持（边界）
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

| 特性 | 状态 | 证据 | 备注 |
|---|---|---|---|
| 词法：关键字/标识符/运算符/EOF | ✅ | internal/token 单测（100% 覆盖）；lexer_test.go；差分 clean_all_keywords/clean_operators（2026-12-12） | LEX-001..003 |
| 数字：十进制/十六进制整数与浮点、科学计数 | ✅ | number_test.go（含 str2Num/strx2Number 直测与边界）；差分 clean_numbers/err_malformed_number*；十六进制浮点指数 UB 饱和策略见 KI-005 | LEX-004 |
| 字符串：引号/转义/长字符串/NUL | ✅ | string_test.go/longstring_test.go（全转义、错误 near、换行归一）；差分 clean_strings/clean_longstrings/err_*；"lexical element too long" 上限未实现见 KI-004 | LEX-005/006 |
| 注释：单行/长注释/shebang | ✅ | lexer_test.go（TestComments/TestShebangAndBOM）；差分 clean_comments/clean_shebang/clean_bom。备注：shebang/BOM 跳过属加载层（官方 lauxlib.c），Lexer 产原始 token，跳过逻辑归 Phase 10 | LEX-007 |
| 语句全集（if/while/repeat/for/ goto/return/local/do/break） | ⬜ | — | PAR-002..005 |
| 表达式全集与优先级/结合性 | ⬜ | — | PAR-002 |
| 多重赋值/多返回值/vararg | ⬜ | — | PAR-003 |
| `<const>` / `<close>` / `__close` | ✅ | `<const>`：语义拒绝（PAR-006 check_readonly）+ codegen CTC 折叠（差分 local4/5 逐字节 + fn-const-inline；reglevel 跳过 RdkCtc 单测钉）。`<close>` codegen（CMP-008，2026-12-14）：localStat toclose 簿记 + checktoclose OP_TBC 发射（lparser.c:1719-1767）、重复 `<close>` backstop、机制核验、goto×`<close>` 交互（c11/c16）、for 控制变量拒绝属性（p01/p02）、generic for 第 4 值 tbc 机制（r04/r05）。`<close>` 执行（VM-008，2026-12-14）：internal/runtime/tbc.go——tbclist 索引列表 + NewTbcUpvalue（ordering panic/l_isfalse skip/checkclosemth）+ luaF_close LIFO __close 链（CloseUpvalues 先行）+ prepcallclosemth 放置（CloseTop errobj nil / 错误路径 errobj = 边界对象）+ luaD_closeprotected 替换重试（pcall.go 重排）+ TFORPREP R[A+3] 注册 + RETURN k=1/OP_CLOSE/TAILCALL guard；非可关闭消息 luaG_findlocal geometry fallback 镜像（"(temporary)"/"(C temporary)"/"?"）。核实：e2e 语料 p39-p63 官方 golden 全一致（p42 边界/p43 替换/p47 RETURN 行归属/p50 errfunc 贯穿关闭/p61 LIFO+替换链/p62 vararg）+ VM raw 7 + 编译源码 11 形 + runtime 单元 15 全绿；单元 golden 16 节点（codegen）+ 差分 18 例（compiler）一次通过。t04/t11 形状依赖官方 CLI msghandler traceback = Phase 10 边界 | 元方法内 yield = Phase 6；C API lua_toclose/CIST_CLSRET（ldo.c:477-491）= Phase 10 |
| goto/label 限制 | ✅ | PAR-004/006 语义检查（goto 可见性/重复 label/jump-into-local-scope，Msg/Near/Line 与官方一致，parser_diff 语料）；CMP-007 codegen（gotostat/labelstat lparser.c:1417-1437/1459-1467 镜像，2026-12-14）：单元 golden 5 + 机制 backstop 4、差分 goto1-8 单行逐字节 + mlgoto1-12 多行形状级（20 例全数一次通过）、e2e 语料 p19-p30 12 程序；块尾连续 label/`;` 边界分歧登记 KI-008(3) | PAR-004/006 + CMP-007 |
| 数值 for / 泛型 for（含隐式关闭值） | ⬜ | — | PAR-005 + Phase 5 |
| 整数/浮点运算语义（回绕/整除/模/位运算/移位） | ⬜ | — | VAL + Phase 3/5 |
| Table 语义（键归一/next/长度/弱表/Ephemeron） | ⬜ | — | TBL + ADR-0003 |
| Metatable 全元方法（§10 清单） | 🚧 | 表对象元方法执行 VM-007（2026-12-14）：callbinTM 算术族（含 UNM/BNOT 同对象双操作数，lvm.c:1560/1571）、__len（objlen 同对象双次）、__eq（equalobj 身份→t1→t2，!isfalse）、__lt/__le（callOrderTM + LE→LT 回退 '!(p2<p1)'，ltm.c:211）、__concat（结果替换第一操作数槽 + fall-through）、__index/__newindex（finishget/finishset 函数分支 + 非函数链随 t=tm + MAXTAGLOOP=2000 封顶，lvm.c:289-375）、__call 链（tryfuncTM，OP_CALL/OP_TAILCALL/TFORCALL 迭代器槽，ldo.c:438-450）；死端错误经 callerr.go 镜像 funcnamefromcode（元方法事件名/操作数名）；__close 执行 VM-008（tbc.go，2026-12-14）；单元 20 边界 pin 迁移 + 4 机制测试 + 17 例 namer 直测、e2e 语料 p31-p38、差分 38/38 对官方 5.4.9 全 PASS | 剩余：字符串元表 Phase 8（KI-020）、__gc Phase 7、元方法内 yield Phase 6；__close 已实现（VM-008，2026-12-14） |
| Closure/Upvalue（共享/关闭/_ENV 捕获） | ⬜ | — | Phase 5 |
| 尾调用 | ⬜ | — | Phase 5 |
| Coroutine 全 API（create/resume/yield/status/running/wrap/isyieldable/close） | ⬜ | — | Phase 6 |
| GC（增量/分代/collectgarbage/finalizer/复活） | ✅ | Phase 7 GC-001..007 全 DONE（9572fa6/58895d7/d00c235/a769b05/7794ba8/433f51d/fb94a1d）：internal/gc leaf 包 + runtime 引擎——停止世界原子 mark/sweep（GC-001）+ GCS 九态增量（GC-002）+ lua_gc/luaB_collectgarbage 全 10 选项（GC-003，语料 p93-p100 差分全 PASS）+ 分代+双向写屏障（GC-004，p101-p105 差分全 PASS）+ 弱表/Ephemeron（GC-005，p106-p112 差分全 PASS）+ __gc finalizer 全引擎（GC-006，p113-p127 差分全 PASS）+ State close 拆毁（GC-007，gclos.go 逐字镜像 lua_close/close_state/luaC_freeallobjects，ledger 归基线钉死 ×11）；ADR-0004 Validation 清单全量收尾 | 内存统计口径偏差 → docs/compatibility/gc-memory.md + KNOWN_ISSUES TD-005；registry root → Phase 8 |
| 标准库 10 模块 | 🚧 | STD-001 Base 库核心（b3ec4a7，2026-12-15）：type/tonumber（标准+base）/assert/select/getmetatable/setmetatable（f08 消息闭合）/rawequal/rawlen/rawget/rawset/next/pairs + OpenBase（base_funcs 注册序、_G、_VERSION）——官方探针 b01-b09 + harness 电池 s01-s05（含 __pairs L.Call）+ 裸态单元 90.1% 包覆盖，差分 vs 5.4.9 全一致（getmetatable(string) → KI-020/STD-002 顺延）；coroutine 已 Phase 6 落地。**STD-002 String 库 + pattern 引擎 DONE**（f80c2ad+ca5ce2a+33f978b+206fd1f+0a48095+49b718f，2026-12-16）：16 函数逐字 + 字符串元表（KI-020 闭合）+ 独立 Lua Pattern 引擎（无 Go regexp，主提示词 §17）+ string.format（glibc %a 语义）+ pack/packsize/unpack（nil MARK + internal/platform ADR-0009）；string.dump = ErrUnimplemented → BC-001 登记顺延；官方 t01-t08 电池 e2e 字节一致 + t03 live 差分门（非捕获宿主差分面）；string 覆盖 92.4%/pattern 94.4%/全局 91.0%。**STD-003 Table 库 DONE**（76e106f+2e38189+f8cbb76+a98caae，2026-12-16）：ltablib.c 7 函数逐字（注册序 = 官方）+ 元方法感知 seams（GetIndexed/SetIndexed/ObjLen/Compare，vm hook 接线）+ checktab/aux_getn 能力门（TAB_L OR——携官方 STRING 元表的字符串被全部长度读取函数拒绝）+ sort 引擎（sort_comp/partition/auxsort/choosePivot 栈协议逐字；官方 quicksort 非稳定——非稳定序 golden 钉死：全等排列/22 次比较指纹/LCG(42) n=100 精确序；randomizePivot 墙钟替换 = 登记偏差）；err1 错误传播电池（seam 失败全类型透传/参数检查臂/funcName 注册名臂 Where(1) 装饰/move 字符串形态——字符串源+表目的成功）；e2e 9 程序字节一致 + live 差分 9 程序字节一致（tb00-tb07+err1，18 md5 GOLDENS.md5）；table 覆盖 88.4%（联合口径）。**STD-004 Math 库 DONE**（f9d25c8+44f9da4+d7757ef，2026-12-16）：lmathlib.c 全表面逐字（21 核心 + 8 LUA_COMPAT_5_3 官方注册序 + pi/huge/maxinteger/mininteger 常量）+ xoshiro256** RNG 逐字镜像（**先抽签后参数 switch**——失败调用亦推进状态，m06 golden 钉死 verbatim 保真点；RanState 闭包捕获 = KI-030 登记偏差（官方 full-upvalue userdata，STD-009 前不可观测，流位级一致）；randseed = time+reflect 地址——time(NULL)+(size_t)L 纯 Go 等价，无 unsafe）+ NaN 符号修正助手组（Go libm vs glibc 差异——corr.lua 官方探针先捕获：cosh(0/0)="-nan"、atan2 NaN 传播 y-first 等）+ lauxlib 共享镜像（两通道装饰规则：Lua 帧→裸注册名+Where(1)，C 边界→"math."+name 回退）；官方电池 m00-m08+err1（20 md5 GOLDENS.md5，goldens 官方 5.4.9 先捕获）e2e 10 程序字节一致 + live 差分 10 程序字节一致（m03 __lt 经 Compare seam 元方法分派 / m06 RNG %.17g 位级 / err1 双形态装饰）；math 覆盖 93.0% ≥85%。**ipairs 闭合**（3f53a5d，STD-001 范围）：ipairsaux/luaB_ipairs 逐字（lbaselib.c:302-320——luaL_intop 无符号回绕自增、GetIndexed __index 感知、1/2 结果协议、无名 C 函数 '?' 错误名、ipairs(42) 成功而首次迭代调用 raise typeerror）+ s06 e2e 官方捕获字节一致（含 __index 函数臂——裸态不可达）。新登记：KI-028（参数错误名通道——官方 C 边界 atan2 名进程级非确定：同一 C 函数双注册（lmathlib.c:726/745）+ package.loaded scan 按每进程 lua_next 序命中，实测 8 跑 6×'math.atan' vs 2×'math.atan2'；golua54 确定 "math.atan" = 两合法输出之一）、KI-029（Go libm 1-ulp 残余风险——tan(π/4)/tan(1)/cos(π/3) %.17g 实测，%.14g 显示精度不可观测，m04 电池为门）、KI-030（RanState backing——debug.getupvalue 观测缺口随 STD-009）。剩余 utf8/package/io/os/debug → STD-005..009；registry/tostring/print/warn 顺延（登记依赖见 TASKS）；gsub 表替换 raw Get→GetIndexed=登记顺延（KI-027，官方 lua_gettable 元方法感知） | Phase 8，逐函数矩阵另立 |
| 字节码互操作（双向） | ⬜ | — | Phase 9 |
| CLI（lua/luac 全选项）/REPL | ⬜ | — | Phase 10 |
| Go 嵌入 API | ⬜ | — | Phase 10 |
| C 扩展加载（package.loadlib / C so） | ❌ | 设计边界 | ADR-0010/KI-001：返回明确错误 |
| Lua C ABI 二进制兼容 | ❌ | 设计边界 | 主提示词 §3 |

## 更新规则

- 每完成一个语言特性：更新本表 + 关联 TASKS 状态 + 证据列。
- 与官方行为存在差异时：在本表「备注」与 KNOWN_ISSUES 登记差异、
  最小复现、官方输出对比。
- 不得在证据为空时标记 ✅。