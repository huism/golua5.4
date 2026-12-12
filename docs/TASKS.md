# TASKS — golua54

任务唯一 ID 规则：`<域>-<三位序号>`，域示例：PRJ（工程）、LEX、PAR、SEM、
VAL、TBL、CMP、VM、FUN、COR、GC、LIB、BC、API、CLI、SEC、TEST、DOC、CI。
状态：TODO / IN_PROGRESS / BLOCKED / DONE。DONE 必须有证据（测试输出/commit）。
优先级：P0 阻塞后续、P1 高、P2 中、P3 低。

## Phase 0 — 工程初始化

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| PRJ-001 | 环境检查（Go/Git/OS/网络/工具链） | P0 | — | DONE | 记录于 PROGRESS.md | — | （随 PRJ-006） |
| PRJ-002 | 上游 Lua 5.4.9 源码+测试套件下载与 SHA256 核验 | P0 | PRJ-001 | DONE | docs/compatibility/upstream.md | 构建并运行 `lua -v` 验证 | （随 PRJ-006） |
| PRJ-003 | 目录骨架、go.mod、LICENSE、.gitignore、.editorconfig | P0 | PRJ-001 | DONE | `go build ./...` 通过 | — | （随 PRJ-006） |
| PRJ-004 | CLAUDE.md、ROADMAP、TASKS、PROGRESS、KNOWN_ISSUES | P0 | PRJ-001 | DONE | 文档齐全 | — | （随 PRJ-006） |
| PRJ-005 | 10 项架构 ADR（VM/Value/Table/GC/Coroutine/API/Bytecode/错误/平台/安全） | P0 | PRJ-003 | DONE | docs/adr/ADR-0001..0010 | — | （随 PRJ-006） |
| PRJ-006 | CI/benchmark/release workflow、Makefile、scripts、初始 commit | P0 | PRJ-003..005 | DONE | 初始提交可构建可测试 | `go build ./...`、`go vet ./...`、`go test ./...`、CLI 冒烟（明确报错退出 1）均通过（2026-12-12） | chore: initialize golua54 project073fd45 |
| PRJ-007 | README 中英双版、CHANGELOG、CONTRIBUTING、SECURITY、CoC、THIRD_PARTY | P1 | PRJ-004 | DONE | 文件齐全 | — | （随 PRJ-006） |
| PRJ-008 | cmd/lua、cmd/luac 占位入口（明确报错，不伪造） | P1 | PRJ-003 | DONE | 构建通过，运行输出明确未实现错误 | 冒烟 | （随 PRJ-006） |

## Phase 1 — Lexer

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| LEX-001 | Token 定义全集（关键字/运算符/界符/EOF），与官方 lopcodes 无关但枚举须覆盖手册全部符号 | P0 | PRJ-006 | DONE | 单元 | token_test.go；internal/token 覆盖率 100%（2026-12-12 实测） | 3100f1c |
| LEX-002 | Lexer 核心：位置跟踪（行/列）、各类换行（\n、\r\n、\r、\n\r 均为单一换行）、EOF、非法字符拒绝 | P0 | LEX-001 | DONE | 单元+差分 | lexer_test.go（TestPositions/TestLineCounting/TestSingleCharTokens）；差分 clean_lines/clean_operators | 6e27f5d |
| LEX-003 | 标识符与关键字（含 `<const>`/`<close>` 属性标记的语法入口在 Parser 处理，Lexer 只产 token） | P0 | LEX-002 | DONE | 单元 | lexer_test.go（TestKeywords/TestNames）；差分 clean_all_keywords | 6e27f5d |
| LEX-004 | 数字：十进制/十六进制整数与浮点、科学计数法、十六进制浮点、溢出/inf 语义、malformed number | P0 | LEX-002 | DONE | 单元+差分+边界 | number_test.go（含 str2Num/strx2Number/ldexpSat/floorLog2/MAXSIGDIG 直测）；差分 clean_numbers/err_malformed_number*；十六进制浮点指数 UB 饱和策略见 KI-005 | 6e27f5d |
| LEX-005 | 字符串：单/双引号、全部转义（\a\b\f\n\r\t\v\\ \" \' \xXX \ddd \u{XXX} \z）、NUL、未闭合拒绝 | P0 | LEX-002 | DONE | 单元+差分 | string_test.go（转义/错误/EOF/未闭合/二进制内容）；差分 clean_strings/err_*_escape/err_utf8_too_large | 6e27f5d |
| LEX-006 | 长字符串/长注释 `[=*[ ... ]=*=]`、嵌套级别、未闭合拒绝 | P0 | LEX-002 | DONE | 单元+差分 | longstring_test.go（级别/换行归一/前导换行/未闭合）；差分 clean_longstrings/err_inv_long_delim/err_unfinished_long_* | 6e27f5d |
| LEX-007 | 注释：单行 `--`、长注释。**范围澄清**：`#!` shebang 与 BOM 跳过属加载层（官方 lauxlib.c skipBOM/skipcomment），Lexer 只产生原始 token（`#`/`!`/`/` 与 BOM 三字节各为单字符 token），与官方 lexer 行为一致；跳过逻辑归 Phase 10 加载器 | P1 | LEX-002 | DONE | 单元 | lexer_test.go（TestComments/TestShebangAndBOM）；差分 clean_comments/clean_shebang/clean_bom | 6e27f5d |
| LEX-008 | 错误消息与官方格式对齐（malformed number near、unfinished string、invalid escape sequence 等全部 12 条词法错误），记录差异 | P1 | LEX-002..007 | DONE | 差分 | error_msg_test.go（全部官方消息逐一触发 + txtToken near 渲染规则）；差分 16 个 err 用例 Msg/Near/Line 精确匹配；"lexical element too long" 未实现见 KI-004 | 6e27f5d, 0f443f6 |
| LEX-009 | Lexer Fuzz 目标 + 回归语料 | P1 | LEX-002..007 | DONE | `go test -fuzz` 短跑无崩溃 | tests/fuzz/lexer_fuzz_test.go（FuzzLexer：错误形状/确定性不变量 + TestSeedCorpus）；15 个种子（testdata/lexer）；2026-12-12 实测 20s：2,428,708 execs、416 interesting inputs、0 崩溃 | 0f443f6 |
| LEX-010 | Lexer 差分测试框架（vs 官方 5.4.9 luac） | P1 | PRJ-002 | DONE | 差分脚本可运行 | tests/differential/lexer_diff_test.go：26 用例（9 clean / 16 词法错误 / 1 解析错误）全部 PASS（2026-12-12，参考实现存在时）；参考缺失时诚实 SKIP；含 luaO_chunkid 截断（LUA_IDSIZE=60）与 luaG_addinfo 间距处理 | 0f443f6 |
| LEX-011 | Lexer 覆盖率 ≥95% | P2 | LEX-001..010 | DONE | coverage 报告 | 2026-12-12 实测：internal/lexer 98.6%、internal/token 100%（go tool cover -func）；未覆盖仅剩防御性分支（buffRemove/Next/readLongString/readString 的 EOF 守卫） | — |

## Phase 2 — Parser / AST / 语义

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| PAR-001 | AST 节点定义（全部语句/表达式）、位置、遍历、稳定序列化 | P0 | LEX-010 | DONE | 节点集覆盖官方 lparser.c 全部语法（30 项语法探针 + 源码核对：per-name 属性、localfunc 无属性、call 糖 desugar、`;` 无节点、链式赋值非法、return 末位）；Walk（前置序 + Inspector 剪枝）与 Dump（确定性单行 S-表达式）对部分构建树全覆盖（typed-nil 守卫）；无外部依赖 | ast_test.go：遍历序/剪枝/nil 容忍/全节点 Dump golden；覆盖率 100%（2026-12-12 实测） | 11bc57c |
| PAR-002 | 递归下降 Parser：块/语句/表达式、优先级与结合性全集 | P0 | PAR-001 | DONE | 语法全集（全部语句/表达式/构造器）；官方优先级表与结合性（`^`/`..` 右结合，左结合链无限深）；错误消息与官方对齐（sticky 首错、check_match 简单/复杂双形式、semerror 无 near 家族）；递归深度三站点（subexpr/restassign/statement）保持官方结构，"C stack overflow" 阈值与官方实测一致（do^199、not^197、198 逗号目标、198 项 concat 链、199 层嵌套函数等，TestDepthThresholds 18 例） | grammar_test.go：129 条 golden/error/accept 表项 + 深度阈值表 + 左结合/平坦语句非溢出检查 + Block Pos 与 check_match 行形式；parser_test.go 核心原语；17 个顶层测试全部通过（2026-12-12 实测，go test -count=1 ./... 全绿） | 56d49ba, 57177aa |
| PAR-003 | 函数定义/调用/方法调用、多重赋值、多返回、vararg、table 构造 | P0 | PAR-002 | DONE | funcstat/localfunc/匿名函数（含 `a.b.c:m()` 形状，self 参数留编译期）；调用三形式（括号/字符串/表糖 desugar 为单参数）；方法调用；多重赋值（restassign 递归保持官方深度站点）；多返回值；vararg 门控（`...` 仅 vararg 函数内，主块恒 vararg）；table 构造（位置/记录/`[exp]` 键、`,`/`;` 分隔、NAME 键 lookahead 消歧） | grammar_test.go golden 覆盖全部构型（含嵌套构造器、全字段混合构造、`f() = 1` 拒绝、`(a) = 2` 拒绝经 luaK_dischargevars 语义核实）；2026-12-12 实测通过 | 57177aa |
| PAR-004 | goto/label 限制、`<const>`、`<close>`、return/break 位置限制 | P0 | PAR-002 | DONE | 语法侧（57177aa）：return 末位由 statlist 强制（官方无显式消息，后续 token 以期望 token 错误浮现，实测一致）；goto/label/`<const>`/`<close>` 解析 + 单列表双 `<close>` 拒绝。**限制强制经 PAR-006 落地**（7244ad2）：check_readonly（const/close 赋值拒绝）、checkrepeated（label 重复）、undefgoto（"break outside loop at line %d"、"no visible label '%s' for <goto> at line %d"，semerror 无 near、行号为当前 token 行）均已实现并对官方 5.4.9 探针核实一致 | 解析形状 grammar_test.go；限制强制 semantic_integration_test.go（Msg/Near/Line 对官方探针逐例核实，2026-12-12） | 57177aa, 7244ad2 |
| PAR-005 | 数值 for / 泛型 for 解析 | P0 | PAR-002 | DONE | fornum（`=` exp `,` exp [`exp`]，缺 step 留 nil 由后续解析默认 1）；forlist（多控制变量、`in` explist）；`'=' or 'in' expected` 错误；`end` 匹配（check_match 行形式） | grammar_test.go：fornum 带/不带 step、forin 单/多变量、错误用例；2026-12-12 实测通过 | 57177aa |
| PAR-006 | 语义分析：词法作用域、遮蔽、生命周期、左值/右值、常量与关闭变量限制（**设计**：parser 驱动 internal/semantic，官方检查点 + 当前 token 位置保真，见 ADR-0011；analyzer 产出解析表供 compiler） | P1 | PAR-002..005 | DONE | internal/semantic 分析器（e7289fb）+ parser 驱动接线（7244ad2）。作用域/遮蔽/生命周期（EnterBlock/LeaveBlock/DeclareLocal，官方 enterblock/leaveblock/new_localvar）；check_readonly（const/close 赋值拒绝，含跨函数 const upvalue，仅裸名目标）；MAXVARS=200（errorlimit，"main function"/"function at line N"，带 near）；label 重复（checkrepeated）/goto 可见性（undefgoto，firstgoto 边界：外层 goto 不可见内层 label）/jumpscope；repeat 条件作用域（条件在 scope 块内读取，body 局部可见）；while/repeat/for 循环块 + break 解析。官方消息逐例探针对齐（2026-12-12）。**边界**：for 隐藏 "(for state)" 局部为 codegen 内部，未建模 → MAXVARS 对 for 少计 3/4（KI-009）；连续 label 贪心跳过省略 → dup-label 行号偏差（KI-008）；MAXUPVAL 属编译期（后续） | semantic_test.go（22 子例）+ semantic_integration_test.go（Parse 驱动，Msg/Near/Line 对官方探针逐例核实 + 合法程序无误报）；parser 覆盖 96.7%、semantic 94.2%（2026-12-12 实测） | e7289fb, 7244ad2 |
| PAR-007 | Parser Fuzz + 差分（非法输入拒绝与官方一致） | P1 | PAR-002..006 | DONE | `tests/fuzz/parser_fuzz_test.go`：FuzzParser，33 种子（合法程序、语法/语义错误、深嵌套、MAXVARS 边界）；不变量：不 panic、错误必为 *parser.Error/*lexer.Error 且消息非空、clean 必产出非 nil AST、确定性（重解析比对 kind/msg/near/line 或 ast.Dump）。`tests/differential/parser_diff_test.go`：TestParserDifferential，对 testdata/scripts/parser_diff/*.lua 逐一运行官方 `luac -o /dev/null`，比对首个错误 Msg/Near/Line；官方 clean 必须通过解析。参考构建缺失时诚实 SKIP。范围边界：parser 管线不做 codegen，官方 codegen 错误不入语料。15s fuzz：1,239,542 execs、538 interesting inputs、0 崩溃；28 语料用例对官方 5.4.9 全部 PASS（2026-12-12 实测） | FuzzParser（种子 + fuzz run）；TestParserDifferential 28/28 PASS | 175dfd5 |
| PAR-008 | Parser 覆盖率 ≥95% | P2 | PAR-001..007 | DONE | 最终签核（2026-12-12，PAR-007 后复测）：internal/parser 96.7%、internal/ast 100%（Lexer/Parser ≥95% 达标）；internal/semantic 94.2%（≥90%，未覆盖为防御分支）。go test -coverprofile 实测 | go test -cover ./internal/parser/ ./internal/semantic/ + go tool cover -func | 175dfd5 |

## Phase 3 — Value / Table / Runtime（完成，2026-12-13）

VAL-001..007、TBL-001..008、RTB-001..006 全部 DONE（证据见各行 Commit
列）。Table 的弱表模式与 Ephemeron 属 GC 阶段（Phase 7，internal/table
仅预留 flags 字段）。

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| VAL-001 | Value 表示与类型系统（ADR-0002）：显式 tagged struct（无 unsafe/NaN-boxing）、Kind/TypeName（官方类型名）、Object（字符串哈希缓存 0 哨兵、Payload）、构造器/谓词/访问器、ToString（nil/bool/number/string；引用 kind panic 留 runtime 格式化） | P0 | PRJ-006 | DONE | 单元 | value_test.go：TestKindAndTypeName、TestIsTrueFalse、TestRawEqual（25 例：false≠true、跨 variant 数字、NUL 字符串、表同一性、-0==0、NaN≠NaN）、TestToString、TestStringObjectHash、TestTypeNamesAndAccessors、引用 kind panic 守卫；hash.go（maphash 种子，哈希值 Lua 不可观测） | 48ecee9 |
| VAL-002 | 数值转换与格式化：Str2Num（luaO_str2num：str2int 溢出检查 MAXBY10/MAXLASTD、hex 回绕 mod 2^64；str2float mode（".xXnN" strpbrk）；lua_strx2number MAXSIGDIG=30 + KI-005 指数饱和（与 lexer satExp 同策略，2^20 封顶保 32 位可移植）；ParseFloat ErrRange 接受 ±inf）、NumberToString（tostringbuff：%.14g + ".0" 规则、inf/nan/±0 符号渲染）、FltToInt（luaV_flttointeger + F2Imode）、intFitsFloat（l_intfitsf） | P0 | VAL-001 | DONE | 单元+差分 | number_test.go：TestStr2Num（~70 golden）、TestStr2NumNegativeZero（含饱和 ±0 符号）、TestNumberToStringFloats/Ints、TestFltToInt（20 例）、TestIntFitsFloat、TestValueToInt；差分 tonumber 语料 48 例；locale 偏差 KI-011、饱和策略 KI-005 | 48ecee9 |
| VAL-003 | 算术原语：Add/Sub/Mul/Div/IDiv/Mod/Pow/Unm——op_arith 家族（int+int 回绕 intop，否则双 float）、Div 恒 float、luaV_idiv（n==0 → "attempt to divide by zero"、n==-1 → 0-m、floor 校正）、luaV_mod（n==0 → "attempt to perform 'n%0'"、n==-1 → 0、符号校正）、luai_nummod（glibc fmod -nan 域错误特判）、luai_numpow（y==2 → x*x；glibc NaN 符号归一：NaN 指数/负底非整指数/NaN 底非奇整指数 → -nan，KI-010）、Unm（int 回绕、float ±0 符号翻转）；非数字操作数 panic（内部不变量，Lua 级错误归 runtime） | P0 | VAL-001 | DONE | 单元+差分 | arith_test.go：TestArithIntWrap、TestArithMixedAndFloat、TestIDivModInt（floor/mod 符号表 + MinInt 例）、TestDivModByZero（OpError Kind+消息）、TestUnmSign、TestPowNaNAndInfinitySigns（30 例，probes p16-p24）；差分算术语料 | 48ecee9 |
| VAL-004 | 位运算与移位：Band/Bor/Bxor/Bnot/Shl/Shr——luaV_shiftl（y<0 逻辑右移（unsigned intop 语义）、y≥64/y≤-64 → 0）、Shr 经 shiftl(x, 0-y)（0-MinInt 回绕）、toBitInt F2Ieq 强制（非整 float → "number has no integer representation"） | P0 | VAL-001 | DONE | 单元+差分 | bitwise_test.go：TestBitwiseOps（run 闭包 + errors.As + Kind 检查）、TestShifts（逻辑右移 golden：-1>>1→MaxInt64、-1>>63→1、minint>>1→2^62、-1>>-64→0 等）；差分位运算语料 | 48ecee9 |
| VAL-005 | 比较与 Raw Equality：Equal（luaV_equalobj：false≠true（不同 variant tag）、跨 variant 数字 F2Ieq、NaN≠NaN、字符串内容、引用指针）、Less/LessEqual（LTnum/LEnum 精确 int-float 规则：l_intfitsf 快路径、ceil/floor 回退、越界符号规则 f>0/f<0、NaN 全 false）、OpNoOrder 消息（luaG_ordererror 双形式：同类 "attempt to compare two %s values"、异类 "attempt to compare %s with %s"） | P0 | VAL-001 | DONE | 单元+差分 | compare_test.go：TestCompareNumbers（28 例：2^53 边界、±2^63、±Inf vs int、NaN 全 false）、TestCompareStrings（字节序含 NUL）、TestCompareOrderError（双形式）、TestCompareFloatIntPrecision（可表示浮点边界）；差分比较语料 | 48ecee9 |
| VAL-006 | 官方 5.4.9 差分（值语义）：tests/differential/value_diff_test.go（refLua + GOLUA54_REF_LUA 覆盖、参考缺失诚实 SKIP）+ testdata/scripts/value_diff/exprs.txt；严格 test-local 求值器（官方优先级表、'!' 错误例、越界输入大声报错） | P1 | VAL-001..005 | DONE | 差分 | TestValueDifferential：212 行语料（197 表达式 + 15 错误例）全 PASS（2026-12-12 实测）；差分发现并修复 2 个保真缺陷：luaG_ordererror 同类消息形式（ldebug.c:812-819）、glibc pow NaN 符号位（probes p16-p24）；另核实 >/>= 操作数交换的错误消息顺序（p19/p20） | 48ecee9 |
| VAL-007 | Value 覆盖率 ≥90% | P2 | VAL-001..006 | DONE | coverage 报告 | internal/value 96.4%（2026-12-12 实测，go test -coverprofile + go tool cover -func；Value/Table/GC 目标 ≥90% 达标） | — |
| TBL-001 | Table 键归一与原始 Get/Set：float→int 键（F2Ieq，luaH_newkey）、-0.0≡0、nil 键 "table index is nil"、NaN 键 "table index is NaN"（ltable.c:429-437/519-524 核实）、nil 值 = 删除（ttisnil 提前返回，不插入）、hash 整数键恒 > 数组长度（luaH_getint 不变量）；已存在键重设走 finishset 路径不再触发 sizing（差分发现的键双重计数扩容缺陷之修复，回归测试 TestResetExistingHashKeyNoGrowth） | P0 | VAL-001..007 | DONE | 单元+差分 | table_test.go（归一/错误纪律/回归）；差分语料 t2/t8/t11/t13/t20；value.NewRefObject（a802003）支撑引用键 | 697b1c6 |
| TBL-002 | array+hash 混合布局（ADR-0003，布局 Go 化不可观测）：数组部分幂长度切片 + nums 逐幂次区间计数（官方 countint/computesizes）；非适配整数键插入时对全部活跃键 + 新键计算最优尺寸（O(64) 触发式，布局等价性探针 p33 核实：2 的幂键序列官方数组保持 4）；hash 部分插入序 live+dead 节点（luaH_finishset 节点保留 → pairs 遍历中删除当前键合法）；growFor 移动/清理 | P0 | TBL-001 | DONE | 单元+差分+探针 | table_test.go（sizing golden：p28/p29/p31/p33/p34/p37）；差分 t4/t21/t22/t23/t24；prop 测试 24 种子 × 400 操作对照影子模型 | 697b1c6 |
| TBL-003 | Next（luaH_next/findindex，ltable.c:296-368）：严格 after 语义、数组部分位置续扫（arrayindex + i-1u<asize）、hash 续扫（nodeIndex+1）、死键续扫、无效键 "invalid key to 'next'"（C 帧裸消息，无位置前缀，ldebug.c isLua 规则核实） | P0 | TBL-002 | DONE | 单元+差分 | table_test.go（next 语义表）；差分 t1/t3/t4/t17/t18/t19（标签精确性：next(t,2.0) vs 整数键 2 → error，p30 核实）；fuzz 遍历不变量（位置续扫 = 遍历序下一对） | 697b1c6 |
| TBL-004 | Len 完整复刻官方 luaH_getn 状态机（ltable.c:633-712）：三情形 + alimit 边界提示缓存（limitequalsasize/realasize/ispow2 特例、binsearch 缓存条件、setlimittosize）；提示决定带洞表 # 返回哪个有效边界（语料 t4 行 117 实证；修复前返回 3、官方返回 5，均为有效边界） | P0 | TBL-002 | DONE | 单元+差分+探针 | TestLenHintStateMachine（镜像语料 t25-t28 逐步轨迹）；差分 t25-t28 深路径全 PASS；残余差异登记 KI-013（从不收缩） | 697b1c6 |
| TBL-005 | Metatable 存储 + Wrap（引用身份，value.NewRefObject）+ 弱表/Ephemeron flags 预留（GC 阶段，ADR-0003/0004）；元方法派发（__index/__newindex/__len/__pairs）明确属 runtime/VM 层（luaV_finishget/finishset），本层不实现 | P1 | TBL-001 | DONE | 单元 | table_test.go（Wrap 身份、metatable 存取）；差分 t6/t7（引用键 TYPE） | 697b1c6 |
| TBL-006 | Table 单元测试 + 属性测试 | P0 | TBL-001..005 | DONE | 测试全绿 | table_test.go + table_prop_test.go（影子模型对照、逐操作不变量：边界有效性/遍历契约/确定性）；2026-12-13 实测 go test -count=1 ./internal/table/ 通过 | 697b1c6 |
| TBL-007 | Table 差分（vs 官方 5.4.9）：testdata/scripts/table_diff/ops.txt 操作序列语料（NEW/SET/PSET/GET/TYPE/LEN/NEXT/PAIRS DSL，确定性规则见语料头注）+ tests/differential/table_diff_test.go（官方脚本逐行比对；错误消息双形式处理：Lua 帧带位置前缀 / C 帧裸消息） | P1 | TBL-001..005 | DONE | 差分 | TestTableDifferential：156 打印行全 PASS（2026-12-13 实测）；差分发现并修复 2 个保真缺陷（alimit 提示 → TBL-004；重设键 sizing 双重计数 → TBL-001） | 697b1c6 |
| TBL-008 | Table Fuzz + 覆盖率签核 | P2 | TBL-006/007 | DONE | fuzz + coverage | tests/fuzz/table_fuzz_test.go（FuzzTable：16 操作码、全量解码器、不变量：错误纪律/Set-Get 往返/边界有效性/遍历+位置续扫/确定性）；2026-12-13 实测 45s：1,497,105 execs、340 interesting inputs、0 崩溃；internal/table 覆盖率 100.0%（目标 ≥90% 达标） | 697b1c6 |
| RTB-001 | State/栈/帧骨架（internal/runtime）：显式寄存器栈（[]value.Value，索引引用，增长即扩容）、CallInfo 帧链（func/top/nresults/callstatus，CIST_C 等位）、栈预算（BASIC_STACK_SIZE=40、EXTRA_STACK=5、LUAI_MAXSTACK=1e6、ERRORSTACKSIZE=MAX+200、LUA_MINSTACK=20，官方 lstate.h/ldo.c 常量核实）、nCcalls（低 16 位 C 调用计数）与 LUAI_MAXCCALLS=200 → "C stack overflow"（ldo.c:655/lstate.c:170 核实）、"stack overflow"（ldo.c:293）；错误值一等公民 + 显式控制流传播（ADR-0008：run/ call 返回错误，不用 panic；panic 仅安全网） | P0 | TBL-001..008 | DONE | 单元 | state_test.go：栈推/弹/扩容（含 1M-slot 预算行走："stack overflow" → ErrorStackSize 余量 → "error in error handling"，ldo.c:268-300 逐段核实）、帧链不变量、nCcalls/errfunc 访问器、预算封顶调用路径；探针 p41/p41b：嵌套 native → "C stack overflow" 裸消息；差分 CDEPTH 150/300 | 8a935e2 |
| RTB-002 | 函数模型与调用机制：Function（native C closure / Lua closure 预留）、NativeFunc 签名（官方 lua_CFunction 形态 Go 化：显式 (nres, err)）、Call/Precall/Poscall（ldo.c:614/542/511 核实：参数布局、缺参 nil 补齐留 VM、moveresults 0/1/MULTRET/n 四路、结果下移、帧弹出）、非函数 → "attempt to call a %s value" + 可选 " (kind 'name')"（ldebug.c:752/772/720 核实，p39/p44 探针：C 帧上下文裸消息、Lua 帧带位置、local/field/upvalue 名）；__call 元方法预留（tryfuncTM，Phase 5） | P0 | RTB-001 | DONE | 单元+差分 | call_test.go：moveresults 四路（0/1/MultRet/n，含 nil 补齐与前向复制重叠安全，ldo.c:459-497 核实）、参数布局 <func, args..., top>、8 类非函数错误消息（p39 A-E 裸消息 + F Lua 帧装饰）、嵌套 nCcalls、C 溢出阈值与泄漏-恢复；差分 CALLERR×5/CALLERRLUA×3/CDEPTH×2 | 8a935e2 |
| RTB-003 | 错误传播与保护边界：Pcall（luaD_pcall ldo.c:976 核实：保存 oldtop/ci/errfunc/nCcalls → 运行 → 错误时恢复栈/帧/errfunc、错误对象置边界、seterrorobj）、错误值任意类型直通（p38 E/F/G/H：table/number/nil 原样返回、identity 保持）、error 对象承载（value）、errfunc/xpcall 处理器（luaG_errormsg ldebug.c:836：处理器被调用、处理器内错误 → "error in error handling" LUA_ERRERR，p43 B/C 核实）、native panic 安全网（ADR-0008：保护边界 recover → 转 Lua error，不穿透 API） | P0 | RTB-002 | DONE | 单元+差分 | error_test.go：Pcall 恢复不变量（top/帧/nCcalls 全恢复）、任意错误值直通（identity 保持，p38 E-H）、嵌套 Pcall、errfunc（处理器结果替换错误；恒错处理器递归受 C 预算约束 → "error in error handling"，p43 B/C 核实）、native panic 安全网（"internal error: <panic>"，golua54 自有消息）；差分 RAISESTR×3/RAISEOBJ×3/XPCALL×3 | 8a935e2 |
| RTB-004 | where()/位置装饰机制：luaL_where 语义（ldebug.c luaL_where + lua_getstack ldebug.c:163 核实：level 计所有帧（含 C 帧）、currentline>0 才装饰、越界 → ""；p38 A-D/M 探针核实）、luaG_addinfo "src:line: " 格式（ldebug.c:823，chunkid LUA_IDSIZE=60 截断已有实现）、isLua 规则（luaG_runerror ldebug.c:848：仅 Lua 帧加位置；TBL 已核实）、TCO 事实登记（p40f：`return f()` 尾调用 → 深度无界不溢出；非尾递归 → "stack overflow" 带位置；官方栈溢出探针必须用非尾递归——登记于 KNOWN_ISSUES/规范备注，VM Phase 4 实现 OP_TCALL 时复核） | P1 | RTB-003 | DONE | 单元+差分 | where_test.go：level→帧→装饰决策表（base/C 帧/Lua 帧/越界/负 level，p38 A-D/M 形态）、chunkID golden（含 45/60 截断边界、空 source `[string ""]`、@ 尾 56 字符）、addInfo（裸 "?" 不经 chunkid 处理——单元+差分发现并修复）；差分 WHERE×6/CHUNKID×6/STACKOVF（非尾递归构造，KI-015） | 8a935e2 |
| RTB-005 | Runtime 测试补全：属性测试（随机 Push/Call/Pcall 序列 vs 影子模型：top/帧不变量、错误纪律、确定性）+ 调用机制 fuzz（可选）+ 覆盖率签核（internal/runtime ≥90%） | P2 | RTB-001..004 | DONE | 测试+coverage | runtime_prop_test.go：48 种子 × 120 操作 vs 影子模型（top/frames/nCcalls 逐操作精确对照 + 结构不变量 + 错误纪律 + 确定性双跑转录相等，2026-12-13 实测）；差分 33/33 行全 PASS（TestRuntimeDifferential，官方 5.4.9）；internal/runtime 覆盖率 98.5%（目标 ≥90% 达标，go test -cover 实测）；go test -race 清洁 | 0d73cb9 |
| RTB-006 | Runtime 文档：包文档（官方结构对照表）、ADR-0008 实现注记（显式传播 vs setjmp 的 Go 化映射）、KNOWN_ISSUES 登记（CLI nCcalls 基线偏移观测：p41b n=197 → 差分测试用远离边界的阈值 150/300；TCO 探针事实）、TASKS/PROGRESS/CHANGELOG | P1 | RTB-001..005 | DONE | 文档 | KNOWN_ISSUES KI-015..017（TCO 探针事实、CLI nCcalls 基线偏移、never-shrink 栈策略）；ADR-0008 实现注记（setjmp → Go 显式传播映射 + 验证状态）；TASKS/PROGRESS/ROADMAP/CHANGELOG 更新 | bbd4bdc |

## Phase 4 — Compiler / 基础 VM（2026-12-13 登记）

范围调整（CLAUDE.md §29 允许，须记录）：Closure/Upvalue/Vararg/多返回/
尾调用自原 Phase 5 划入 Phase 4（PROGRESS «Next Action» 已承诺 VM 接线
移除 runtime 的 Lua-closure ErrUnimplemented 边界；无函数的"基础程序
端到端"无验收意义）。Phase 5 剩余：元方法（含 __call/MMBIN 执行）、
goto/label codegen、<close> 关闭变量、error 对象细化（level 参数完整
语义/traceback）、协程错误传播。官方基准：lparser.c/lcode.c/lvm.c/
lopcodes.h/lfunc.h（固定 5.4.9，行为核对 + 探针，不移植代码）。

| ID | 描述 | 优先级 | 依赖 | 状态 | 测试 | 测试/证据 | Commit |
|---|---|---|---|---|---|---|---|
| CMP-001 | bytecode 核心（internal/bytecode）：Lua 5.4 opcode 全集（lopcodes.h：OP_MOVE..OP_EXTRAARG 枚举与值、iABC/iABx/iAsBx/iAx/isJ 五种格式、字段宽度 A/B/C=8 位、Bx/sBx=17 位（OFFSET_sBx=2^16）、Ax/sJ=25 位（OFFSET_sJ=2^24）、32 位指令字、getOpMode/指令构造与操作数存取宏的 Go 化）；Proto 结构（code/常量池 k+sizek/子原型 p+sizep/upvalue 描述/调试信息 abslineinfo+lineinfo/locvars/numparams/is_vararg/maxstacksize，lfunc.h 核实）；bytecode.Proto 实现 runtime.ProtoInfo（Source()/LineAt(pc)——runtime 装饰链路的真实帧数据源）；逐 opcode 编解码 golden（round-trip + MAXARG_*/OFFSET_* 边界核实） | P0 | RTB-006 | DONE | 单元 | opcodes_test.go（83 枚举序/名/格式/条件跳转集，对照 lopnames.h 与 luaP_opmodes 程序化提取——纠正 LOADKX=iABx 误判）；instruction_test.go（字段布局/限值/偏置/掩码/全 opcode round-trip + 官方 raw-word golden）；proto_test.go（LineAt delta/anchor/500 指令密度全走交叉核对/畸形安全；runtime.ProtoInfo 接线编译期断言）；internal/bytecode 覆盖率 100.0%（2026-12-13 实测）。偏移更正：OFFSET_sBx=65535、OFFSET_sJ=16777215（floor(MAXARG>>1)，lopcodes.h 核实）——任务描述中 2^16/2^24 为登记时笔误，实现与测试按官方值 | 1a96c2f |
| CMP-002 | 反汇编器 + opcode 清单文档：luac -l -l 风格（助记符/操作数字段名与官方一致）；docs/specifications/opcodes.md 登记每 opcode 的定义/参数编码/执行语义/边界/测试（ADR-0001 要求，从 lopcodes.h/lvm.c 建立清单，不移植代码）；golden 反汇编为手写脚本（ADR-0007：指令序列允许差异，不要求与官方逐指令相同） | P1 | CMP-001 | DONE | 单元+golden | disasm.go（Disassemble/DisassembleString；luac.c PrintCode/PrintHeader/PrintDebug/PrintString/PrintConstant 逐 case 对照；6 项登记偏差： %p→确定身份、EXTRAARG 越界读 0、非法 opcode ??<n>、异常常量 ?、事件名越界 ?<n>、空 upvalue 名 -）；disasm_test.go（d1 golden + 97 指令全分支 golden + 转义/常量格式/防御分支；覆盖率 100.0% 实测 2026-12-13）；tests/differential/disasm_diff_test.go（TestDisasmD1Parity：官方 luac -l -l 归一化 %p 后逐字节相等；TestDisasmFormatParity：6 语料脚本格式契约 + 12 算术事件名实测）；docs/specifications/opcodes.md（83 条全集：编码/k 位五角色/RKC/EXTRAARG 规则/边界/执行排期标注/兼容记录，核验日期 2026-12-13） | 8b79faa |
| CMP-003 | Compiler 核心（internal/compiler）：FuncState（寄存器分配：局部槽 nloc + 表达式临时 + checkregister 上限检查，lparser.c 核实）、常量池（addk 去重——官方 freelist/hash 语义的 Go 等价，可观测行为一致）、跳转回填基础设施（patch list/jmpgap，lcode.c patchlistaux 等价）、行号信息（LINENO 等价 → SETLINEINFO/ABSLINEINFO 指令发射规则）、Proto 树构建（main chunk 入口 + 嵌套函数体） | P0 | CMP-001..002 | TODO | 单元+反汇编 golden | compiler_test.go：寄存器分配轨迹、常量去重、回填正确性（经反汇编 golden 观测） | — |
| CMP-004 | 表达式 codegen：算术/位运算/逻辑运算（官方 OP_* 选择规则：ADD/SUB/MUL/DIV/IDIV/MOD/POW/BAND/BOR/BXOR/SHL/SHR + K/I 立即数变体；and/or 短路 → JMP/TESTSET；比较 → LT/LE/EQ + K/I 变体 + 跳转）、.. 拼接（CONCAT，单操作数优化）、一元 -/not/~/#（UNM/BNOT/NOT/LEN）、表构造（NEWTABLE + SETLIST/SETMAP/SETROW，数组/哈希划分规则 lparser.c）、调用（CALL：nresults 0/1/MULTRET 编码；方法调用 → SELF）、字面量（LOADK/LOADI/LOADF/LOADTRUE/LOADFALSE/LOADNIL/LOADKX）、括号表达式 | P0 | CMP-003 | TODO | 单元+差分 | codegen 表驱动 golden（反汇编观测指令选择）；行为差分经 VM（VM-005 后全量） | — |
| CMP-005 | 语句 codegen：赋值（含多赋值旋转，lparser.c assignment 等价）、局部声明、if/elseif/else（跳转回填）、while/repeat（循环结构 + break 补丁链）、数字 for（FORPREP/FORLOOP + 隐藏 "(for state)" 状态寄存器——KI-009 codegen 侧补全）、通用 for（TFORPREP/TFORCALL/TFORLOOP + 迭代器 upvalue）、do-end、break、local function；goto/label codegen 明确不实现（Phase 5 登记，编译器报明确错误不伪装） | P0 | CMP-004 | TODO | 单元+差分 | 语句级 golden + 执行差分（VM 接线后） | — |
| CMP-006 | 函数/closure codegen + upvalue 解析：嵌套 Proto（函数体、参数寄存器布局、vararg 标记）、upvalue 解析（lparser.c singleupvalue/searchvar：本函数局部 → 直接寄存器；外层函数局部 → upvalue（CLOSURE 捕获 + GETUPVAL/SETUPVAL）；全局 → _ENV GETTABUP/SETTABUP）、作用域规则（CLOSE/TBC 发射点；<close> 完整语义 Phase 5）、vararg（VARARG/VARARGPREP 发射） | P0 | CMP-005 | TODO | 单元+差分 | closure/upvalue golden（反汇编观测）；执行差分（嵌套函数/vararg 程序） | — |
| VM-001 | VM 骨架（internal/vm）：寄存器文件 = runtime.State 栈连续区块（base + 帧隔离，ADR-0001）、执行循环（Go switch 分派，ADR-0001 决议）、Lua 帧执行准备（参数/结果/vararg 栈布局，ldo.c luaD_precall Lua 分支核实）、RETURN 帧恢复、指令边界检查（pc 范围、寄存器范围 → 明确"非法指令"类错误，不越界不 panic） | P0 | CMP-001、RTB-001..006 | TODO | 单元 | vm_test.go：帧布局、RETURN、边界检查；经 native 测试函数观测 | — |
| VM-002 | 算术/比较/跳转/表基础 opcode 执行：MOVE/LOAD*/算术位运算全家族/UNM/BNOT/NOT/LEN/CONCAT/EQ*/LT*/LE*/GTI/GEI/TEST/TESTSET/JMP/GETTABUP/GETTABLE/GETI/GETFIELD/SETTABUP/SETTABLE/SETI/SETFIELD/NEWTABLE/SELF——值操作经 internal/value 原语（VAL 层已差分核实）；类型错误消息对齐官方（luaG_opinterror/ordererror/concat 家族）；MMBIN* 执行明确报错登记（元方法 Phase 5；Phase 4 纯 Lua 代码不可达） | P0 | VM-001 | TODO | 单元+差分 | 逐 opcode 执行测试 + 错误消息 golden；差分：算术语料复用 value_diff 表达式经 VM 执行 | — |
| VM-003 | 调用 opcode 执行 + runtime 接线：CALL/TAILCALL/RETURN/RETURN0/RETURN1/FORPREP/FORLOOP/TFORPREP/TFORCALL/TFORLOOP/SETLIST/CLOSURE/VARARG/VARARGPREP/GETUPVAL/SETUPVAL/CLOSE（2026-12-13 补登：upvalue 存取与 CLOSE 为 closure 执行必需——opcodes.md 清单核对发现 VM-002/003 原列表缺口；CMP-006 发射点需要 CLOSE 执行；TBC/<close> 仍属 Phase 5）；Lua closure 执行接线：runtime.Precall Lua 分支 → VM 在帧上执行 closure Proto（移除 ErrUnimplemented 边界，回归测试改写）；nCcalls 预算仅计 C 调用（官方 luaE_incCstack 语义）；Lua 递归深度受栈预算约束（"stack overflow"；KI-015 复核：OP_TCALL 尾调用不增帧深度、2M 层尾调用不溢出） | P0 | VM-002 | TODO | 单元+差分 | 调用机制测试（多返回/尾调用/vararg/upvalue/closure）；差分：递归/尾调用/closure 程序 vs 官方；KI-015 复核记录 | — |
| VM-004 | 错误展开与装饰：真实 Lua 帧（SavedPc → LineAt）→ runtime 装饰 isLua 规则在真实帧生效（替换 runtime 测试中的合成帧路径，合成帧保留为单元测试夹具）；错误对象边界置位（seterrorobj 语义经 Pcall）；pcall 风格保护调用端到端（native error 函数 + Lua 错误穿透 VM 帧）；traceback/钩子 Phase 5/8 | P0 | VM-003 | TODO | 单元+差分 | 错误装饰 golden（真实行号）；差分：错误消息全语料（p38/p39/p43 形态经真实 VM） | — |
| VM-005 | 端到端：编译 + 执行真实 Lua 程序（测试 harness 注册 native 如 print/type 到 _ENV），程序覆盖算术/控制流/表/字符串/closure/vararg/尾调用/错误；官方行为对照流程（探针 → 测试 → 实现 → 差分）；逐指令测试汇总为执行 golden | P0 | VM-001..004 | TODO | 集成+差分 | e2e 测试集 + tests/differential 新增 VM 语料（脚本 stdout/exit code vs 官方 5.4.9） | — |
| VM-006 | Phase 4 验收签核：go test 全绿 + race 清洁 + 覆盖率（internal/compiler、internal/vm ≥90% 目标，CLAUDE.md §7；bytecode ≥90%）+ 差分全 PASS + 文档（specifications/opcodes.md、TASKS/PROGRESS/CHANGELOG/ROADMAP 更新） | P1 | VM-001..005 | TODO | coverage+门禁 | go test -coverprofile 实测数字；全门禁记录 | — |

## Phase 5+（占位，随开发展开）

COR/GC/LIB 及 Phase 5 剩余项（元方法、goto/label codegen、<close>、
error 细化、协程错误传播）随启动展开为具体任务行。

| ID | 描述 | 状态 |
|---|---|---|
| COR-001..00n | Coroutine 完整 API 与语义 | TODO |
| GC-001..00n | GC：Root、写屏障、弱表、finalizer、增量/分代、collectgarbage | TODO |
| LIB-001..00n | 标准库十模块（函数级矩阵） | TODO |
| BC-001..00n | 字节码：Binary chunk 读写、Header、Disassembler、Validator、双向互操作 | TODO |
| API-001..00n | Go 嵌入 API | TODO |
| CLI-001..00n | lua/luac CLI 与 REPL | TODO |
| SEC-001..00n | 资源限制模式 | TODO |
| CI-001..00n | CI 完善：跨平台矩阵、race、coverage、fuzz 定时、官方测试、差分 | TODO |
| DOC-001..00n | 文档持续维护 | TODO |

## BLOCKED 记录

（暂无。出现阻塞时在此登记：ID、原因、需要的决策/授权。）