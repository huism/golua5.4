# PROGRESS — golua54

动态进度文件。每个阶段结束、上下文不足、重大阻塞前必须按 §31 格式更新。

## 当前状态（会话快照）

```text
Current Phase: Phase 4 进行中 — CMP-001（bytecode 核心）、CMP-002（反汇编器 +
               opcode 清单文档）DONE；下一个 CMP-003（Compiler 核心）
Current Task: CMP-003 Compiler 核心（internal/compiler）：FuncState/寄存器
               分配、常量池去重、跳转回填、行号信息、Proto 树构建——
               流程照旧：官方源码核对（lparser.c/lcode.c）+ 探针 →
               测试 → 实现 → 反汇编 golden 观测 → 差分
Last Completed Task: CMP-002（internal/bytecode/disasm.go +
               docs/specifications/opcodes.md + tests/differential/
               disasm_diff_test.go）：luac -l -l 格式反汇编（PrintCode/
               PrintHeader/PrintDebug/PrintString/PrintConstant 逐 case
               对照），TestDisasmD1Parity 官方输出归一化 %p 后逐字节相等，
               6 语料脚本格式契约 + 12 算术事件名实测；opcodes.md 83 条
               全集清单（编码/k 位五角色/RKC/EXTRAARG 规则/边界/兼容记录，
               核验日期 2026-12-13）；internal/bytecode 覆盖率 100.0%；
               此前 CMP-001（1a96c2f，opcode 全集 + 指令字编解码 + Proto/
               LineAt，覆盖率 100.0%）、RTB-001..006（8a935e2、0d73cb9）
Last Commit: 1a96c2f feat(bytecode): opcode set, instruction encoding,
               Proto（CMP-001）；本快照的 docs + CMP-002 代码/测试为下一次
               提交（feat(bytecode) 或按粒度拆分）
Working Tree Status: CMP-002 代码+测试+文档待提交（disasm.go、
               disasm_test.go、disasm_diff_test.go、opcodes.md、
               TASKS/PROGRESS/CHANGELOG/ROADMAP 更新）
Files Changed: internal/bytecode/disasm.go、internal/bytecode/disasm_test.go、
               tests/differential/disasm_diff_test.go、
               docs/specifications/opcodes.md、docs/TASKS.md、
               docs/PROGRESS.md、docs/ROADMAP.md、CHANGELOG.md、
               .gitignore（luac.out 官方副作用产物，任意深度）
Tests Executed: go build ./...；CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac；
               go vet ./...；gofmt -l .（clean）；go test -count=1 ./...（全绿，
               2026-12-13）；go test -race ./internal/bytecode/
               ./tests/differential/（全绿）；go test -cover
               internal/bytecode 100.0%（实测）；TestDisasmD1Parity（官方
               luac -l -l 逐字节对照，cat -A 字节级核验 + 归一化 %p）；
               TestDisasmFormatParity 6 语料（loops/funcs/oops/tables/
               varargs/globals，官方 luac 全部 clean 编译）；官方探针
               d1.lua（反汇编格式）+ /tmp/disasm-corpus 6 脚本编译核验
Actual Test Results: 全部通过（2026-12-13 实测）：go test -count=1 ./... 全绿；
               d1 反汇编与官方归一化输出完全相等；golden 推导过程发现并
               修正 4 处（main chunk is_vararg=1 → "0+ params" + VARARGPREP、
               MMBINI/MMBINK 事件序号、SETLIST 无 ISK 后缀、SS(1) 单数
               "param"）——均以官方源码/输出为准修正测试侧；测试输入
               \t 缺失（printString tab 分支）补全；printString %03d 为
               十进制（golden 曾误写八进制样式）；build/vet/gofmt/race 通过
Known Issues: 见 docs/KNOWN_ISSUES.md（KI-001..017、TD-001..002；KI-015
               TCO 探针事实（VM-003 OP_TCALL 复核）、KI-016 CLI nCcalls
               基线偏移、KI-017 never-shrink 栈策略）
Blocking Issues: 无
Next Action: CMP-003 Compiler 核心（internal/compiler）：FuncState 寄存器
               分配（nloc + 表达式临时 + checkregister，lparser.c 核实）、
               常量池 addk 去重、跳转回填（patchlistaux 等价）、行号信息
               （SETLINEINFO/ABSLINEINFO 发射规则）、Proto 树构建；验收经
               反汇编 golden 观测（CMP-002 基础设施已就绪）。随后
               CMP-004..006 → VM-001..006（VM-003 已补登
               GETUPVAL/SETUPVAL/CLOSE——opcodes.md 清单核对发现的缺口；
               TBC/<close> 属 Phase 5）。
```

## 环境事实（2026-12-12 实测）

- Go 1.25.6 linux/amd64；Git 2.43.0（身份 huism 已配置）；
  gcc 13.3.0 / GNU Make 4.3；WSL2 x86_64，16 核；无系统 lua/luac。
- 官方参考实现 Lua 5.4.9 已构建于 `~/code/lua-ref/`（仓库外），
  `lua -v` 输出 `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。
- 上游 SHA256 与构建参数：docs/compatibility/upstream.md。
- 模块路径：`golua54`（本地模块，未配置远程；远程推送须授权）。
- go.mod 最低 Go：1.25。

## 最近完成

- Phase 4 bytecode（CMP-001..002，1a96c2f + 本次提交）：internal/bytecode——
  Lua 5.4.9 opcode 全集 83 条（枚举序/名/五种格式与官方 lopcodes.h/
  luaP_opmodes 程序化提取核对，纠正 LOADKX=iABx 误判）、32 位指令字
  编解码（字段布局/偏置存储/掩码，官方 raw-word golden）、Proto 结构 +
  LineAt（luaG_getfuncline/getbaseline 等价，二分 anchor 与官方
  estimate+walk 结果一致，500 指令密度全走交叉核对）、
  runtime.ProtoInfo 接线；反汇编器 Disassemble/DisassembleString
  （luac -l -l 格式：PrintCode 83 case 逐条对照、行号/常量/字符串转义/
  调试段；6 项登记偏差——%p→确定身份等，ADR-0007）；
  docs/specifications/opcodes.md 83 条全集清单（定义/参数编码/编解码/
  执行语义/边界/k 位五角色/RKC/EXTRAARG 规则/兼容记录，ADR-0001 要求）；
  差分 TestDisasmD1Parity 官方输出逐字节相等 + TestDisasmFormatParity
  6 语料格式契约（12 算术事件名实测）。清单核对发现 VM-003 缺口
  （GETUPVAL/SETUPVAL/CLOSE 未登记）已补登 TASKS。
  internal/bytecode 覆盖率 100.0%（两次实测）。
- Phase 3 Table 层（TBL-001..008，a802003 + 697b1c6）：internal/table——
  array+hash 混合表（ADR-0003，布局 Go 化不可观测、行为为契约）。键归一
  （float→int F2Ieq、-0.0≡0、nil/NaN 键错误、nil 值删除、newkey/finishset
  分离）；computesizes  faithful 扩容（nums 逐幂次区间计数，p33 核实）；
  hash 插入序 live+dead 节点（finishset 节点保留）；Next 严格 after +
  位置续扫 + 死键续扫 + C 帧裸错误；Len 完整复刻 luaH_getn alimit 提示
  状态机（三情形 + limitequalsasize/realasize/ispow2 特例，t4 行 117 实证
  提示选择边界）；metatable/Wrap/flags 预留。差分语料 24 节 156 打印行对
  官方 5.4.9 全 PASS（探针 golden p26-p37）；差分发现并修复 2 个保真缺陷
  （alimit 提示、重设键 sizing 双重计数）；fuzz 45s 1,497,105 execs 0 崩溃；
  覆盖率 100.0%。偏差登记 KI-012..014。
- Phase 3 Value 层（VAL-001..007，48ecee9）：internal/value——显式 tagged
  Value（ADR-0002，无 unsafe/NaN-boxing）、Object（字符串哈希缓存、Payload）、
  算术原语（op_arith 回绕、luaV_idiv/mod 特例、glibc -nan 渲染、pow NaN
  符号归一）、位运算（逻辑右移 unsigned intop）、比较（luaV_equalobj、
  LTnum/LEnum 精确规则、luaG_ordererror 双形式）、数值转换（luaO_str2num、
  tostringbuff %.14g、luaV_flttointeger、KI-005 指数饱和与 lexer 同策略）。
  差分语料 212 行（197 表达式 + 15 错误例）对官方 5.4.9 全 PASS；覆盖率
  96.4%。差分发现并修复：ordererror 同类消息形式、glibc pow NaN 符号位。
- Phase 2 Parser 语法（PAR-002/003/005，PAR-004 语法侧）：
  internal/parser 递归下降 Parser，镜像官方 lparser.c 结构——全部语句
  （if/while/repeat/for/local/function/label/goto/break/return/表达式语句）、
  表达式（官方优先级表、`^`/`..` 右结合、后缀链、构造器、函数表达式、
  vararg 门控）、官方错误纪律（sticky 首错、check_match 双形式、
  semerror 无 near 家族）；三处递归深度站点保持官方结构，
  "C stack overflow" 阈值与官方实测一致（KI-006 记录基线偏差）。
  internal/ast 补 Pos 约定文档（算子节点记算子 token，其余记引入 token）。
  提交：56d49ba（核心）、57177aa（语法 + 测试）。
- Phase 1 全部任务（LEX-001..011）：internal/token（token 全集，100% 覆盖）、
  internal/lexer（Lua 5.4.9 词法分析器：位置跟踪、名称/关键字、数字
  （十进制/十六进制/浮点/十六进制浮点 + 指数饱和策略 KI-005）、字符串全转义、
  长字符串/长注释、注释、12 条官方词法错误与 txtToken near 渲染）、
  FuzzLexer + 15 种子语料（20s 2.43M execs 无崩溃）、差分框架
  （26 用例 vs 官方 5.4.9 luac，Msg/Near/Line 精确匹配，含 luaO_chunkid
  截断处理）。提交：3100f1c、6e27f5d、0f443f6。
- Phase 0 全部任务（PRJ-001..008）：工程骨架、上游核验（Lua 5.4.9，
  SHA256 记录于 docs/compatibility/upstream.md）、官方参考实现构建、
  CLAUDE.md/ROADMAP/TASKS/PROGRESS/KNOWN_ISSUES、10 项 ADR、
  README 双语、CI/benchmark/release workflow、Makefile、scripts、
  cmd/lua 与 cmd/luac 占位入口。

## 验证记录（均为实际执行；各节标注日期）

Phase 4（bytecode，CMP-001..002，2026-12-13）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出；
  `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过。
- `go test -count=1 ./...`：全部 ok（ast/bytecode/lexer/parser/runtime/
  semantic/table/token/value/differential/fuzz）。
- `go test -race ./internal/bytecode/ ./tests/differential/`：全绿。
- 覆盖率：internal/bytecode **100.0%**（go test -coverprofile 实测；
  Compiler/VM/bytecode 目标 ≥90% 达标）。
- TestDisasmD1Parity（tests/differential/disasm_diff_test.go）：官方
  `luac -l -l d1.lua` 输出归一化 %p（头部 " at <addr>" 移除、两 proto
  地址 → `<d1.lua:0,0>`/`<d1.lua:2,4>` 身份）后与
  `bytecode.DisassembleString` **完全相等**（逐字节）。
- TestDisasmFormatParity：6 语料脚本（loops/funcs/oops/tables/varargs/
  globals，均先经官方 luac -p 核验 clean 编译）——行形状/pc 连续性/
  助记符集（83 名）/事件名集（25 TMS 名）/头部指令数一致性全检；
  实测触发 12 个算术元方法事件（__add/__sub/__mul/__mod/__pow/__div/
  __idiv/__band/__bor/__bxor/__shl/__shr）。
- golden 推导纪律：期望值人工对照 luac.c PrintCode 源码逐 case 推导，
  再以官方实际输出（cat -A 字节级）复核；不一致处逐一裁定（4 处测试侧
  修正：main chunk is_vararg=1（lparser.c:955）、MMBIN 事件序号、
  SETLIST 无 ISK 后缀（luac.c:630-634）、SS(1) 单数；1 处实现侧确认
  正确：printString %03d 十进制）。
- 官方表提取核对：opnames（lopnames.h）83 名、luaP_opmodes 格式表
  （lopcodes.c）、tmname（ltm.c:39-47）25 事件名——程序化提取后与
  Go 表 diff（CMP-001 曾借此纠正 LOADKX 格式误判）。
- lvm.c 语义核对：RKC（lvm.c:1079）、k 位五角色（docondjump 1107、
  NEWTABLE 1376-1381、MMBIN flip 1533/1543、TEST 1673、TAILCALL 1710、
  RETURN 1731、SETLIST 1863-1865）、Notes 全文（lopcodes.h:316-345）、
  FORLOOP/FORPREP 跳转算式与注释公式一致性。

Phase 3（Value，VAL-001..007，48ecee9）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：全部 ok（ast/lexer/parser/semantic/token/value/
  differential/fuzz）。
- `go test -race ./internal/value/ ./tests/differential/`：全绿。
- `TestValueDifferential`：212 行语料（197 表达式 + 15 错误例）全 PASS——
  官方 lua 5.4.9 print 输出与 golua54 value 原语 ToString 逐行比对；
  错误例消息与 *value.OpError 逐例比对（含 "attempt to compare two nil
  values"/"two boolean values" 同类形式、">"/">=" 操作数交换顺序 p19/p20）。
  差分发现并修复 2 个保真缺陷：(1) luaG_ordererror 同类消息形式
  （ldebug.c:812-819）；(2) glibc pow NaN 符号位（域错误/NaN 传播 → -nan，
  NaN 底 × 奇整指数 → +nan；probes p16-p24 核实，KI-010）。
- 覆盖率：internal/value 96.4%（Value/Table/GC 目标 ≥90% 达标；
  go tool cover -func 实测）。
- 官方探针（p1-p25）：整数回绕、floor div/mod 符号表、inf/NaN 渲染、
  2^53 比较边界、逻辑右移、%.14g 格式化、48 例 tonumber 转换 golden、
  hex 浮点指数饱和（KI-005 策略与 lexer 共享；p25 核实 ±inf/±0 符号保持）、
  pow NaN 符号、ordererror 形式。
- 源码核对（lvm.c/luaconf.h/lobject.c/lstrlib.c/ldebug.c）：op_arith 家族、
  luaV_idiv/mod、luaV_shiftl（intop unsigned 右移）、luaV_equalobj、
  LTnum/LEnum/LTintfloat 精度规则、tostringbuff、luaO_str2num/l_str2d/
  l_str2dloc（L_MAXLENNUM 仅约束 locale 重试路径）、lua_strx2number
  （MAXSIGDIG/e*=4）、luaG_ordererror/luaG_tointerror、string metatable
  （字符串算术强制属 stdlib 层，非 VM 原语）。

Phase 2（语义 + fuzz/差分，PAR-006..008）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：全部 ok（ast/lexer/parser/semantic/token/
  differential/fuzz）。
- `go test -fuzz=FuzzParser -fuzztime=15s ./tests/fuzz/`：PASS；
  elapsed ~15s、execs 1,239,542、new interesting 538、0 崩溃。
- `TestParserDifferential`（tests/differential）：28/28 PASS——
  官方 `luac -o /dev/null` 输出与 golua54 Parse 首个错误 Msg/Near/Line
  逐例一致（9 语义错误、MAXVARS near "'='"、13 语法错误探针、6 合法程序）。
- 覆盖率（PAR-008 签核）：internal/parser 96.7%、internal/ast 100%
  （Lexer/Parser ≥95% 达标）；internal/semantic 94.2%。
- 语法错误探针（14 例，luac -o /dev/null）：`local`→`<name> expected
  near <eof>`、`if then end`→`unexpected symbol near 'then'`、
  `x = `→`unexpected symbol near <eof>`、`function f(`→`<name> or '...'
  expected near <eof>`、`for i = 1 do end`→`',' expected near 'do'`、
  `while do end`→`unexpected symbol near 'do'`、`end`→`<eof> expected
  near 'end'`、`)`→`unexpected symbol near ')'`、`f() = 1`/`(a) = 2`→
  `syntax error near '='`、`elseif x then end`→`<eof> expected near
  'elseif'`、`until true`→`<eof> expected near 'until'`、
  `function f() break end`→`break outside loop at line 1`；
  `local x <const>`（无初始化）官方 clean。

Phase 2（Parser 语法）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/ast、internal/lexer、internal/parser、
  internal/token、tests/differential、tests/fuzz 全部 ok。
- internal/parser：17 个顶层测试全绿——TestParseGoldens（golden Dump，
  含全语法构型）、TestParseErrors（~50 条官方错误消息逐例固定：
  Msg/Near/Line 精确匹配）、TestParseAccepts、TestDepthThresholds
  （18 例深度阈值：do/not/括号/多目标/concat/嵌套表/嵌套函数/纯函数）、
  TestLeftAssocUnlimited（5000 项 `+` 链、`;`×500、300 条顺序 local）、
  TestBlockPos、TestFuncBodyWhereLines、TestParseBoolLiterals。
- 官方参考探针（luac -o /dev/null，~/code/lua-ref/ 已构建）：
  深度阈值（do^199 错 / do^198 过、not^197 错 / not^196 过、
  198 逗号目标、198 项 concat 链、199 层嵌套函数、`function f()^199 end^199`）、
  错误消息语料（~50 例）、限制消息（"too many local variables (limit is 200)
  in main function near <eof>"、"break outside loop at line 1"、
  "no visible label 'nolabel' for <goto> at line 1"）。
- 源码核对（lparser.c/llex.c/lcode.c/lstate.c/llimits.h）：subexpr 优先级表、
  restassign 递归、statement enterlevel、check_match 复杂形式、
  luaK_semerror 清 token、funcargs check_match 位置、parlist/body/constructor、
  MAXVARS=200、errorlimit 消息格式、labelstat 贪心跳过、undefgoto。

Phase 1（Lexer）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/lexer、internal/token、
  tests/differential、tests/fuzz 全部 ok（cmd/lua、cmd/luac 无测试文件）。
- `go test -fuzz=FuzzLexer -fuzztime=20s ./tests/fuzz/`：PASS；
  elapsed 21s、execs 2,428,708、new interesting 391（total 416）、0 崩溃。
- 覆盖率（`go test -coverprofile` + `go tool cover -func`）：
  internal/lexer 98.6%、internal/token 100%（Lexer/Parser 目标 ≥95% 达成；
  未覆盖仅为防御性 EOF 守卫分支）。
- 差分（tests/differential，参考实现存在）：26 用例全部 PASS；
  词法错误用例要求 Msg/Near/Line 与官方 luac 输出精确一致。

Phase 0：

- `go build ./...`：通过。
- `go vet ./...`：通过。
- `gofmt -l .`：无输出（clean）。
- `go test -count=1 ./...`：通过（无测试文件，Phase 0 预期）。
- `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过；冒烟运行输出
  明确未实现错误，退出码 1。
- 官方参考构建：成功；`lua -v` / `luac -v` 输出
  `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。

## 阻塞与决策记录

- 2026-12-12：自动权限分类器拦截在下载的 lua.org 源码树中执行 make/二进制；
  已向用户说明并获得明确授权（"授权构建并使用"），随后构建成功。
  后续会话如需再次执行官方参考二进制，依据本记录与用户已给出的授权进行。