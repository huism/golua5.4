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
| PRJ-006 | CI/benchmark/release workflow、Makefile、scripts、初始 commit | P0 | PRJ-003..005 | DONE | 初始提交可构建可测试 | `go build ./...`、`go vet ./...`、`go test ./...`、CLI 冒烟（明确报错退出 1）均通过（2026-12-12） | chore: initialize golua54 project（本提交） |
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

## Phase 3 — Value / Table（进行中）

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| VAL-001 | Value 表示与类型系统（ADR-0002）：显式 tagged struct（无 unsafe/NaN-boxing）、Kind/TypeName（官方类型名）、Object（字符串哈希缓存 0 哨兵、Payload）、构造器/谓词/访问器、ToString（nil/bool/number/string；引用 kind panic 留 runtime 格式化） | P0 | PRJ-006 | DONE | 单元 | value_test.go：TestKindAndTypeName、TestIsTrueFalse、TestRawEqual（25 例：false≠true、跨 variant 数字、NUL 字符串、表同一性、-0==0、NaN≠NaN）、TestToString、TestStringObjectHash、TestTypeNamesAndAccessors、引用 kind panic 守卫；hash.go（maphash 种子，哈希值 Lua 不可观测） | 48ecee9 |
| VAL-002 | 数值转换与格式化：Str2Num（luaO_str2num：str2int 溢出检查 MAXBY10/MAXLASTD、hex 回绕 mod 2^64；str2float mode（".xXnN" strpbrk）；lua_strx2number MAXSIGDIG=30 + KI-005 指数饱和（与 lexer satExp 同策略，2^20 封顶保 32 位可移植）；ParseFloat ErrRange 接受 ±inf）、NumberToString（tostringbuff：%.14g + ".0" 规则、inf/nan/±0 符号渲染）、FltToInt（luaV_flttointeger + F2Imode）、intFitsFloat（l_intfitsf） | P0 | VAL-001 | DONE | 单元+差分 | number_test.go：TestStr2Num（~70 golden）、TestStr2NumNegativeZero（含饱和 ±0 符号）、TestNumberToStringFloats/Ints、TestFltToInt（20 例）、TestIntFitsFloat、TestValueToInt；差分 tonumber 语料 48 例；locale 偏差 KI-011、饱和策略 KI-005 | 48ecee9 |
| VAL-003 | 算术原语：Add/Sub/Mul/Div/IDiv/Mod/Pow/Unm——op_arith 家族（int+int 回绕 intop，否则双 float）、Div 恒 float、luaV_idiv（n==0 → "attempt to divide by zero"、n==-1 → 0-m、floor 校正）、luaV_mod（n==0 → "attempt to perform 'n%0'"、n==-1 → 0、符号校正）、luai_nummod（glibc fmod -nan 域错误特判）、luai_numpow（y==2 → x*x；glibc NaN 符号归一：NaN 指数/负底非整指数/NaN 底非奇整指数 → -nan，KI-010）、Unm（int 回绕、float ±0 符号翻转）；非数字操作数 panic（内部不变量，Lua 级错误归 runtime） | P0 | VAL-001 | DONE | 单元+差分 | arith_test.go：TestArithIntWrap、TestArithMixedAndFloat、TestIDivModInt（floor/mod 符号表 + MinInt 例）、TestDivModByZero（OpError Kind+消息）、TestUnmSign、TestPowNaNAndInfinitySigns（30 例，probes p16-p24）；差分算术语料 | 48ecee9 |
| VAL-004 | 位运算与移位：Band/Bor/Bxor/Bnot/Shl/Shr——luaV_shiftl（y<0 逻辑右移（unsigned intop 语义）、y≥64/y≤-64 → 0）、Shr 经 shiftl(x, 0-y)（0-MinInt 回绕）、toBitInt F2Ieq 强制（非整 float → "number has no integer representation"） | P0 | VAL-001 | DONE | 单元+差分 | bitwise_test.go：TestBitwiseOps（run 闭包 + errors.As + Kind 检查）、TestShifts（逻辑右移 golden：-1>>1→MaxInt64、-1>>63→1、minint>>1→2^62、-1>>-64→0 等）；差分位运算语料 | 48ecee9 |
| VAL-005 | 比较与 Raw Equality：Equal（luaV_equalobj：false≠true（不同 variant tag）、跨 variant 数字 F2Ieq、NaN≠NaN、字符串内容、引用指针）、Less/LessEqual（LTnum/LEnum 精确 int-float 规则：l_intfitsf 快路径、ceil/floor 回退、越界符号规则 f>0/f<0、NaN 全 false）、OpNoOrder 消息（luaG_ordererror 双形式：同类 "attempt to compare two %s values"、异类 "attempt to compare %s with %s"） | P0 | VAL-001 | DONE | 单元+差分 | compare_test.go：TestCompareNumbers（28 例：2^53 边界、±2^63、±Inf vs int、NaN 全 false）、TestCompareStrings（字节序含 NUL）、TestCompareOrderError（双形式）、TestCompareFloatIntPrecision（可表示浮点边界）；差分比较语料 | 48ecee9 |
| VAL-006 | 官方 5.4.9 差分（值语义）：tests/differential/value_diff_test.go（refLua + GOLUA54_REF_LUA 覆盖、参考缺失诚实 SKIP）+ testdata/scripts/value_diff/exprs.txt；严格 test-local 求值器（官方优先级表、'!' 错误例、越界输入大声报错） | P1 | VAL-001..005 | DONE | 差分 | TestValueDifferential：212 行语料（197 表达式 + 15 错误例）全 PASS（2026-12-12 实测）；差分发现并修复 2 个保真缺陷：luaG_ordererror 同类消息形式（ldebug.c:812-819）、glibc pow NaN 符号位（probes p16-p24）；另核实 >/>= 操作数交换的错误消息顺序（p19/p20） | 48ecee9 |
| VAL-007 | Value 覆盖率 ≥90% | P2 | VAL-001..006 | DONE | coverage 报告 | internal/value 96.4%（2026-12-12 实测，go test -coverprofile + go tool cover -func；Value/Table/GC 目标 ≥90% 达标） | — |

## Phase 3+（占位，随开发展开）

VAL 任务已登记于上方 «Phase 3 — Value / Table» 节；TBL 属 Phase 3（下一个），
随启动展开为具体任务行。

| ID | 描述 | 状态 |
|---|---|---|
| TBL-001..00n | Table：array/hash、扩容、稀疏、键归一、next/pairs/ipairs、长度、metatable、弱表、Ephemeron | TODO |
| CMP-001..00n | Compiler：寄存器分配、常量池、upvalue 解析、跳转回填、尾调用、调试信息 | TODO |
| VM-001..00n | VM：分派、帧、保护调用、错误展开、traceback、hook、协程挂起恢复 | TODO |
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