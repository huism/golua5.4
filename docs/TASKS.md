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

## Phase 3+（占位，随开发展开）

| ID | 描述 | 状态 |
|---|---|---|
| VAL-001..00n | Value 类型系统：int64/float64 区分、溢出回绕、混合运算、比较、Raw Equality、边界差分 | TODO |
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